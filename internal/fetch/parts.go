package fetch

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"serifu/internal/downloads"
	"serifu/internal/ffmpeg"
	"serifu/internal/host"
)

// track is the picture or the sound: pieces that become one file, or several where the clock jumps.
type track struct {
	name    string
	pieces  []*piece
	plain   bool    // it is one file on the server too
	size    int64   // of that, 0 when the server doesn't say
	seconds float64 // of a playlist
	count   int     // of its pieces, without the heads
	round   bool    // the playlist only knows whole seconds

	mu    sync.Mutex // for what follows
	next  int        // the first piece that is in no part yet
	kind  kind
	head  []byte // the EXT-X-MAP in force
	fresh bool   // it is not the last part's
	parts []*part
	out   *os.File
	got   int64 // bytes in the parts, and for how long they play
	shown float64
}

// part is a file whose clock runs through.
type part struct {
	file    string
	begin   float64 // by its own clock, when timed
	last    float64 // where its last piece begins, and how long that is
	length  float64
	timed   bool
	seconds float64 // what the playlist says
}

// plays is how long a part really is, as far as its pieces tell.
func (p *part) plays(k kind) float64 {
	if d := apart(k, p.last, p.begin) + p.length; p.timed && math.Abs(d-p.seconds) < p.seconds/2 {
		return d
	}
	return p.seconds
}

func newTrack(name string, pieces []*piece) *track {
	t := &track{name: name, pieces: pieces, round: true}
	for i, p := range pieces {
		p.n, p.of = i, t
		if p.head {
			continue
		}
		t.count++
		t.seconds += p.seconds
		t.round = t.round && p.seconds == math.Trunc(p.seconds)
	}
	return t
}

// agree says whether a piece can belong to this track. The first one that can be told decides.
func (t *track) agree(k kind) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.kind == unknown {
		t.kind = k
	}
	return k == t.kind
}

// add takes a piece that is all here, and moves what is next into the parts.
func (t *track) add(p *piece, dir string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for p.done = true; t.next < len(t.pieces) && t.pieces[t.next].done; t.next++ {
		if err := t.move(t.pieces[t.next], dir); err != nil {
			return disk{err}
		}
	}
	return nil
}

func (t *track) move(p *piece, dir string) error {
	f, err := os.Open(p.file)
	if err != nil {
		return err
	}
	defer func() { f.Close(); os.Remove(p.file) }()
	from := p.reader(f)
	if p.head {
		b, err := io.ReadAll(from)
		t.fresh = t.fresh || !bytes.Equal(b, t.head)
		t.head = b
		return err
	}
	start := make([]byte, headLen)
	n, err := io.ReadFull(from, start)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	at, timed := starts(p.kind, start[:n], t.head)
	timed = timed && !t.plain
	if t.fresh || len(t.parts) == 0 || p.jump && t.jumps(p.kind, at, timed) {
		if err := t.begin(dir, at, timed); err != nil {
			return err
		}
	}
	now := t.parts[len(t.parts)-1]
	now.timed = now.timed && timed
	now.last, now.length = at, p.seconds
	now.seconds += p.seconds
	t.got += p.have
	t.shown += p.seconds
	if _, err := t.out.Write(start[:n]); err != nil {
		return err
	}
	_, err = io.Copy(t.out, from)
	return err
}

// jumps says whether the clock really starts anew. Many playlists only say so.
func (t *track) jumps(k kind, at float64, timed bool) bool {
	last := t.parts[len(t.parts)-1]
	if !timed || !last.timed {
		return k != sound
	}
	return apart(k, last.last+last.length, at) > 0.5+last.length/4
}

func (t *track) begin(dir string, at float64, timed bool) (err error) {
	if err := t.shut(); err != nil {
		return err
	}
	p := &part{file: filepath.Join(dir, t.name+"-part"+strconv.Itoa(len(t.parts))), begin: at, timed: timed}
	if t.out, err = os.Create(p.file); err != nil {
		return err
	}
	t.parts, t.fresh = append(t.parts, p), false
	_, err = t.out.Write(t.head)
	return err
}

func (t *track) shut() error {
	if t.out == nil {
		return nil
	}
	err := t.out.Close()
	t.out = nil
	return err
}

// close is after the last piece, or after giving up.
func (t *track) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	err := t.shut()
	if t.next < len(t.pieces) || len(t.parts) == 0 {
		return errBroke
	}
	if err != nil {
		return disk{err}
	}
	return nil
}

// ---- AES-128

func (p *piece) unlock() cipher.BlockMode {
	b, _ := aes.NewCipher(p.k) // it only fails for a key of another length
	return cipher.NewCBCDecrypter(b, p.iv[:])
}

// reader reads what is in a piece, without lock, filling and disguise.
func (p *piece) reader(f io.Reader) io.Reader {
	if p.k != nil {
		f = &opened{from: f, mode: p.unlock(), left: p.have}
	}
	if p.pad > 0 {
		_, _ = io.CopyN(io.Discard, f, int64(p.pad)) // the next read has the error
	}
	return f
}

type opened struct {
	from io.Reader
	mode cipher.BlockMode
	left int64 // still locked
	buf  [32 << 10]byte
	open []byte
}

func (o *opened) Read(b []byte) (int, error) {
	if len(o.open) == 0 {
		if o.left == 0 {
			return 0, io.EOF
		}
		o.open = o.buf[:min(o.left, int64(len(o.buf)))]
		if _, err := io.ReadFull(o.from, o.open); err != nil {
			return 0, err
		}
		o.mode.CryptBlocks(o.open, o.open)
		if o.left -= int64(len(o.open)); o.left == 0 {
			// Some servers don't fill the last block as they should. Then all of it is video.
			if n := len(o.open); o.open[n-1] >= 1 && o.open[n-1] <= 16 {
				o.open = o.open[:n-int(o.open[n-1])]
			}
			if len(o.open) == 0 {
				return 0, io.EOF
			}
		}
	}
	n := copy(b, o.open)
	o.open = o.open[n:]
	return n, nil
}

// ---- making the film

// input is how ffmpeg is told of a track.
func (t *track) input(dir string) ([]string, error) {
	only := []string{"-protocol_whitelist", "file,pipe"}
	if len(t.parts) == 1 {
		return append(only, "-i", t.parts[0].file), nil
	}
	list := "ffconcat version 1.0\n"
	for _, p := range t.parts {
		list += fmt.Sprintf("file %s\nduration %.6f\n", filepath.Base(p.file), p.plays(t.kind))
	}
	file := filepath.Join(dir, t.name+".ffconcat")
	return append(only, "-f", "concat", "-i", file), os.WriteFile(file, []byte(list), 0o600)
}

func (g *fetcher) join(ctx context.Context, tracks []*track) error {
	video := tracks[0]
	// Next to where it goes, so that it gets there in one step. Its name can't be too long for the disk.
	made := filepath.Join(filepath.Dir(g.Out), filepath.Base(g.dir)+".mp4")
	defer os.Remove(made)
	if err := os.MkdirAll(filepath.Dir(g.Out), 0o755); err != nil {
		return disk{err}
	}
	if len(tracks) == 1 && video.plain {
		if m, err := lookMP4(video.parts[0].file); err == nil && m.early && !m.pieces {
			if host.Replace(video.parts[0].file, g.Out) == nil {
				return nil
			}
		}
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}
	for i, t := range tracks {
		if a, v := t.parts[0], video.parts[0]; i > 0 && a.timed && v.timed && t.kind == video.kind {
			if late := a.begin - v.begin; math.Abs(late) > 0.1 && math.Abs(late) < 10 {
				args = append(args, "-itsoffset", strconv.FormatFloat(late, 'f', 3, 64))
			}
		}
		in, err := t.input(g.dir)
		if err != nil {
			return disk{err}
		}
		args = append(args, in...)
	}
	if len(tracks) == 1 {
		args = append(args, "-map", "0:v:0?", "-map", "0:a?")
	} else {
		args = append(args, "-map", "0:v:0", "-map", "1:a:0")
	}
	args = append(args, "-c", "copy")
	look, ok := downloads.Look(ctx, g.FFmpeg, video.parts[0].file)
	if ok && look.HEVC() {
		args = append(args, "-tag:v", "hvc1") // Apple's players don't open hev1
	}
	var out bytes.Buffer
	code, err := ffmpeg.Run(ctx, g.FFmpeg, append(args, "-movflags", "+faststart", "-f", "mp4", made), nil, &out, &out)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if code != fine || err != nil {
		said := strings.Split(strings.TrimSpace(out.String()), "\n")
		return Unfit("ffmpeg couldn't put the video together: " + cmp.Or(said[len(said)-1], fmt.Sprint(cmp.Or(err, fmt.Errorf("it ended with %d", code)))))
	}
	m, err := lookMP4(made)
	if err != nil {
		return errors.Join(errShort, err)
	}
	for i, t := range tracks {
		is := m.seconds
		if i > 0 {
			is = m.sound
		}
		if is < t.seconds-t.slack() {
			return Unfit(fmt.Sprintf("Only %.0f of %.0f seconds arrived.", is, t.seconds))
		}
	}
	if err := host.Replace(made, g.Out); err != nil {
		return disk{err}
	}
	return nil
}

const errShort = Unfit("The finished video can't be read.")

// slack is how much shorter than the playlist says a film may be. Playlists round.
func (t *track) slack() float64 {
	s := 3 + t.seconds/100
	if t.round {
		s += float64(t.count) / 2
	}
	return s
}
