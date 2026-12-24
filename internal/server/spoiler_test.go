package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"serifu/internal/model"
)

// Until an episode is finished its still can show any moment of it, so it stays off the page.
func TestStillsOfUnfinishedEpisodesAreKeptBack(t *testing.T) {
	zip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"episodes":{"1":{"episode":"1","title":{"en":"One"},"image":"https://img.example/1.jpg"},"2":{"episode":"2","title":{"en":"Two"},"image":"https://img.example/2.jpg"}}}`)
	}))
	defer zip.Close()
	w := newWorld(t)
	w.Meta.ZipURL = zip.URL
	play := func(ep string) model.Session {
		return get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"`+ep+`","mode":"sub"}`))
	}
	home := func() model.Resume { return get[model.Home](t, w.do("GET", "/api/home", "")).Resume[0] }

	play("1")
	for end := time.Now().Add(5 * time.Second); info(w.Meta.PeekEpisodes(1), "1").Still == "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":25,"dur":100,"mode":"sub"}`)
	if s, r := play("1"), home(); s.Still == "https://img.example/1.jpg" || r.StillKind == "episode" {
		t.Errorf("given away: %q, %q", s.Still, r.Still)
	}
	w.do("PUT", "/api/settings", `{"hideSpoilers":false}`)
	if s, r := play("1"), home(); s.Still != "https://img.example/1.jpg" || r.StillKind != "episode" {
		t.Errorf("asked for, not shown: %q, %q", s.Still, r.Still)
	}
	w.do("PUT", "/api/settings", `{"hideSpoilers":true}`)
	w.do("POST", "/api/mark", `{"id":1,"ep":"1","done":true}`)
	if s, r := play("1"), home(); s.Still != "https://img.example/1.jpg" || r.Ep != "2" || r.StillKind == "episode" {
		t.Errorf("finished 1, next 2: %q, %+v", s.Still, r)
	}
	if d := get[model.Settings](t, newWorld(t).do("GET", "/api/settings", "")); !d.HideSpoilers || d.EpisodeLabels {
		t.Errorf("a new library gives things away: %+v", d)
	}
}
