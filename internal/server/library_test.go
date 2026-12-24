package server

import (
	"fmt"
	"net/url"
	"testing"

	"serifu/internal/model"
)

// The lines are those of vtt in server_test.go, at 10, 20 and 90 seconds.
func TestLinesForgiveButGiveNothingAway(t *testing.T) {
	w := newWorld(t)
	s := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"1","mode":"sub"}`))
	w.do("GET", s.Cues, "")
	look := func(q string) []model.Quote {
		return get[[]model.Quote](t, w.do("GET", "/api/quotes?q="+url.QueryEscape(q), ""))
	}
	if l := look("the kettle is still broken"); len(l) != 0 {
		t.Errorf("a line of an episode that nobody has begun: %+v", l)
	}
	w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":25,"dur":100,"mode":"sub"}`)
	for q, want := range map[string]string{
		"the kettle is still broken": "[[0 26]]", "my kettel is still broken": "[[4 26]]", "still broke": "[[14 25]]", "kettle breaks": "[[4 10] [20 26]]",
	} {
		if l := look(q); len(l) != 1 || l[0].S != 10 || fmt.Sprint(l[0].Marks) != want || l[0].After != "It whistles at the wrong time." {
			t.Errorf("%q: %+v", q, l)
		}
	}
	if l := look("whistles at the wrong"); len(l) != 1 || l[0].Before == "" || l[0].After != "" {
		t.Errorf("the next line comes at 90 and was given away at 25: %+v", l)
	}
	for _, q := range []string{"then it fits right in", "it fitted right", "at the wrong time then it fits"} {
		for _, l := range look(q) {
			if l.S > 25 || l.After != "" && l.S > 10 {
				t.Errorf("%q gives away %+v", q, l)
			}
		}
	}
	w.do("POST", "/api/mark", `{"id":1,"ep":"1","done":true}`)
	if l := look("it fitted right"); len(l) != 1 || l[0].S != 90 {
		t.Errorf("%+v", l)
	}
	if l := look("whistles at the wrong"); len(l) != 1 || l[0].After != "Then it fits right in." {
		t.Errorf("%+v", l)
	}
	quotes, scores := w.lines("the kettle is still broken", 5)
	if len(quotes) != 1 || len(scores) != 1 || scores[0] < .8 || scores[0] > 1 {
		t.Errorf("%v %+v", scores, quotes)
	}
}

// Whoever gets Serifu may have the catalogue, and Licences.txt says that it is here.
func TestCatalogueIsGivenOut(t *testing.T) {
	r := newWorld(t).do("GET", "/titles.txt", "")
	if r.Code != 200 || r.Header().Get("Content-Type") != "text/plain; charset=utf-8" || r.Body.Len() < 1e6 {
		t.Errorf("%d %v, %d bytes", r.Code, r.Header(), r.Body.Len())
	}
}
