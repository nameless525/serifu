//go:build inside

package ffmpeg

/*
// Where the libraries are comes from outside, in CGO_CFLAGS and CGO_LDFLAGS.
#cgo CFLAGS: -O2 -Wall -Wno-parentheses
#cgo LDFLAGS: -lavformat -lavcodec -lavutil
#cgo linux LDFLAGS: -lm
#include <stdlib.h>
#include "film.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/cgo"
	"strings"
	"unsafe"
)

const linked = true

// ends are a run's own input and outputs.
type ends struct {
	in        io.Reader
	out, errs io.Writer
}

//export film_read
func film_read(to C.uintptr_t, b *C.uint8_t, n C.int) C.int {
	in := cgo.Handle(to).Value().(*ends).in
	if in == nil {
		return 0
	}
	for {
		got, err := in.Read(unsafe.Slice((*byte)(b), n))
		switch {
		case got > 0:
			return C.int(got)
		case errors.Is(err, io.EOF):
			return 0
		case err != nil:
			return -1
		}
	}
}

//export film_write
func film_write(to C.uintptr_t, where C.int, b *C.uint8_t, n C.int) C.int {
	e := cgo.Handle(to).Value().(*ends)
	w := e.errs
	if where == C.FILM_OUT {
		w = e.out
	}
	if _, err := w.Write(unsafe.Slice((*byte)(b), n)); err != nil {
		return -1
	}
	return n
}

// lent is memory of C's that is given back in one go.
type lent []unsafe.Pointer

func (l *lent) text(s string) *C.char {
	p := C.CString(s)
	*l = append(*l, unsafe.Pointer(p))
	return p
}

// some is text, or NULL for nothing.
func (l *lent) some(s string) *C.char {
	if s == "" {
		return nil
	}
	return l.text(s)
}

func room[T any](l *lent, n int) (first *T, all []T) {
	if n == 0 {
		return nil, nil
	}
	p := C.calloc(C.size_t(n), C.size_t(unsafe.Sizeof(*first)))
	if p == nil {
		panic("out of memory")
	}
	*l = append(*l, p)
	first = (*T)(p)
	return first, unsafe.Slice(first, n)
}

func (l *lent) choices(from []choice) (*C.film_choice, C.int) {
	first, all := room[C.film_choice](l, len(from))
	for i, c := range from {
		all[i] = C.film_choice{streams: l.text(c.streams), value: l.text(c.value)}
	}
	return first, C.int(len(from))
}

func (l *lent) free() {
	for _, p := range *l {
		C.free(p)
	}
}

func inside(ctx context.Context, args []string, in io.Reader, out, errs io.Writer) (int, error) {
	c, err := read(args)
	if err == nil {
		for _, s := range c.in {
			err = errors.Join(err, ownPipe(s.url, "0"))
		}
		err = errors.Join(err, ownPipe(c.out, "1"))
	}
	if err != nil {
		fmt.Fprintln(errs, err)
		return failed, nil
	}
	name := "ffmpeg version " + C.GoString(C.film_version()) + ", the part of it that Serifu needs"
	switch {
	case c.version:
		fmt.Fprintln(out, name)
		return fine, nil
	case c.help != nil:
		help(*c.help, errs)
		return fine, nil
	case !c.quiet && c.level >= levels["info"]:
		fmt.Fprintln(errs, name)
	}

	var l lent
	defer l.free()
	f, _ := room[C.film](&l, 1)
	h := cgo.NewHandle(&ends{in, out, errs})
	defer h.Delete()
	f.to, f.level, f.stats = C.uintptr_t(h), C.int(c.level), C.int(c.stats)
	first, sources := room[C.film_source](&l, len(c.in))
	for i, s := range c.in {
		sources[i] = C.film_source{url: l.text(s.url), format: l.some(s.format), offset: l.some(s.offset), safe: l.some(s.safe), own: number(isPipe(s.url))}
	}
	f.in, f.ins = first, C.int(len(c.in))
	maps, all := room[*C.char](&l, len(c.maps))
	for i, m := range c.maps {
		all[i] = l.text(m)
	}
	f.maps, f.map_count = maps, C.int(len(c.maps))
	f.out, f.format, f.own, f.over = l.some(c.out), l.some(c.format), number(isPipe(c.out)), number(c.over)
	f.codecs, f.codec_count = l.choices(c.codecs)
	f.tags, f.tag_count = l.choices(c.tags)
	f.muxing, f.muxing_count = l.choices(c.muxing)
	f.no_video, f.no_sound = number(strings.Contains(c.without, "v")), number(strings.Contains(c.without, "a"))
	f.no_text, f.no_data = number(strings.Contains(c.without, "s")), number(strings.Contains(c.without, "d"))

	told := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(told); C.film_stop(f) })
	r := C.film_make(f)
	if !stop() {
		<-told // f is only given back when nobody touches it any more
	}
	switch {
	case r >= 0:
		return fine, nil
	case ctx.Err() != nil:
		return stopped, ctx.Err()
	}
	return failed, nil
}

func number(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// ownPipe refuses the handles of the program around this.
func ownPipe(url, own string) error {
	if n, ok := strings.CutPrefix(url, "pipe:"); ok && n != "" && n != own {
		return fmt.Errorf("Only pipe:%s is possible here, not %s.", own, url)
	}
	return nil
}

// help answers what ani-cli asks: whether there is a reader for HLS, and what it can do.
func help(about string, errs io.Writer) {
	name, ok := strings.CutPrefix(about, "demuxer=")
	if !ok {
		fmt.Fprintln(errs, "This ffmpeg copies video and sound into another file, and turns subtitles into another kind.")
		return
	}
	s := C.CString(name)
	defer C.free(unsafe.Pointer(s))
	if C.film_reads(s) != 0 {
		fmt.Fprintf(errs, "Demuxer %s\n", name)
	} else {
		fmt.Fprintf(errs, "Unknown format '%s'.\n", name)
	}
}
