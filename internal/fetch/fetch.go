// Package fetch gets a video from a server: all of it or an error, never a film with holes. It is
// polite about it, and it never asks an address that the relay would not.
package fetch

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"serifu/internal/relay"
)

// Film is what to get and where it goes.
type Film struct {
	URL, Audio             string // Audio is "" when the sound comes with the picture, or the playlist says where it is
	Referer, Origin, Agent string
	AtOnce                 int    // how many pieces, 8 when 0
	Out                    string // the mp4 to write
	Temp                   string // the folder for pieces, next to Out when ""
	FFmpeg                 string
	Client                 *http.Client // nil reaches public addresses only
	Tell                   func(Progress)
}

const (
	mostAtOnce = 8
	idleLimit  = 20       // seconds without a byte
	maxList    = 4 << 20  // bytes of a playlist
	maxSkip    = 32 << 20 // to throw away for a server that ignores ranges
	further    = 64 << 10 // a try that got this much further was no failure
	chunk      = 8 << 20  // of a plain file, at least
	maxChunks  = 64
)

var (
	errEmpty = errors.New("the server sent nothing")
	errPage  = errors.New("the server sent something that isn't video")
	errBroke = errors.New("the connection broke")
	errQuiet = errors.New("the server says nothing")
)

// disk is a failure of this computer, which no server can help with.
type disk struct{ error }

func (d disk) Unwrap() error { return d.error }

type fetcher struct {
	Film
	gate   *gate
	dir    string
	bytes  atomic.Int64 // on disk, or already in a part
	pieces atomic.Int64
	bufs   sync.Pool

	mu   sync.Mutex
	keys map[string]*key
}

type key struct {
	sync.Mutex
	b []byte
}

// Get fetches a film. When it fails or is stopped it leaves nothing behind.
func Get(ctx context.Context, f Film) (err error) {
	if f.FFmpeg == "" {
		return Unfit("Downloads need ffmpeg, and it isn't there.")
	}
	if f.Client == nil {
		f.Client = relay.Client(relay.Transport(false))
		defer f.Client.CloseIdleConnections()
	}
	if f.AtOnce <= 0 || f.AtOnce > mostAtOnce {
		f.AtOnce = mostAtOnce
	}
	f.Temp = cmp.Or(f.Temp, filepath.Dir(f.Out))
	if err := os.MkdirAll(f.Temp, 0o755); err != nil {
		return disk{err}
	}
	dir, err := os.MkdirTemp(f.Temp, ".fetch-")
	if err != nil {
		return disk{err}
	}
	defer clean(dir)
	g := &fetcher{Film: f, gate: newGate(f.AtOnce), dir: dir, keys: map[string]*key{},
		bufs: sync.Pool{New: func() any { b := make([]byte, 64<<10); return &b }}}

	var tracks []*track
	stop := g.report(&tracks)
	defer stop()
	video, err := g.open(ctx, "video", f.URL)
	if err != nil {
		return err
	}
	all := []*track{video.track}
	if from := cmp.Or(f.Audio, video.audio); from != "" {
		audio, err := g.open(ctx, "audio", from)
		if err != nil {
			return err
		}
		all = append(all, audio.track)
	}
	g.mu.Lock()
	tracks = all
	g.mu.Unlock()
	if err := g.all(ctx, all); err != nil {
		return err
	}
	stop()
	return g.join(ctx, all)
}

// clean removes a folder. Windows may still be looking at what is in it.
func clean(dir string) {
	for n := range 20 {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(time.Duration(n) * 10 * time.Millisecond)
	}
}

// ---- finding out what there is

type found struct {
	*track
	audio string // where the sound is, when it is elsewhere
}

func (g *fetcher) open(ctx context.Context, name, address string) (f found, err error) {
	for range 3 {
		l, err := g.list(ctx, address)
		if err != nil {
			return f, err
		}
		if l.body == nil {
			f.track = plain(name, address, l.size, l.ranges)
			return f, nil
		}
		if !isMaster(l.body) {
			pieces, err := parse(l.body, l.base)
			if err != nil {
				return f, err
			}
			f.track = newTrack(name, pieces)
			return f, nil
		}
		audio := ""
		if address, audio, err = best(l.body, l.base); err != nil {
			return f, err
		}
		f.audio = cmp.Or(f.audio, audio)
	}
	return f, errPlaylist
}

// plain cuts a file into stretches, when its server can send those.
func plain(name, address string, size int64, ranges bool) *track {
	t := &track{name: name, plain: true, size: max(size, 0)}
	if !ranges || size < 2*chunk {
		t.pieces = []*piece{{url: address, of: t}}
		return t
	}
	step := max(chunk, size/maxChunks+1)
	for off := int64(0); off < size; off += step {
		t.pieces = append(t.pieces, &piece{url: address, off: off, len: min(step, size-off), n: len(t.pieces), of: t})
	}
	return t
}

type listed struct {
	body []byte // nil when it is no playlist, and then the next two say what the server says of it
	base *url.URL

	size   int64
	ranges bool
}

func (g *fetcher) list(ctx context.Context, address string) (l listed, err error) {
	err = g.insist(ctx, func(ctx context.Context) (bool, error) {
		return false, g.read(ctx, address, func(resp *http.Response, r io.Reader) error {
			head := make([]byte, 1024)
			n, err := io.ReadFull(r, head)
			if err != nil && err != io.EOF && (err != io.ErrUnexpectedEOF || resp.ContentLength > int64(n)) {
				return broke(err)
			}
			switch head = head[:n]; {
			case n == 0:
				return errEmpty
			case relay.IsPage(head):
				return errPage
			case !relay.IsPlaylist(head):
				l.size, l.ranges = resp.ContentLength, resp.Header.Get("Accept-Ranges") == "bytes"
				return nil
			}
			rest, err := io.ReadAll(io.LimitReader(r, maxList))
			if err != nil {
				return broke(err)
			}
			if len(rest) == maxList {
				return errPlaylist
			}
			l.body, l.base = append(head, rest...), resp.Request.URL
			return nil
		})
	})
	return l, err
}

// key returns the key at an address. Everybody else who wants it waits for whoever asks first.
func (g *fetcher) key(ctx context.Context, address string) ([]byte, error) {
	g.mu.Lock()
	k := g.keys[address]
	if k == nil {
		k = &key{}
		g.keys[address] = k
	}
	g.mu.Unlock()
	k.Lock()
	defer k.Unlock()
	if k.b != nil {
		return k.b, nil
	}
	if data, ok := strings.CutPrefix(address, "data:"); ok {
		how, text, _ := strings.Cut(data, ",")
		b, err := base64.StdEncoding.DecodeString(text)
		if err != nil || !strings.HasSuffix(how, ";base64") || len(b) != 16 {
			return nil, errKey
		}
		k.b = b
		return b, nil
	}
	err := g.insist(ctx, func(ctx context.Context) (bool, error) {
		return false, g.read(ctx, address, func(_ *http.Response, r io.Reader) error {
			b, err := io.ReadAll(io.LimitReader(r, 1024))
			switch {
			case err != nil:
				return broke(err)
			case len(b) == 0:
				return errEmpty
			case relay.IsPage(b):
				return errPage
			case len(b) != 16:
				return errKey
			}
			k.b = b
			return nil
		})
	})
	return k.b, err
}

// ---- asking

// insist tries until it works, or until there is no point any more. try says whether it got a good deal
// further than the time before, though not all the way.
func (g *fetcher) insist(ctx context.Context, try func(context.Context) (moved bool, err error)) error {
	for n := 1; ; n++ {
		turn, err := g.gate.enter(ctx)
		if err != nil {
			return err
		}
		moved, err := try(ctx)
		var unfit Unfit
		var ours disk
		over := ctx.Err() != nil || errors.As(err, &unfit) || errors.As(err, &ours)
		row := 0
		switch {
		case err == nil:
			g.gate.well(turn)
		case !over && !moved:
			row = g.gate.refuse(turn, err)
		}
		g.gate.leave() // only now, or another request would slip out before the gate closes
		switch {
		case err == nil:
			return nil
		case over:
			return cmp.Or(ctx.Err(), err)
		case moved:
			n = 0
		case n >= tries(err) || row >= triesAll:
			return &GaveUp{err, max(n, row)}
		}
	}
}

func (g *fetcher) ask(ctx context.Context, address string, head http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil || req.URL.Scheme != "https" && req.URL.Scheme != "http" || req.URL.Host == "" {
		return nil, errAddress
	}
	if head != nil {
		req.Header = head
	}
	req.Header.Set("User-Agent", cmp.Or(g.Agent, relay.DefaultAgent))
	req.Header.Set("Accept", "*/*")
	if g.Referer != "" {
		req.Header.Set("Referer", g.Referer)
	}
	if g.Origin != "" {
		req.Header.Set("Origin", g.Origin)
	}
	resp, err := g.Client.Do(req)
	var u *url.Error
	switch {
	case errors.Is(err, relay.ErrPrivate):
		return nil, errAddress
	case errors.As(err, &u): // it begins with the address, which helps nobody and may hold a token
		return nil, u.Err
	}
	return resp, err
}

// read asks for something small, and gives f what comes.
func (g *fetcher) read(ctx context.Context, address string, f func(*http.Response, io.Reader) error) error {
	resp, err := g.ask(ctx, address, nil)
	if err != nil {
		return err
	}
	w := watch(resp.Body)
	defer w.stop()
	if resp.StatusCode != http.StatusOK {
		return refusal(resp)
	}
	return f(resp, w)
}

func refusal(resp *http.Response) error {
	return &status{resp.StatusCode, retryAfter(resp.Header, time.Now())}
}

func broke(err error) error { return fmt.Errorf("%w (%v)", errBroke, err) }

// watched ends a body that has gone quiet.
type watched struct {
	io.ReadCloser
	timer *time.Timer
}

func watch(body io.ReadCloser) watched {
	return watched{body, time.AfterFunc(idleLimit*second, func() { body.Close() })}
}

func (w watched) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	w.timer.Reset(idleLimit * second)
	return n, err
}

func (w watched) stop() {
	w.timer.Stop()
	w.Close()
}

// ---- the pieces

// all fetches every piece. They go into the parts in order, as soon as those before them are there.
func (g *fetcher) all(ctx context.Context, tracks []*track) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	todo := make(chan *piece)
	var wg sync.WaitGroup
	for range g.AtOnce {
		wg.Go(func() {
			for p := range todo {
				if err := g.piece(ctx, p); err != nil {
					cancel(err)
				}
			}
		})
	}
feed:
	for _, t := range tracks {
		for _, p := range t.pieces {
			select {
			case todo <- p:
			case <-ctx.Done():
				break feed
			}
		}
	}
	close(todo)
	wg.Wait()
	for _, t := range tracks {
		if err := t.close(); err != nil {
			cancel(err)
		}
	}
	return context.Cause(ctx)
}

func (g *fetcher) piece(ctx context.Context, p *piece) error {
	p.file = filepath.Join(g.dir, p.of.name+"-"+strconv.Itoa(p.n))
	if p.key != "" {
		var err error
		if p.k, err = g.key(ctx, p.key); err != nil {
			return err
		}
	}
	if err := g.insist(ctx, func(ctx context.Context) (bool, error) { return g.try(ctx, p) }); err != nil {
		return err
	}
	if !p.of.plain && !p.head {
		g.pieces.Add(1)
	}
	return p.of.add(p, g.dir)
}

// try asks for a piece, or for what is missing of it.
func (g *fetcher) try(ctx context.Context, p *piece) (moved bool, err error) {
	f, err := os.OpenFile(p.file, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, disk{err}
	}
	defer f.Close()
	restart := func() { g.bytes.Add(-p.have); p.have = 0 }

	ask := http.Header{"Accept-Encoding": {"identity"}}
	switch {
	case p.len > 0:
		ask.Set("Range", fmt.Sprintf("bytes=%d-%d", p.off+p.have, p.off+p.len-1))
	case p.have > 0:
		ask.Set("Range", fmt.Sprintf("bytes=%d-", p.have))
	}
	if p.have > 0 && p.etag != "" {
		ask.Set("If-Range", p.etag)
	}
	resp, err := g.ask(ctx, p.url, ask)
	if err != nil {
		return false, err
	}
	body := watch(resp.Body)
	defer body.stop()

	left := resp.ContentLength // -1 when the server doesn't say
	switch resp.StatusCode {
	case http.StatusPartialContent:
		from, all, ok := contentRange(resp.Header)
		if !ok || from != p.off+p.have || p.len == 0 && p.size > 0 && all > 0 && all != p.size || p.of.plain && p.of.size > 0 && all > 0 && all != p.of.size {
			restart() // it is not the file it was
			return false, errBroke
		}
		if left < 0 && p.len == 0 && all > 0 {
			left = all - from
		}
	case http.StatusOK: // all of it, whatever was asked for
		if restart(); p.len > 0 {
			if p.off+p.len > maxSkip {
				return false, errRanges
			}
			if _, err := io.CopyN(io.Discard, body, p.off); err != nil {
				return false, broke(err)
			}
			left = p.len
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if p.have == 0 {
			return false, refusal(resp)
		}
		restart()
		return false, errBroke
	default:
		return false, refusal(resp)
	}
	if p.len > 0 {
		if left >= 0 && left != p.len-p.have {
			restart()
			return false, errBroke
		}
		left = p.len - p.have
	}
	if left >= 0 {
		p.size = p.have + left
	}
	if p.etag = resp.Header.Get("ETag"); strings.HasPrefix(p.etag, "W/") {
		p.etag = ""
	}
	if err := f.Truncate(p.have); err != nil {
		return false, disk{err}
	}

	buf := g.bufs.Get().(*[]byte)
	defer g.bufs.Put(buf)
	for left < 0 || p.have < p.size {
		b := *buf
		if left >= 0 {
			b = b[:min(int64(len(b)), p.size-p.have)]
		}
		n, err := body.Read(b)
		if n > 0 {
			if _, err := f.WriteAt(b[:n], p.have); err != nil {
				return false, disk{err}
			}
			p.have += int64(n)
			g.bytes.Add(int64(n))
		}
		if err == io.EOF && left < 0 {
			break
		}
		if err != nil && (left < 0 || p.have < p.size) {
			moved = p.have >= p.most+further
			p.most = max(p.most, p.have)
			return moved, broke(err)
		}
	}
	// Before HTTP/1.1 the end of an answer and a broken connection look the same.
	unsure := left < 0 && resp.ProtoMajor == 1 && len(resp.TransferEncoding) == 0
	if err := p.judge(f, unsure); err != nil {
		restart()
		return false, err
	}
	return false, nil
}

func contentRange(h http.Header) (from, all int64, ok bool) {
	r, ok := strings.CutPrefix(h.Get("Content-Range"), "bytes ")
	span, total, _ := strings.Cut(r, "/")
	first, _, dash := strings.Cut(span, "-")
	from, err := strconv.ParseInt(first, 10, 64)
	all, _ = strconv.ParseInt(total, 10, 64)
	return from, all, ok && dash && err == nil
}

// judge looks at a piece that has come to its end.
func (p *piece) judge(f *os.File, unsure bool) error {
	if p.have == 0 {
		return errEmpty
	}
	b := make([]byte, min(p.have, headLen))
	if _, err := f.ReadAt(b, 0); err != nil {
		return disk{err}
	}
	if relay.IsPage(b) {
		return errPage
	}
	if p.of.plain {
		return nil
	}
	if p.k != nil {
		if p.have%16 != 0 {
			return errBroke
		}
		b = b[:len(b)&^15]
		p.unlock().CryptBlocks(b, b)
	}
	p.kind, p.pad = kindOf(b)
	if p.kind == unknown && p.k != nil {
		return errKey
	}
	if p.kind == unknown || !p.of.agree(p.kind) {
		return errPage
	}
	if unsure && p.kind == stream && p.k == nil && (p.have-int64(p.pad))%packet != 0 && p.twin != p.have {
		p.twin = p.have // the same again, and it is all there is
		return errBroke
	}
	return nil
}
