package find

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var opened = sync.OnceValue(func() *Index {
	x, err := Open(Titles)
	if err != nil {
		panic(err)
	}
	return x
})

func catalogue(t testing.TB) *Index {
	if len(Titles) == 0 {
		t.Skip("built apart from the catalogue")
	}
	return opened()
}

// TestLook prints what a search finds: SERIFU_FIND='atack on titan|mappa' go test ./internal/find -run Look -v
// With SERIFU_LIST=1 it prints what the first kind of each has.
func TestLook(t *testing.T) {
	qs := os.Getenv("SERIFU_FIND")
	if qs == "" {
		t.Skip("set SERIFU_FIND to look at an answer")
	}
	x := catalogue(t)
	if os.Getenv("SERIFU_WHY") != "" {
		debug = t.Logf
	}
	list := os.Getenv("SERIFU_LIST") != ""
	for _, q := range strings.Split(qs, "|") {
		if list {
			a := x.Find(Ask{Text: q, Limit: 1})
			if len(a.Kinds) == 0 {
				fmt.Printf("\n%s: no kind\n", q)
				continue
			}
			fmt.Printf("\n%s\n", a.Kinds[0].Label)
			for _, id := range x.List(a.Kinds[0].Terms)[:min(12, a.Kinds[0].Count)] {
				d, _ := x.Doc(id)
				fmt.Printf("   %-7s %d w%.2f k%d %s\n", d.Format, d.Year, d.Weight, len(d.Kinds), d.Names[0])
			}
			continue
		}
		at := time.Now()
		a := x.Find(Ask{Text: q, Limit: 8})
		fmt.Printf("\n%q  %v  sure %.2f  loose %q\n", q, time.Since(at).Round(time.Microsecond), a.Sure, a.Loose)
		for _, k := range a.Kinds {
			fmt.Printf("   kind %.2f %s %d\n", k.Score, k.Label, k.Count)
		}
		for _, h := range a.Hits {
			d, _ := x.Doc(h.ID)
			fmt.Printf("   %.3f %6d %-7s %d w%.2f ep%q %v | %s | %s %v\n", h.Score, h.ID, d.Format, d.Year, d.Weight, h.Ep, h.Exact, d.Names[0], h.Name, h.Marks)
		}
	}
}
