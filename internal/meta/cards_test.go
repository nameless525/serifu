package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/model"
)

// anilist answers a Look: every ID but those over 1000, and every search with show 500 and a Kettle.
func anilist(t *testing.T, before func(n int, w http.ResponseWriter, vars map[string]any) (done bool)) (*Client, *[]map[string]any) {
	var mu sync.Mutex
	var asked []map[string]any
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Variables map[string]any }
		json.NewDecoder(r.Body).Decode(&q)
		mu.Lock()
		asked = append(asked, q.Variables)
		n := len(asked)
		mu.Unlock()
		if before != nil && before(n, w, q.Variables) {
			return
		}
		one := func(id int) string {
			return fmt.Sprintf(`{"id":%d,"type":"ANIME","title":{"romaji":"Show %[1]d"},"status":"FINISHED","isAdult":%t}`, id, id == 666)
		}
		parts := []string{}
		for k, v := range q.Variables {
			switch k[0] {
			case 'i':
				var ms []string
				for _, id := range v.([]any) {
					if n := int(id.(float64)); n <= 1000 {
						ms = append(ms, one(n))
					}
				}
				parts = append(parts, `"cards":{"media":[`+strings.Join(ms, ",")+`]}`)
			case 't':
				parts = append(parts, fmt.Sprintf(`%q:{"media":[%s]}`, k, one(500)))
			case 'n':
				parts = append(parts, fmt.Sprintf(`"c%s":{"characters":[{"id":1,"favourites":5,"name":{"full":"Tea  Kettle","alternative":["", "Pot"]},"media":{"nodes":[%s,%s]}},{"id":2,"name":{"full":"Adults Only"},"media":{"nodes":[%[2]s]}}]}`, k[1:], one(666), one(3)),
					fmt.Sprintf(`"s%s":{"staff":[{"id":1,"name":{"full":"A Kettle"},"primaryOccupations":["Animator","Director"],"staffMedia":{"edges":[{"staffRole":"Script","node":%s}]}},{"id":9,"name":{"full":"In Betweener"},"staffMedia":{"edges":[{"staffRole":"Key Animation","node":%[2]s}]}}]}`, k[1:], one(4)))
			}
		}
		fmt.Fprintf(w, `{"data":{%s}}`, strings.Join(parts, ","))
	})
	t.Cleanup(c.Flush)
	return c, &asked
}

func TestOneRequestBringsEverything(t *testing.T) {
	c, asked := anilist(t, nil)
	var met, lost []int
	c.Met = func(l []model.Show) {
		for _, x := range l {
			met = append(met, x.ID)
		}
	}
	c.Lost = func(ids []int) { lost = append(lost, ids...) }
	w := Wanted{Cards: []int{1, 2, 666, 2000}, Titles: []string{" Boat  SONG "}, Names: []string{"kettle"}}
	for range 3 {
		c.Look(t.Context(), w)
	}
	if len(*asked) != 1 || (*asked)[0]["t0"] != "boat song" {
		t.Fatalf("asked %v", *asked)
	}
	if k := c.PeekCards(w.Cards); len(k.Shows) != 2 || !slices.Equal(k.Gone, []int{666, 2000}) || len(k.Lack) != 0 {
		t.Errorf("%+v", k)
	}
	if !slices.Equal(met, []int{1, 2, 500}) || !slices.Equal(lost, []int{666, 2000}) {
		t.Errorf("met %v, lost %v", met, lost)
	}
	p, ok := c.PeekPeople("kettle")
	if !ok || len(p) != 2 || p[0].Name != "Tea Kettle" || p[0].Show.ID != 3 || len(p[0].Names) != 1 || p[1].Does != "Director" || p[1].Show.ID != 4 {
		t.Errorf("%+v", p)
	}

	c.Flush()
	again := NewClient(filepath.Dir(c.cards.path), "1")
	again.AniListURL = c.AniListURL
	if again.Look(t.Context(), w); len(*asked) != 1 {
		t.Error("it forgot everything when it was closed")
	}
	n := 0
	if gone := again.EachCard(func(model.Show) { n++ }); n != 3 || len(gone) != 2 {
		t.Errorf("%d cards, %v gone", n, gone)
	}
}

func TestOldCardsAreShownAndRefreshed(t *testing.T) {
	c, asked := anilist(t, nil)
	day := int64(86400)
	now := time.Now().Unix()
	airs := model.Show{Card: model.Card{ID: 1, Status: "RELEASING"}}
	done := model.Show{Card: model.Card{ID: 2, Status: "FINISHED"}}
	c.meet([]model.Show{airs, done})
	c.cards.shows[1].at -= day
	c.cards.shows[2].at -= day
	if k := c.PeekCards([]int{1, 2}); len(k.Shows) != 2 || !slices.Equal(k.Tired, []int{1}) {
		t.Fatalf("%+v", k)
	}
	if got := c.Cards(t.Context(), []int{1, 2}); len(got) != 2 {
		t.Errorf("%+v", got)
	}
	for end := time.Now().Add(5 * time.Second); len(c.PeekCards([]int{1}).Tired) > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if k := c.PeekCards([]int{1}); len(k.Tired) > 0 || k.Shows[1].Title.Romaji != "Show 1" || len(*asked) != 1 {
		t.Errorf("%+v after %d requests", k, len(*asked))
	}
	c.cards.open()
	c.cards.shows[7] = &card{at: now - 40*day}
	c.cards.mu.Unlock()
	if k := c.PeekCards([]int{7}); len(k.Lack) != 1 {
		t.Errorf("a show that was gone a month ago may be there now: %+v", k)
	}
}

func TestNobodyWaitsNobodyAsks(t *testing.T) {
	c, asked := anilist(t, nil)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	c.Look(gone, Wanted{Cards: []int{1}})
	if len(*asked) != 0 {
		t.Error("a request for somebody who left")
	}

	// Somebody who leaves while the answer is on its way has paid for it.
	c, asked = anilist(t, func(_ int, _ http.ResponseWriter, _ map[string]any) bool {
		time.Sleep(100 * time.Millisecond)
		return false
	})
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	c.Look(short, Wanted{Cards: []int{1}})
	if len(c.PeekCards([]int{1}).Lack) != 1 {
		t.Error("it waited")
	}
	c.Look(t.Context(), Wanted{Cards: []int{1}})
	if len(c.PeekCards([]int{1}).Shows) != 1 || len(*asked) != 1 {
		t.Errorf("%d requests", len(*asked))
	}
}

func TestTooManyLooksStop(t *testing.T) {
	saved := patience
	defer func() { patience = saved }()
	for i := range patience {
		patience[i].wait = min(patience[i].wait, time.Millisecond)
	}
	c, asked := anilist(t, nil)
	for i := range 40 {
		c.Look(t.Context(), Wanted{Titles: []string{fmt.Sprint("show ", i)}})
	}
	if len(*asked) != 20 {
		t.Errorf("%d requests in a minute", len(*asked))
	}
}

func TestBadAnswersAreNotRemembered(t *testing.T) {
	w := Wanted{Cards: []int{1, 2, 3}, Titles: []string{"boat"}, Names: []string{"kettle"}}
	for name, answer := range map[string]string{
		"nothing": ``, "html": `<html>`, "null": `null`, "no data": `{"data":null}`, "nulls": `{"data":{"cards":null,"t0":null,"c0":null,"s0":null}}`,
		"strings": `{"data":{"cards":"x","t0":[1]}}`, "wrong inside": `{"data":{"cards":{"media":{"id":1}},"t0":{"media":null},"c0":{"characters":7},"s0":{}}}`,
		"empty": `{"data":{"cards":{"media":[]}}}`, "error": `{"errors":[{"message":"Internal Server Error","status":500}],"data":null}`,
	} {
		c, asked := anilist(t, func(n int, w http.ResponseWriter, _ map[string]any) bool {
			if n == 1 {
				io.WriteString(w, answer)
			}
			return n == 1
		})
		c.Look(t.Context(), w)
		if k := c.PeekCards(w.Cards); len(k.Lack) != 3 {
			t.Errorf("%s: %+v", name, k)
		}
		if c.Look(t.Context(), w); len(*asked) != 2 || !c.Unasked(w).None() {
			t.Errorf("%s: it isn't asked again", name)
		}
	}
	// One part fails, the others are used.
	c, _ := anilist(t, func(n int, w http.ResponseWriter, _ map[string]any) bool {
		io.WriteString(w, `{"errors":[{"message":"x","status":500}],"data":{"cards":{"media":[{"id":1}]},"t0":null}}`)
		return true
	})
	c.Look(t.Context(), Wanted{Cards: []int{1}, Titles: []string{"boat"}})
	if rest := c.Unasked(w); len(rest.Titles) != 1 || len(rest.Cards) != 2 {
		t.Errorf("%+v", rest)
	}
}

func TestCardsOnDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, CardsFile)
	for _, junk := range []string{"", "x", cardsHead, cardsHead + "c\n\nq\t\t\nc\t1\t2", cardsHead + "c\tx\t1\t1\t{}\nc\t5\t1\t1\t{\"id\":6}\nc\t7\tnow\t1\t{}\nq\ta\t1\t[\nq\tn x\t99999999999\t{\"people\":[{}]}\n"} {
		os.WriteFile(path, []byte(junk), 0o600)
		c := NewClient(dir, "1")
		if k := c.PeekCards([]int{1, 5, 7}); len(k.Shows) != 0 {
			t.Errorf("%q: %+v", junk, k)
		}
		if p, _ := c.PeekPeople("x"); len(p) != 0 {
			t.Errorf("%+v", p)
		}
	}
	c := NewClient(dir, "1")
	var l []model.Show
	for id := 1; id <= maxCards+100; id++ {
		l = append(l, model.Show{Card: model.Card{ID: id, Title: model.Title{Main: "A\tname\nin lines"}}})
	}
	c.meet(l)
	c.cards.open()
	for id := range 100 {
		c.cards.shows[id+1].used -= 1000
	}
	c.cards.mu.Unlock()
	c.Flush()
	c.Prune(0)
	c = NewClient(dir, "1")
	k := c.PeekCards([]int{1, 100, 101, maxCards + 100})
	if len(c.cards.shows) != maxCards || !slices.Equal(k.Lack, []int{1, 100}) || k.Shows[101].Title.Main != "A\tname\nin lines" {
		t.Errorf("%d left, %+v", len(c.cards.shows), k)
	}
}

func BenchmarkCardsLoad(b *testing.B) {
	dir := b.TempDir()
	c := NewClient(dir, "1")
	var l []model.Show
	for id := 1; id <= maxCards; id++ {
		l = append(l, model.Show{Card: model.Card{ID: id, Title: model.Title{Main: strings.Repeat("x", 1000)}}})
	}
	c.meet(l)
	c.Flush()
	for b.Loop() {
		NewClient(dir, "1").PeekCards([]int{1})
	}
}
