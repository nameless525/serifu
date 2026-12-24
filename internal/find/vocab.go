package find

import (
	"cmp"
	"math/bits"
	"slices"
	"unicode/utf8"
	"unsafe"
)

// vocab holds words so that the ones near to a wrong one are found by looking at all of them: the
// letters of a word fit in 64 bits, and most words are out after one comparison of those.
type vocab struct {
	ids   map[string]uint32
	list  []string
	sound []byte // how each sounds, one after the other
	ends  []uint32
	by    [long + 1]shelf // by the length of the sound
	nums  map[int][]uint32
}

type shelf struct {
	masks []uint64
	first []uint64 // the same of the first four letters
	ids   []uint32
}

func (v *vocab) add(w []byte) uint32 {
	if id, ok := v.ids[string(w)]; ok {
		return id
	}
	if v.ids == nil {
		v.ids, v.nums = map[string]uint32{}, map[int][]uint32{}
	}
	id := uint32(len(v.list))
	s := string(w)
	v.ids[s] = id
	v.list = append(v.list, s)
	from := len(v.sound)
	han := len(w) == 3 && isHanWord(s)
	if !han {
		var buf [2 * long]byte
		v.sound = sound(v.sound, narrow(buf[:0], w))
	}
	v.ends = append(v.ends, uint32(len(v.sound)))
	if n := numOf(s); n.how != noNum {
		v.nums[n.n] = append(v.nums[n.n], id)
		if n.how == digits || n.how == nth && s[0] <= '9' {
			return id // 88 is no mistake for 86
		}
	}
	if snd := v.sound[from:]; len(snd) > 0 {
		b := &v.by[min(len(snd), long)]
		b.masks, b.first, b.ids = append(b.masks, mask(snd)), append(b.first, mask(snd[:min(4, len(snd))])), append(b.ids, id)
	}
	return id
}

func (v *vocab) sounds(id uint32) []byte {
	from := uint32(0)
	if id > 0 {
		from = v.ends[id-1]
	}
	return v.sound[from:v.ends[id]]
}

// close is a word that may have been meant. cost counts mistakes, about 1 each. used is how many of
// its letters were typed, when it was not all.
type close struct {
	word uint32
	cost float32
	used uint8 // 0 for all
}

// slack is how many mistakes a word of n letters may have, and what they may cost.
func slack(n int) (int, float32) {
	switch {
	case n < 3:
		return 0, 0
	case n < 6:
		return 1, 1.2
	case n < 8:
		return 2, 1.9
	}
	return 3, 2.6
}

// ear is the cost of a word that only sounds the same. Short ones do so by chance.
func ear(n int) float32 { return min(.6, max(.25, .85-.1*float32(n))) }

type finder struct {
	quick
	snd, one []byte
}

func bytesOf(s string) []byte { return unsafe.Slice(unsafe.StringData(s), len(s)) }

// near adds words that may be meant by w, in no order. With last, w may be the start of a word.
// With latin, words are left out that only names in other scripts have.
func (v *vocab) near(out []close, f *finder, w []byte, last, latin bool) []close {
	id, known := v.ids[string(w)]
	if known {
		out = append(out, close{word: id})
	}
	if n := numOf(string(w)); n.how != noNum && !(n.how == roman && len(w) == 1) {
		for _, o := range v.nums[n.n] {
			if s := v.list[o]; (o != id || !known) && !(len(s) == 1 && s[0] > '9') { // x is a letter first
				out = append(out, close{word: o, cost: .1})
			}
		}
		if n.how == digits || w[0] >= '0' && w[0] <= '9' {
			return out
		}
	}
	if !utf8.Valid(w) || len(w) == 3 && isHanWord(string(w)) {
		return out
	}
	f.one = narrow(f.one[:0], w)
	f.snd = sound(f.snd[:0], f.one)
	n := len(f.snd)
	if n == 0 || n > long {
		return out
	}
	f.set(f.snd)
	squeezed := len(f.one) > n+2 // zzzzz sounds like z
	max, limit := slack(min(n, len(f.one)))
	if known && max > 1 {
		max, limit = 1, 1.15 // it is a word, so it is hardly two mistakes away from the right one
	}
	heard := ear(len(f.one))
	q := mask(f.snd)
	half := 0 // mistakes in the start of a word
	if last {
		half = min(max, (len(f.one)-1)/3)
	}
	front := mask(f.snd[:min(n, 4+max)])
	skip := uint64(0)
	if latin {
		skip = other
	}
	lo, hi := n-max, n+max
	if last {
		hi = long
	}
	for l := lo; l <= hi && l <= long; l++ {
		if l < 1 {
			continue
		}
		s := &v.by[l]
		most := max
		if l > n+max {
			most = half
		}
		for i, m := range s.masks {
			if m&skip != 0 || bits.OnesCount64(q&^m) > most {
				continue
			}
			// With fewer than four letters typed there is nothing yet to hold the others against.
			if !(last && n < 4) && bits.OnesCount64(s.first[i]&^front) > most {
				continue
			}
			all := l <= n+max && bits.OnesCount64(m&^other&^q) <= max
			if !all && !last {
				continue
			}
			o := s.ids[i]
			if known && o == id {
				continue
			}
			snd := v.sounds(o)
			if last && len(snd) > n+max {
				snd = snd[:n+max]
			}
			a, p := f.count(snd)
			whole, start := all && a <= max, last && p <= half
			if squeezed {
				continue
			}
			if !whole && !start {
				continue
			}
			text := bytesOf(v.list[o])
			if text[0] >= utf8.RuneSelf {
				text = snd
			}
			c := close{word: o, cost: 99}
			if whole {
				c.cost, _ = slip(f.one, text, false, limit)
				if a == 0 {
					c.cost = min(c.cost, heard)
				} else if d, _ := slip(f.snd, snd, false, limit); d+heard < c.cost {
					c.cost = d + heard
				}
			}
			if start {
				d, used := slip(f.one, text, true, limit)
				if p == 0 && d > heard {
					d, used = heard, min(len(f.one), len(text))
				} else if e, _ := slip(f.snd, snd, true, limit); e+heard < d {
					d, used = e+heard, min(len(f.one), len(text))
				}
				if used < len(text) {
					d += .04
				}
				if d < c.cost {
					c.cost, c.used = d, uint8(min(used, 255))
					if used >= len(text) {
						c.used = 0
					}
				}
			}
			if c.cost <= limit || p == 0 && start {
				out = append(out, c)
			}
		}
	}
	return out
}

// Near is a word that may have been meant. A cost of 0 is the same word.
type Near struct {
	Word uint32
	Cost float32
}

// Words is a vocabulary, for the lines. Many may read it at a time, while nobody adds.
type Words struct{ v vocab }

func (w *Words) Add(word []byte) uint32 { return w.v.add(word) }

// ID is the number of a word, if it was added.
func (w *Words) ID(word string) (uint32, bool) { id, ok := w.v.ids[word]; return id, ok }

// Near returns words it may be, the closest first. last: it may be half typed, and then all words
// that go on from it are there. A cost of .15 is an easy slip in a word of seven letters, .25 a
// wrong letter there. Of mistakes it returns the best 30, and none above .5.
func (w *Words) Near(word string, last bool) []Near {
	k := pool.Get().(*work)
	defer pool.Put(k)
	k.words.fold(word)
	if k.words.len() == 0 {
		return nil
	}
	one := append([]byte(nil), k.words.buf...) // don't is dont in the fold already
	k.close = w.v.near(k.close[:0], &k.finder, one, last, false)
	out := make([]Near, 0, min(len(k.close), 256))
	per := 1.75 / float32(max(len(one), 3))
	wrong := 0
	for _, c := range k.close {
		n := Near{c.word, c.cost * per}
		if c.used > 0 && c.cost <= .05 {
			n.Cost = .02 + min(.07, float32(len(w.v.list[c.word])-int(c.used))*.008)
		}
		if n.Cost <= .5 {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b Near) int { return cmp.Or(cmp.Compare(a.Cost, b.Cost), cmp.Compare(a.Word, b.Word)) })
	for i, n := range out {
		if n.Cost >= .1 {
			if wrong++; wrong > 30 {
				return out[:i]
			}
		}
	}
	return out
}
