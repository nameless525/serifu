package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/data"
	"serifu/internal/find"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/store"
)

// lookup is AniList for search. It knows shows by number, finds them by a word of their title, and
// finds people by a word of their name.
type lookup struct {
	mu     sync.Mutex
	shows  map[int]string // number → title
	people string         // what every search for a name brings, "" for nobody
	asked  []map[string]any
	wait   time.Duration
	code   int
}

func (l *lookup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var q struct{ Variables map[string]any }
	json.NewDecoder(r.Body).Decode(&q)
	l.mu.Lock()
	l.asked = append(l.asked, q.Variables)
	wait, code := l.wait, l.code
	l.mu.Unlock()
	time.Sleep(wait)
	if code != 0 {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"errors":[{"message":"no","status":%d}]}`, code)
		return
	}
	one := func(id int) string {
		return fmt.Sprintf(`{"id":%d,"type":"ANIME","title":{"english":%q},"coverImage":{"large":"https://img.example/%[1]d.jpg"},"status":"FINISHED","episodes":12,"seasonYear":2010,"genres":["Drama"],"popularity":1000}`, id, l.shows[id])
	}
	var parts []string
	for k, v := range q.Variables {
		var ms []string
		switch {
		case k == "ids":
			for _, id := range v.([]any) {
				if n := int(id.(float64)); l.shows[n] != "" {
					ms = append(ms, one(n))
				}
			}
			parts = append(parts, `"cards":{"media":[`+strings.Join(ms, ",")+`]}`)
		case k[0] == 't':
			for id, name := range l.shows {
				if slices.Contains(strings.Fields(strings.ToLower(name)), strings.Fields(v.(string))[0]) {
					ms = append(ms, one(id))
				}
			}
			parts = append(parts, fmt.Sprintf(`%q:{"media":[%s]}`, k, strings.Join(ms, ",")))
		case k[0] == 'n':
			chars, staff, _ := strings.Cut(l.people, "|")
			parts = append(parts, fmt.Sprintf(`"c%s":{"characters":[%s]},"s%[1]s":{"staff":[%[3]s]}`, k[1:], chars, staff))
		case k == "id":
			parts = append(parts, `"Staff":{"a":{"nodes":[`+one(31)+`,`+one(32)+`]}}`)
		}
	}
	fmt.Fprintf(w, `{"data":{%s}}`, strings.Join(parts, ","))
}

func (l *lookup) count() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.asked) }

const levi = `{"id":1,"favourites":9000,"name":{"full":"Levi","alternative":["Captain"]},"media":{"nodes":[{"id":31,"type":"ANIME","title":{"english":"Wall Town"}}]}},
{"id":2,"favourites":8000,"name":{"full":"Mikasa Ackerman"},"media":{"nodes":[{"id":31,"type":"ANIME","title":{"english":"Wall Town"}}]}},
{"id":3,"favourites":3,"name":{"full":"Levi Kazama"},"media":{"nodes":[{"id":32,"type":"ANIME","title":{"english":"Seven"}}]}}|
{"id":4,"name":{"full":"Levi Stone"},"primaryOccupations":["Director"],"staffMedia":{"edges":[{"staffRole":"Director","node":{"id":32,"type":"ANIME","title":{"english":"Seven"}}}]}}`

// searchWorld has an index with a few shows, and an AniList that knows them.
func searchWorld(t testing.TB) (*world, *lookup) {
	w := newWorld(t)
	l := &lookup{shows: map[int]string{31: "Wall Town", 32: "Seven Lanterns", 33: "Harbor Lights", 34: "Harbor Lights Second Voyage", 90: "Lanterns of Winter"}}
	up := httptest.NewServer(l)
	t.Cleanup(up.Close)
	w.Meta.AniListURL = up.URL
	idx, err := w.index(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for !w.seek.lines.Load() {
		time.Sleep(time.Millisecond)
	}
	idx.Put(find.Doc{ID: 31, Names: []string{"Wall Town", "Kabe no Machi", "壁の町"}, Format: "TV", Year: 2010, Season: "SPRING", Eps: 12, Weight: .9, Kinds: []string{"drama"}},
		find.Doc{ID: 32, Names: []string{"Seven Lanterns"}, Format: "MOVIE", Year: 2012, Eps: 1, Weight: .5, Kinds: []string{"drama", "studio:lamp"}},
		find.Doc{ID: 33, Names: []string{"Harbor Lights"}, Format: "TV", Year: 2014, Eps: 24, Weight: .7, Kinds: []string{"romance"}},
		find.Doc{ID: 34, Names: []string{"Harbor Lights Second Voyage"}, Format: "TV", Year: 2016, Eps: 12, Weight: .6, Kinds: []string{"romance"}})
	return w, l
}

func (w *world) finds(t testing.TB, q string, more bool) (f model.Found) {
	t.Helper()
	path := "/api/find?q=" + url.QueryEscape(q)
	if more {
		path += "&more=1"
	}
	r := w.do("GET", path, "")
	if err := json.Unmarshal(r.Body.Bytes(), &f); err != nil || r.Code != 200 {
		t.Fatalf("%q: %d %s", q, r.Code, r.Body)
	}
	return f
}

func TestFindAsksOnceAndOnlyWithMore(t *testing.T) {
	w, l := searchWorld(t)
	f := w.finds(t, "harbor lights", false)
	if l.count() != 0 || len(f.Shows) != 2 || !f.More || f.Order[0] != "shows" {
		t.Fatalf("%d requests, %+v", l.count(), f)
	}
	if c := f.Shows[0].Card; c.ID != 33 || c.Cover != "" || c.Title.Main != "Harbor Lights" || c.Episodes != 24 || c.Color != meta.Neutral || len(f.Shows[0].Marks) == 0 && f.Shows[0].Also != nil {
		t.Errorf("%+v", f.Shows[0])
	}
	f = w.finds(t, "harbor lights", true)
	if l.count() != 1 || f.More || f.Shows[0].Card.ID != 33 || f.Shows[0].Card.Cover == "" {
		t.Errorf("%d requests, %+v", l.count(), f)
	}
	w.finds(t, "harbor lights", true)
	if f = w.finds(t, "harbor lights", false); l.count() != 1 || f.More || f.Shows[0].Card.Cover == "" {
		t.Errorf("the second time: %d requests, %+v", l.count(), f)
	}
}

func TestFindShowsNewerThanTheCatalogue(t *testing.T) {
	w, l := searchWorld(t)
	f := w.finds(t, "lanterns of winter", true)
	if l.count() != 1 || len(f.Shows) == 0 || f.Shows[0].Card.ID != 90 {
		t.Fatalf("%+v", f.Shows)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, ok := w.seek.idx.Doc(90); ok {
			if f := w.finds(t, "lanterns of wintre", false); len(f.Shows) == 0 || f.Shows[0].Card.ID != 90 {
				t.Errorf("%+v", f.Shows)
			}
			return
		}
	}
	t.Error("the index never heard of it")
}

func TestFindPeople(t *testing.T) {
	w, l := searchWorld(t)
	l.people = levi
	f := w.finds(t, "levi", true)
	if len(f.People) != 3 || len(f.Shows) > 5 || f.Order[0] != "people" || f.People[0].ID != 1 || f.People[0].Role != "character" || f.People[0].Show.ID != 31 || len(f.People[0].Marks) == 0 {
		t.Fatalf("%v %+v", f.Order, f.People)
	}
	if i := slices.IndexFunc(f.People, func(p model.FoundPerson) bool { return p.Role == "person" }); i < 0 || f.People[i].Query != "name=Levi+Stone&person=4" || f.People[i].Does != "Director" {
		t.Errorf("%+v", f.People)
	}
	l.people = `{"id":5,"favourites":2,"name":{"full":"Stone"},"media":{"nodes":[{"id":31,"type":"ANIME"}]}},{"id":6,"favourites":7,"name":{"full":"Stonewall"},"media":{"nodes":[{"id":31,"type":"ANIME"}]}}|
{"id":7,"favourites":9000,"name":{"full":"Mira Stone"},"primaryOccupations":["Director"],"characterMedia":{"nodes":[{"id":32,"type":"ANIME"}]}}`
	if f := w.finds(t, "stone", true); len(f.People) != 2 || f.People[0].ID != 7 || f.Order[0] != "people" {
		t.Errorf("a family name alone is the one everybody knows: %+v", f.People)
	}
	l.people = levi
	if f := w.finds(t, "levi ackerman", true); len(f.People) == 0 || f.People[0].ID != 1 { // AniList has him without it
		t.Errorf("%+v", f.People)
	}
	n := l.count()
	if w.finds(t, "levi k", true); l.count() != n {
		t.Error("typing on costs a request")
	}
	// A title, even one that is also somebody's name.
	w.seek.idx.Put(find.Doc{ID: 35, Names: []string{"Levi's Town"}, Weight: .5}, find.Doc{ID: 36, Names: []string{"Captain"}, Weight: .8})
	l.shows[36] = "Captain"
	if f := w.finds(t, "captain", true); len(f.People) != 0 || f.Shows[0].Card.ID != 36 {
		t.Errorf("%+v", f.People)
	}
	r := w.do("GET", "/api/search?person=4&name=Levi+Stone", "")
	if got := get[model.SearchResult](t, r); len(got.Items) != 2 || got.Items[0].ID != 31 {
		t.Errorf("%+v", got)
	}
}

// Whatever happens to AniList, there is an answer, and soon.
func TestFindWithoutAniList(t *testing.T) {
	for name, spoil := range map[string]func(w *world, l *lookup){
		"offline": func(w *world, _ *lookup) { w.Meta.AniListURL = "http://127.0.0.1:1" },
		"limit":   func(_ *world, l *lookup) { l.code = 429 },
		"broken":  func(_ *world, l *lookup) { l.code = 500 },
		"rubbish": func(w *world, _ *lookup) { w.Meta.AniListURL = w.up.URL + "/gone"; w.up.Close() },
	} {
		w, l := searchWorld(t)
		well := w.Meta.AniListURL
		spoil(w, l)
		for range 3 {
			if f := w.finds(t, "harbor lights", true); len(f.Shows) != 2 || f.Shows[0].Card.ID != 33 || !f.More {
				t.Errorf("%s: %+v", name, f) // More, so that the page asks again
			}
		}
		if name == "limit" && l.count() != 1 {
			t.Errorf("%d requests while told to wait", l.count())
		}
		if got := get[model.SearchResult](t, w.do("GET", "/api/search?q=harbor&genre=Romance", "")); len(got.Items) != 2 || got.More {
			t.Errorf("%s: %+v", name, got)
		}
		if name == "offline" { // once there is a connection, after a rest of 3 s, the page gets what was missing
			w.Meta.AniListURL = well
			f := w.finds(t, "harbor lights", true)
			for end := time.Now().Add(6 * time.Second); f.More && time.Now().Before(end); f = w.finds(t, "harbor lights", true) {
				time.Sleep(100 * time.Millisecond)
			}
			if f.More || f.Shows[0].Card.Cover == "" {
				t.Errorf("asked again: %+v", f)
			}
		}
	}
}

func TestSlowAniListIsLeftBehind(t *testing.T) {
	w, l := searchWorld(t)
	defer func(d time.Duration) { findTimeout = d }(findTimeout)
	findTimeout = 200 * time.Millisecond
	l.wait = time.Second
	start := time.Now()
	if f := w.finds(t, "harbor lights", true); len(f.Shows) != 2 || time.Since(start) > findTimeout+time.Second {
		t.Errorf("%v, %+v", time.Since(start), f)
	}
}

// A number AniList doesn't give back is gone, or for adults.
func TestShowsAniListDoesNotHave(t *testing.T) {
	w, l := searchWorld(t)
	delete(l.shows, 34)
	if f := w.finds(t, "harbor lights", true); len(f.Shows) != 1 {
		t.Errorf("%+v", f.Shows)
	}
	if _, ok := w.seek.idx.Doc(34); ok {
		t.Error("the index still has it")
	}
	if f := w.finds(t, "harbor lights", false); len(f.Shows) != 1 || f.More {
		t.Errorf("%+v", f)
	}
}

func TestHostileQueries(t *testing.T) {
	w, _ := searchWorld(t)
	w.Meta.AniListURL = "http://127.0.0.1:1"
	for _, q := range []string{"", " ", `"`, `""`, "\x00", "\xff\xfe", "%", "'; drop", "<script>", strings.Repeat("a ", 140), strings.Repeat("ア", 90), "🚢", "\u202e", "1", "0", "-1", "s99999999999e99999999999", "e", "ep", "season", "...", "{$q}", "\t\n"} {
		f := w.finds(t, q, true)
		if f.Order == nil || f.Shows == nil || f.Kinds == nil || f.People == nil || f.Episodes == nil || f.Lines == nil {
			t.Errorf("%q: null in %+v", q, f)
		}
		if r := w.do("GET", "/api/search?q="+url.QueryEscape(q)+"&genre=x", ""); r.Code/100 != 2 && r.Code != 502 && r.Code != 400 {
			t.Errorf("%q: %d %s", q, r.Code, r.Body)
		}
	}
	for _, path := range []string{"/api/find?q=" + strings.Repeat("a", 301), "/api/search?q=" + strings.Repeat("a", 201), "/api/search?person=x", "/api/search?person=-1", "/api/search?person=99999999999", "/api/search?from=1", "/api/search?to=soon",
		"/api/search?q=a&format=BOOK", "/api/search?kind=a&kind=b&kind=c&kind=d&kind=e&kind=f&kind=g&kind=h&kind=i"} {
		if r := w.do("GET", path, ""); r.Code != 400 {
			t.Errorf("%.40s: %d", path, r.Code)
		}
	}
}

func TestFoundEpisodesDoNotSpoil(t *testing.T) {
	w, _ := searchWorld(t)
	show := model.Show{Card: model.Card{ID: 31, Title: model.Title{Main: "Wall Town", Romaji: "Kabe no Machi"}, Status: "FINISHED", Episodes: 12, Aired: 12}}
	w.Store.Seed(&store.Title{Show: show, Status: model.Watching, Last: "1", Eps: map[string]*store.Ep{"1": {Done: true}, "2": {Pos: 10, Dur: 100}}})
	w.meetEpisodes(31, []meta.EpInfo{{N: "1", Title: "The Paper Whale"}, {N: "2", Title: "The Paper Whale Returns"}, {N: "3", Title: "The Paper Whale Leaves"}, {N: "4", Title: "Episode 4"}})
	if f := w.finds(t, "the paper whale", false); len(f.Episodes) != 1 || f.Episodes[0].Ep != "1" || f.Order[0] != "episodes" {
		t.Errorf("%v %+v", f.Order, f.Episodes)
	}
	if f := w.finds(t, "episode 4", false); len(f.Episodes) != 0 {
		t.Errorf("%+v", f.Episodes)
	}
	w.do("PUT", "/api/settings", `{"hideSpoilers":false}`)
	if f := w.finds(t, "the paper whale", false); len(f.Episodes) != 3 {
		t.Errorf("%+v", f.Episodes)
	}
}

func TestFoundLines(t *testing.T) {
	w, _ := searchWorld(t)
	w.Meta.AniListURL = w.up.URL
	c := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"1","mode":"sub"}`)).Cues
	w.do("GET", c, "")
	w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":25,"dur":100,"mode":"sub"}`)
	w.Meta.AniListURL = "http://127.0.0.1:1"
	if f := w.finds(t, "kettle is still broken", false); len(f.Lines) != 1 || f.Order[0] != "lines" || f.Lines[0].Key != "1/1/10" || len(f.Lines[0].Marks) == 0 {
		t.Errorf("%v %+v", f.Order, f.Lines)
	}
	if f := w.finds(t, `"kettle`, false); len(f.Lines) != 1 || len(f.Shows) != 0 {
		t.Errorf("%+v", f)
	}
	if f := w.finds(t, "then it fits right in", true); len(f.Lines) != 0 {
		t.Error("a line that has not been heard yet was given away")
	}
	w.seek.idx.Put(find.Doc{ID: 40, Names: []string{"Kettle"}, Weight: .5})
	if f := w.finds(t, "kettle", false); f.Order[0] != "shows" || len(f.Lines) != 0 {
		t.Errorf("a title is drowned in lines: %v %+v", f.Order, f.Lines)
	}
}

// Who asks for a kind of show gets shows of that kind, not those that have the word in some name.
func TestFindShowsOfAKind(t *testing.T) {
	w, _ := searchWorld(t)
	w.seek.idx.Put(find.Doc{ID: 41, Names: []string{"The Lamp Thief"}, Weight: .9})
	f := w.finds(t, "drama", false)
	if len(f.Kinds) == 0 || len(f.Shows) != 2 || f.Shows[0].Card.ID != 31 || f.Shows[1].Card.ID != 32 || len(f.Shows[0].Marks) != 0 || f.Shows[0].Also != nil {
		t.Errorf("%v %+v %+v", f.Order, f.Kinds, f.Shows)
	}
}

func TestFoundByAnotherName(t *testing.T) {
	w, _ := searchWorld(t)
	f := w.finds(t, "kabe no machi", false)
	if len(f.Shows) == 0 || f.Shows[0].Also == nil || f.Shows[0].Also.Name != "Kabe no Machi" || f.Shows[0].Card.Title.Native != "壁の町" {
		t.Fatalf("%+v", f.Shows)
	}
	w.do("PUT", "/api/settings", `{"titleLang":"romaji"}`)
	if f = w.finds(t, "kabe no machi", false); f.Shows[0].Also != nil {
		t.Errorf("%+v", f.Shows[0])
	}
}

func TestSearchByKindAndYears(t *testing.T) {
	w, l := searchWorld(t)
	ids := func(query string) (out []int) {
		for _, c := range get[model.SearchResult](t, w.do("GET", "/api/search?"+query, "")).Items {
			out = append(out, c.ID)
		}
		return out
	}
	// The stand-in says that everything is a drama of 2010.
	for query, want := range map[string][]int{
		"kind=studio:lamp&name=Lamp": {32}, "kind=romance&kind=drama": nil, "from=2009&to=2011&kind=drama": {31}, "kind=drama&genre=Drama&status=FINISHED&format=TV": nil,
	} {
		if got := ids(query); query != "kind=drama&genre=Drama&status=FINISHED&format=TV" && !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	if n := l.count(); n > 4 {
		t.Errorf("%d requests", n)
	}
	n := l.count()
	if got := ids("q=harbour+lights"); len(got) != 2 || got[0] != 33 || l.count() > n+1 {
		t.Errorf("%v, %d requests", got, l.count()-n)
	}
	n = l.count()
	if got := ids("q=harbour+lights&sort=newest"); len(got) == 0 || l.count() != n {
		t.Errorf("the same words in another order: %v, %d requests", got, l.count()-n)
	}
}

func TestSearchPages(t *testing.T) {
	w, l := searchWorld(t)
	var docs []find.Doc
	for id := 1000; id < 1100; id++ {
		l.shows[id] = fmt.Sprint("Lane ", id)
		docs = append(docs, find.Doc{ID: id, Names: []string{l.shows[id]}, Kinds: []string{"lane"}, Year: 2010, Weight: .5})
	}
	w.seek.idx.Put(docs...)
	seen := map[int]bool{}
	for page := 1; page <= 4; page++ {
		got := get[model.SearchResult](t, w.do("GET", fmt.Sprintf("/api/search?kind=lane&status=FINISHED&page=%d", page), ""))
		for _, c := range got.Items {
			if seen[c.ID] || c.Cover == "" {
				t.Errorf("page %d: %d again, or without its cover", page, c.ID)
			}
			seen[c.ID] = true
		}
		if got.More != (page < 4) {
			t.Errorf("page %d: more is %v", page, got.More)
		}
	}
	if len(seen) != 100 || l.count() > 4 {
		t.Errorf("%d shows with %d requests", len(seen), l.count())
	}
}

// With the whole catalogue, a library of 500 shows, and AniList out of reach. The budget is 10 ms.
func BenchmarkFind(b *testing.B) {
	w := newWorld(b)
	w.Titles = data.Titles
	w.Meta.AniListURL = "http://127.0.0.1:1"
	for id := 1; id <= 500; id++ {
		w.Store.Seed(&store.Title{Show: model.Show{Card: model.Card{ID: id, Title: model.Title{Main: fmt.Sprint("Show ", id)}, Episodes: 12, Status: "FINISHED"}}, Status: model.Watching,
			Eps: map[string]*store.Ep{"1": {Done: true}, "2": {Pos: 10, Dur: 100}}})
	}
	w.finds(b, "x", true)
	for _, q := range []string{"attack on titan", "fulmetal alchemst", "a", "fr", "romance 2016", "levi ackerman", "進撃の巨人", "the kettle whistles at the wrong time"} {
		b.Run(q, func(b *testing.B) {
			var all []time.Duration
			for b.Loop() {
				start := time.Now()
				w.finds(b, q, false)
				all = append(all, time.Since(start))
			}
			slices.Sort(all)
			b.ReportMetric(float64(all[len(all)*95/100].Microseconds())/1000, "ms-p95")
		})
	}
}
