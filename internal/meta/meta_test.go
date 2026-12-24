package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"serifu/internal/model"
)

func TestColor(t *testing.T) {
	for hex, want := range map[string]model.Color{"": {Hue: 75, Tint: 0.15}, "#zzz": {Hue: 75, Tint: 0.15}, "#808080": {Hue: 75, Tint: 0}, "#ff0000": {Hue: 29.2, Tint: 1}, "#0000ff": {Hue: 264.1, Tint: 1}} {
		if got := colorOf(hex); got != want {
			t.Errorf("colorOf(%q) = %+v, want %+v", hex, got, want)
		}
	}
}

func TestPlainText(t *testing.T) {
	in := "A boat.<br><br>\n<i>It &amp; the sea</i> are\nold.\r\n<br>(Source: Somewhere)\n<br>__Note:__ ~!hidden!~"
	if got := plainText(in); got != "A boat.\n\nIt & the sea are old.\n\nNote:" {
		t.Errorf("%q", got)
	}
	if got := plainText("It floats. ~!It\n<br>sinks.!~ They row.<br><br>~!Never closed"); got != "It floats. They row." {
		t.Errorf("a spoiler got through: %q", got)
	}
}

func TestCacheServesStaleThenRefreshes(t *testing.T) {
	c := NewCache(t.TempDir())
	fresh := make(chan string, 1)
	c.Fresh = func(k string) { fresh <- k }
	var n atomic.Int32
	load := func(context.Context) (int, error) { return int(n.Add(1)), nil }
	for _, ttl := range []time.Duration{time.Hour, time.Hour} {
		if v, _ := Get(t.Context(), c, "a/b", ttl, load); v != 1 {
			t.Errorf("got %d", v)
		}
	}
	if v, _ := Get(t.Context(), c, "a/b", 0, load); v != 1 {
		t.Errorf("stale value should come at once, got %d", v)
	}
	select {
	case k := <-fresh:
		if k != "a/b" {
			t.Error(k)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it was never refreshed")
	}
	if now := time.Now(); !old(now.Add(-time.Hour), time.Hour) || old(now.Add(-time.Hour), 2*time.Hour) || !old(now.Add(time.Hour), 2*time.Hour) {
		t.Error("what is as old as it may be is old, and so is what comes from the future")
	}
	if v, _, ok := Peek[int](NewCache(c.dir), "a/b"); !ok || v != 2 {
		t.Errorf("on disk: %d %v", v, ok)
	}
	bad := errors.New("down")
	if _, err := Get(t.Context(), c, "x", time.Hour, func(context.Context) (int, error) { return 0, bad }); err != bad {
		t.Error(err)
	}
	if v, err := Get(t.Context(), c, "x", time.Hour, load); err != nil || v != 3 {
		t.Error("an error must not be remembered")
	}
	if a, b := c.path("search/q=A"), c.path("search/q=a"); a == b {
		t.Error("two keys, one file")
	}
}

func client(t *testing.T, h http.HandlerFunc) *Client {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c := NewClient(t.TempDir(), "1")
	c.AniListURL, c.ZipURL, c.SkipURL, c.JikanURL = s.URL, s.URL, s.URL, s.URL
	return c
}

func TestRateLimitIsHonoured(t *testing.T) {
	calls := 0
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(429)
		w.Write([]byte(`{"errors":[{"message":"Too Many Requests.","status":429}]}`))
	})
	for range 3 {
		_, err := c.Search(t.Context(), SearchQuery{Q: "x"})
		if e := model.AsError(err); e.Code != "offline" {
			t.Errorf("%v", err)
		}
	}
	if calls != 1 {
		t.Errorf("asked %d times while told to wait", calls)
	}
}

func TestExtras(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "Serifu/1" {
			t.Errorf("agent %q", r.UserAgent())
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/mappings"):
			w.Write([]byte("{\"episodes\":{\"2\":{\"title\":{\"en\":\"The Boat`s Return\"},\"airDateUtc\":\"2023-09-29T14:00:00Z\",\"runtime\":24,\"image\":\"https://i.example/2.jpg\"},\"1\":{\"title\":{\"x-jat\":\"Fune\"},\"image\":\"javascript:1\"},\"S1\":{\"title\":{\"en\":\"Extra\"}}}}"))
		case strings.HasPrefix(r.URL.Path, "/v2/skip-times/7/3"):
			w.Write([]byte(`{"results":[{"interval":{"startTime":1300,"endTime":1390},"skipType":"mixed-ed"},{"interval":{"startTime":10,"endTime":100},"skipType":"op"},{"interval":{"startTime":11,"endTime":100},"skipType":"mixed-op"},{"interval":{"startTime":5,"endTime":5},"skipType":"recap"}]}`))
		default:
			w.WriteHeader(404)
		}
	})
	eps, err := c.Episodes(t.Context(), 1, time.Hour)
	if err != nil || len(eps) != 2 || eps[0].Title != "Fune" || eps[0].Still != "" || eps[1].Title != "The Boat's Return" || eps[1].AiredAt != 1695996000 {
		t.Errorf("%+v %v", eps, err)
	}
	k, err := c.Skips(t.Context(), 7, "3", 1400)
	if err != nil || len(k) != 2 || k[0] != (model.Skip{Kind: "op", S: 10, E: 100}) || k[1].Kind != "ed" {
		t.Errorf("%+v %v", k, err)
	}
	if k, err := c.Skips(t.Context(), 8, "1", 1400); err != nil || k == nil || len(k) != 0 {
		t.Errorf("unknown should be empty, not an error: %+v %v", k, err)
	}
}

func TestChainWalksTheFamily(t *testing.T) {
	node := func(id, year int, rel ...string) string {
		var edges []string
		for i := 0; i < len(rel); i += 2 {
			edges = append(edges, `{"relationType":"`+rel[i]+`","node":{"id":`+rel[i+1]+`,"type":"ANIME"}}`)
		}
		b, _ := json.Marshal(map[string]any{"id": id, "format": "TV", "title": map[string]string{"romaji": "T"}, "startDate": map[string]int{"year": year}})
		return strings.TrimSuffix(string(b), "}") + `,"relations":{"edges":[` + strings.Join(edges, ",") + `]}}`
	}
	all := map[int]string{1: node(1, 2010, "SEQUEL", "2", "SUMMARY", "4", "CHARACTER", "9"), 2: node(2, 2012, "PREQUEL", "1", "SIDE_STORY", "3"), 3: node(3, 2011, "PARENT", "2"), 4: node(4, 2013, "ALTERNATIVE", "8")}
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Variables struct{ Ids []int } }
		json.NewDecoder(r.Body).Decode(&q)
		var out []string
		for _, id := range q.Variables.Ids {
			out = append(out, all[id])
		}
		w.Write([]byte(`{"data":{"Page":{"media":[` + strings.Join(out, ",") + `]}}}`))
	})
	links, err := c.Chain(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, l := range links {
		got += string(rune('0'+l.Show.ID)) + l.Kind + " "
	}
	if got != "1main 3side 2main 4summary " {
		t.Errorf("%s", got)
	}
}

// A computer whose clock was once ahead leaves files dated in the future. They are old, not fresh.
func TestAnswersFromTheFutureAreRefreshed(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(dir)
	if err := os.WriteFile(c.path("x"), fmt.Appendf(nil, `{"at":%d,"v":1}`, time.Now().AddDate(3, 0, 0).Unix()), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := make(chan string, 1)
	c.Fresh = func(k string) { fresh <- k }
	Get(t.Context(), c, "x", time.Hour, func(context.Context) (int, error) { return 2, nil })
	select {
	case <-fresh:
	case <-time.After(time.Second):
		t.Error("it will not be asked for again until that day comes")
	}
}
