package find

import (
	"cmp"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// People type letter by letter and look at every step. A show that is there has to stay.
func TestTyping(t *testing.T) {
	x := catalogue(t)
	all := x.List(Terms{})
	known := func(id int) float32 { d, _ := x.Doc(id); return d.Weight }
	slices.SortFunc(all, func(a, b int) int { return cmp.Or(cmp.Compare(known(b), known(a)), cmp.Compare(a, b)) })
	type typed struct {
		name  string
		root  int32
		there []bool // after i letters
		saw   []string
	}
	v := x.view.Load()
	var names []*typed
	for _, id := range all[:300] {
		d, _ := x.Doc(id)
		_, w := v.find(int32(id))
		for i, n := range d.Names[:2] {
			if i == 1 && n == d.Names[0] || !isLatin(n) {
				continue
			}
			names = append(names, &typed{name: strings.ToLower(n), root: w.root})
		}
	}
	if every > 1 {
		names = names[:len(names)/every]
	}
	var wait sync.WaitGroup
	for at := range runtime.GOMAXPROCS(0) {
		wait.Go(func() {
			for i := at; i < len(names); i += runtime.GOMAXPROCS(0) {
				n := names[i]
				r := []rune(n.name)
				for l := range min(len(r), 40) + 1 {
					there, saw := false, ""
					if l > 1 {
						a := x.Find(Ask{Text: string(r[:l]), Limit: 4})
						for _, h := range a.Hits {
							_, w := v.find(int32(h.ID))
							there = there || w.root == n.root
							saw += h.Name + "; "
						}
					}
					n.there, n.saw = append(n.there, there), append(n.saw, saw)
				}
			}
		})
	}
	wait.Wait()
	show := os.Getenv("SERIFU_MISSES") != ""
	var six, sixAll, four, fourAll, kept, steps float64
	for _, n := range names {
		r := []rune(n.name)
		for l := 2; l < len(n.there); l++ {
			if l < len(r) && r[l-1] == ' ' {
				continue // the same as the step before
			}
			ok := n.there[l]
			if l >= 4 {
				fourAll++
				if ok {
					four++
				}
			}
			if l >= 6 {
				sixAll++
				if ok {
					six++
				} else if show {
					t.Logf("not there %-32q of %-40q %.120s", string(r[:l]), n.name, n.saw[l])
				}
			}
			if n.there[l-1] {
				steps++
				if ok {
					kept++
				} else if show {
					t.Logf("lost      %-32q of %-40q %.120s", string(r[:l]), n.name, n.saw[l])
				}
			}
		}
	}
	for _, c := range []struct {
		what           string
		got, all, want float64
	}{{"from 6 letters", six, sixAll, 98}, {"from 4 letters", four, fourAll, 92}, {"stays", kept, steps, 99}} {
		p := c.got / c.all * 100
		t.Logf("%-16s %6.0f steps  %5.1f %% (%g)", c.what, c.all, p, c.want)
		if p < c.want {
			t.Errorf("%s: below its bar", c.what)
		}
	}
}
