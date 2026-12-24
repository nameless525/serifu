package meta

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/model"
)

const (
	anilistURL = "https://graphql.anilist.co"
	apiTimeout = 4 * time.Second
	maxBody    = 8 << 20
)

// Client talks to the public metadata services. Base URLs are fields so tests can stand in.
type Client struct {
	*Cache
	http  *http.Client
	agent string

	AniListURL, ZipURL, SkipURL, JikanURL string

	// Met is called with shows as they come in. It must not take long.
	Met func([]model.Show)
	// Lost is called with shows that AniList does not have, or only for adults.
	Lost func(ids []int)
	// MetEpisodes is called with the episodes of a show as they come in.
	MetEpisodes func(id int, eps []EpInfo)

	mu    sync.Mutex
	until time.Time   // AniList asked us to wait
	looks []time.Time // when the last Looks were sent
	dead  time.Time   // when AniList last couldn't be reached

	cards cards
	turn  chan struct{} // one Look at a time, so that the next can use what the one before it brought
}

func NewClient(dir, version string) *Client {
	return &Client{
		Cache:      NewCache(dir),
		cards:      cards{path: filepath.Join(dir, cardsFile)},
		turn:       make(chan struct{}, 1),
		http:       &http.Client{Timeout: apiTimeout},
		agent:      "Serifu/" + version,
		AniListURL: anilistURL,
		ZipURL:     "https://api.ani.zip",
		SkipURL:    "https://api.aniskip.com",
		JikanURL:   "https://api.jikan.moe",
	}
}

// ErrOffline is what everybody gets who needs AniList and can't have it.
var ErrOffline = model.Err("offline", "The show catalogue can't be reached.", "Check your connection and try again.")

const cardFields = `id idMal title{english romaji native} coverImage{extraLarge large color} bannerImage format status episodes season seasonYear averageScore duration genres synonyms popularity isAdult startDate{year month day} nextAiringEpisode{episode airingAt}`

type alMedia struct {
	ID    int `json:"id"`
	IDMal int `json:"idMal"`
	Title struct {
		English, Romaji, Native string
	} `json:"title"`
	CoverImage struct {
		ExtraLarge, Large, Color string
	} `json:"coverImage"`
	BannerImage       string   `json:"bannerImage"`
	Format            string   `json:"format"`
	Status            string   `json:"status"`
	Episodes          int      `json:"episodes"`
	Season            string   `json:"season"`
	SeasonYear        int      `json:"seasonYear"`
	AverageScore      int      `json:"averageScore"`
	Duration          int      `json:"duration"`
	Genres            []string `json:"genres"`
	Synonyms          []string `json:"synonyms"`
	Popularity        int      `json:"popularity"`
	IsAdult           bool     `json:"isAdult"`
	StartDate         alDate   `json:"startDate"`
	NextAiringEpisode *struct {
		Episode  int   `json:"episode"`
		AiringAt int64 `json:"airingAt"`
	} `json:"nextAiringEpisode"`

	Description string `json:"description"`
	Source      string `json:"source"`
	SiteURL     string `json:"siteUrl"`
	Type        string `json:"type"`
	Trailer     *struct {
		ID, Site string
	} `json:"trailer"`
	Studios struct {
		Nodes []struct{ Name string } `json:"nodes"`
	} `json:"studios"`
	Recommendations struct {
		Nodes []struct {
			MediaRecommendation *alMedia `json:"mediaRecommendation"`
		} `json:"nodes"`
	} `json:"recommendations"`
	Relations struct {
		Edges []struct {
			RelationType string  `json:"relationType"`
			Node         alMedia `json:"node"`
		} `json:"edges"`
	} `json:"relations"`
}

type alDate struct{ Year, Month, Day int }

func (d alDate) key() int {
	if d.Year == 0 {
		return 99999999
	}
	return d.Year*10000 + max(d.Month, 1)*100 + max(d.Day, 1)
}

func (m *alMedia) show() model.Show {
	c := model.Card{
		ID: m.ID, MalID: m.IDMal,
		Title:      model.Title{Main: cmp.Or(m.Title.English, m.Title.Romaji, m.Title.Native), Romaji: cmp.Or(m.Title.Romaji, m.Title.English, m.Title.Native), Native: m.Title.Native},
		Cover:      cmp.Or(m.CoverImage.ExtraLarge, m.CoverImage.Large),
		CoverSmall: cmp.Or(m.CoverImage.Large, m.CoverImage.ExtraLarge),
		Color:      colorOf(m.CoverImage.Color),
		Format:     m.Format, Status: m.Status, Episodes: m.Episodes, Season: m.Season,
		Year: cmp.Or(m.SeasonYear, m.StartDate.Year), Score: m.AverageScore, Minutes: m.Duration,
		Genres: append([]string{}, m.Genres...),
	}
	switch n := m.NextAiringEpisode; {
	case n != nil:
		c.Next = &model.NextAiring{Ep: n.Episode, At: n.AiringAt}
		c.Aired = max(n.Episode-1, 0)
	case m.Status == "FINISHED" || m.Status == "CANCELLED":
		c.Aired = m.Episodes
	}
	return model.Show{Card: c, Banner: m.BannerImage, Names: m.Synonyms, Popularity: m.Popularity}
}

// Busy says that AniList asked for a break.
func (c *Client) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.until)
}

// query runs one GraphQL request, honouring AniList's rate limit for everyone.
func (c *Client) query(ctx context.Context, q string, vars map[string]any, out any) error {
	if c.Busy() {
		return model.Err("offline", "The show catalogue needs a short break.", "It allows a limited number of requests a minute. Try again in a moment.")
	}
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.AniListURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.agent)
	resp, err := c.http.Do(req)
	c.mu.Lock()
	if c.dead = (time.Time{}); err != nil {
		c.dead = time.Now()
	}
	c.mu.Unlock()
	if err != nil {
		return ErrOffline
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return ErrOffline
	}
	if wait, _ := strconv.Atoi(resp.Header.Get("Retry-After")); wait > 0 || resp.StatusCode == http.StatusTooManyRequests {
		c.mu.Lock()
		c.until = time.Now().Add(time.Duration(min(max(wait, 5), 120)) * time.Second)
		c.mu.Unlock()
	}
	var env struct {
		Data   json.RawMessage
		Errors []struct {
			Message string
			Status  int
		}
	}
	if json.Unmarshal(data, &env) != nil {
		return ErrOffline
	}
	if len(env.Errors) > 0 {
		_ = json.Unmarshal(env.Data, out) // one part may fail and the others be there
		if env.Errors[0].Status == 404 || resp.StatusCode == 404 {
			return model.Err("not_found", "That isn't on AniList.", "")
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return model.Err("offline", "The show catalogue needs a short break.", "It allows a limited number of requests a minute. Try again in a moment.")
		}
		return model.Err("offline", "The show catalogue gave an error.", env.Errors[0].Message)
	}
	if resp.StatusCode != http.StatusOK {
		return ErrOffline
	}
	return json.Unmarshal(env.Data, out)
}

type page struct {
	PageInfo struct{ HasNextPage bool } `json:"pageInfo"`
	Media    []alMedia                  `json:"media"`
}

func shows(ms []alMedia) []model.Show {
	out := make([]model.Show, 0, len(ms))
	seen := map[int]bool{}
	for i := range ms {
		if !ms[i].IsAdult && ms[i].ID != 0 && !seen[ms[i].ID] {
			seen[ms[i].ID] = true
			out = append(out, ms[i].show())
		}
	}
	return out
}

// Shelves is the browsing half of the home page.
type Shelves struct {
	Season, Trending, Top, Upcoming []model.Show
}

// DecodeShows reads a list of AniList media objects.
func DecodeShows(data []byte) ([]model.Show, error) {
	var ms []alMedia
	if err := json.Unmarshal(data, &ms); err != nil {
		return nil, err
	}
	return shows(ms), nil
}

const shelfSize = 24

// SeasonOf names the broadcast season a date falls in.
func SeasonOf(t time.Time) (string, int) {
	return []string{"WINTER", "SPRING", "SUMMER", "FALL"}[(int(t.Month())-1)/3], t.Year()
}

func (c *Client) Shelves(ctx context.Context) (Shelves, error) {
	return Get(ctx, c.Cache, "home", 10*time.Minute, c.loadShelves)
}

func (c *Client) PeekShelves() (Shelves, time.Time, bool) { return Peek[Shelves](c.Cache, "home") }

func (c *Client) loadShelves(ctx context.Context) (Shelves, error) {
	now := time.Now()
	s, y := SeasonOf(now)
	ns, ny := SeasonOf(now.AddDate(0, 3, 1-now.Day())) // the 1st, so that adding months never overflows
	var d struct{ Season, Trending, Top, Upcoming page }
	q := fmt.Sprintf(`query($s:MediaSeason,$y:Int,$ns:MediaSeason,$ny:Int){
 season:Page(perPage:%d){media(type:ANIME,isAdult:false,season:$s,seasonYear:$y,sort:POPULARITY_DESC){...c}}
 trending:Page(perPage:%[1]d){media(type:ANIME,isAdult:false,sort:TRENDING_DESC){...c}}
 top:Page(perPage:%[1]d){media(type:ANIME,isAdult:false,sort:SCORE_DESC){...c}}
 upcoming:Page(perPage:%[1]d){media(type:ANIME,isAdult:false,season:$ns,seasonYear:$ny,sort:POPULARITY_DESC){...c}}
} fragment c on Media{%s}`, shelfSize, cardFields)
	if err := c.query(ctx, q, map[string]any{"s": s, "y": y, "ns": ns, "ny": ny}, &d); err != nil {
		return Shelves{}, err
	}
	out := Shelves{shows(d.Season.Media), shows(d.Trending.Media), shows(d.Top.Media), shows(d.Upcoming.Media)}
	c.meet(slices.Concat(out.Season, out.Trending, out.Top, out.Upcoming))
	return out, nil
}

// Airing is one broadcast.
type Airing struct {
	Show model.Show `json:"show"`
	Ep   int        `json:"ep"`
	At   int64      `json:"at"`
}

// WeekKey is the cache key for the seven days from an instant.
func WeekKey(from int64) string { return "week/" + strconv.FormatInt(from, 10) }

func (c *Client) PeekWeek(from int64) ([]Airing, time.Time, bool) {
	return Peek[[]Airing](c.Cache, WeekKey(from))
}

// Week lists seven days of broadcasts from the given instant.
func (c *Client) Week(ctx context.Context, from int64) ([]Airing, error) {
	return Get(ctx, c.Cache, WeekKey(from), 30*time.Minute, func(ctx context.Context) ([]Airing, error) {
		type sched struct {
			PageInfo        struct{ HasNextPage bool }
			AiringSchedules []struct {
				Episode  int
				AiringAt int64
				Media    alMedia
			}
		}
		q := `query($a:Int,$b:Int,$p:Int,$q:Int){a:Page(page:$p,perPage:50){...s} b:Page(page:$q,perPage:50){...s}}
fragment s on Page{pageInfo{hasNextPage} airingSchedules(airingAt_greater:$a,airingAt_lesser:$b,sort:TIME){episode airingAt media{` + cardFields + `}}}`
		var out []Airing
		seen := map[[2]int]bool{}
		for p := 1; p <= 7; p += 2 {
			var d struct{ A, B sched }
			err := c.query(ctx, q, map[string]any{"a": from - 1, "b": from + 7*86400, "p": p, "q": p + 1}, &d)
			if err != nil {
				return nil, err
			}
			for _, x := range append(d.A.AiringSchedules, d.B.AiringSchedules...) {
				k := [2]int{x.Media.ID, x.Episode}
				if x.Media.IsAdult || x.Media.ID == 0 || seen[k] {
					continue
				}
				seen[k] = true
				out = append(out, Airing{x.Media.show(), x.Episode, x.AiringAt})
			}
			if !d.B.PageInfo.HasNextPage {
				break
			}
		}
		slices.SortStableFunc(out, func(a, b Airing) int { return cmp.Compare(a.At, b.At) })
		met := make([]model.Show, len(out))
		for i, a := range out {
			met[i] = a.Show
		}
		c.meet(met)
		return out, nil
	})
}

// SearchQuery mirrors GET /api/search.
type SearchQuery struct {
	Q, Season, Format, Status, Sort string
	Genres                          []string
	Year, Page                      int
}

type Found struct {
	Items []model.Show
	More  bool
}

var sorts = map[string]string{"match": "SEARCH_MATCH", "trending": "TRENDING_DESC", "popular": "POPULARITY_DESC", "score": "SCORE_DESC", "newest": "START_DATE_DESC"}

func (c *Client) Search(ctx context.Context, s SearchQuery) (Found, error) {
	s.Page = min(max(s.Page, 1), 100)
	s.Q = strings.TrimSpace(s.Q)
	key := "search/" + url.Values{"q": {strings.ToLower(s.Q)}, "s": {s.Season}, "f": {s.Format}, "t": {s.Status}, "o": {s.Sort}, "g": s.Genres,
		"y": {strconv.Itoa(s.Year)}, "p": {strconv.Itoa(s.Page)}}.Encode()
	return Get(ctx, c.Cache, key, time.Hour, func(ctx context.Context) (Found, error) {
		decl, args := []string{"$p:Int"}, []string{"type:ANIME", "isAdult:false"}
		vars := map[string]any{"p": s.Page}
		add := func(name, typ, arg string, v any) {
			decl = append(decl, "$"+name+":"+typ)
			args = append(args, arg+":$"+name)
			vars[name] = v
		}
		if s.Q != "" {
			add("q", "String", "search", s.Q)
		}
		if len(s.Genres) > 0 {
			add("g", "[String]", "genre_in", s.Genres)
		}
		if s.Season != "" {
			add("s", "MediaSeason", "season", s.Season)
		}
		if s.Year > 0 {
			add("y", "Int", "seasonYear", s.Year)
		}
		if s.Format != "" {
			add("f", "MediaFormat", "format", s.Format)
		}
		if s.Status != "" {
			add("t", "MediaStatus", "status", s.Status)
		}
		sort := sorts[s.Sort]
		if sort == "" || sort == "SEARCH_MATCH" && s.Q == "" {
			sort = "POPULARITY_DESC"
			if s.Q != "" {
				sort = "SEARCH_MATCH"
			}
		}
		if sort == "START_DATE_DESC" && s.Status == "" {
			args = append(args, "status_not:NOT_YET_RELEASED")
		}
		args = append(args, "sort:["+sort+",ID]")
		var d struct{ Page page }
		q := `query(` + strings.Join(decl, ",") + `){Page(page:$p,perPage:30){pageInfo{hasNextPage} media(` + strings.Join(args, ",") + `){` + cardFields + `}}}`
		if err := c.query(ctx, q, vars, &d); err != nil {
			return Found{}, err
		}
		out := Found{shows(d.Page.Media), d.Page.PageInfo.HasNextPage}
		c.meet(out.Items)
		return out, nil
	})
}

// Detail is everything AniList says about one title.
type Detail struct {
	Show     model.Show
	Synopsis string
	Studios  []string
	Source   string
	URL      string
	Trailer  string
	Similar  []model.Show
}

func mediaKey(id int) string { return "media/" + strconv.Itoa(id) }

func (c *Client) PeekDetail(id int) (Detail, bool) {
	d, _, ok := Peek[Detail](c.Cache, mediaKey(id))
	return d, ok
}

func (c *Client) Detail(ctx context.Context, id int) (Detail, error) {
	ttl := 6 * time.Hour
	if d, ok := c.PeekDetail(id); ok && d.Show.Status == "RELEASING" {
		ttl = time.Hour
	}
	return Get(ctx, c.Cache, mediaKey(id), ttl, func(ctx context.Context) (Detail, error) {
		var d struct{ Media alMedia }
		q := `query($id:Int){Media(id:$id,type:ANIME){` + cardFields + ` description(asHtml:false) source siteUrl trailer{id site} studios(isMain:true){nodes{name}}
recommendations(sort:RATING_DESC,perPage:14){nodes{mediaRecommendation{type ` + cardFields + `}}}}}`
		if err := c.query(ctx, q, map[string]any{"id": id}, &d); err != nil {
			return Detail{}, err
		}
		m := &d.Media
		if m.ID == 0 {
			return Detail{}, model.Err("not_found", "That isn't on AniList.", "")
		}
		out := Detail{Show: m.show(), Synopsis: plainText(m.Description), Studios: []string{}, Source: m.Source, URL: m.SiteURL}
		if m.Trailer != nil && m.Trailer.Site == "youtube" {
			out.Trailer = m.Trailer.ID
		}
		for _, s := range m.Studios.Nodes {
			out.Studios = append(out.Studios, s.Name)
		}
		var rec []alMedia
		for _, n := range m.Recommendations.Nodes {
			if n.MediaRecommendation != nil && n.MediaRecommendation.Type == "ANIME" {
				rec = append(rec, *n.MediaRecommendation)
			}
		}
		out.Similar = shows(rec)
		c.meet(append(shows([]alMedia{*m}), out.Similar...))
		return out, nil
	})
}

var (
	breakRe  = regexp.MustCompile(`(?i)\s*<br\s*/?>\s*`)
	secretRe = regexp.MustCompile(`(?s)~!.*?(?:!~|$)`) // AniList's spoiler marks, with what is inside
	markRe   = regexp.MustCompile(`<[^>]*>|!~|__`)
	parasRe  = regexp.MustCompile(`\n{2,}`)
	sourceRe = regexp.MustCompile(`(?im)^\s*[(\[]?source:[^\n]*$`)
)

func plainText(s string) string {
	s = secretRe.ReplaceAllString(s, "")
	s = breakRe.ReplaceAllString(strings.ReplaceAll(s, "\r", ""), "\n")
	s = html.UnescapeString(markRe.ReplaceAllString(s, ""))
	s = sourceRe.ReplaceAllString(s, "")
	var out []string
	for _, p := range parasRe.Split(s, -1) {
		if p = strings.Join(strings.Fields(p), " "); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

// ByID fetches cards in one request. It is not cached: callers store what they need.
func (c *Client) ByID(ctx context.Context, ids []int) ([]model.Show, error) {
	var out []model.Show
	for chunk := range slices.Chunk(ids, 50) {
		var d struct{ Page page }
		q := `query($ids:[Int]){Page(perPage:50){media(id_in:$ids,type:ANIME){` + cardFields + `}}}`
		if err := c.query(ctx, q, map[string]any{"ids": chunk}, &d); err != nil {
			return out, err
		}
		for i := range d.Page.Media {
			out = append(out, d.Page.Media[i].show())
		}
		c.meet(shows(d.Page.Media))
	}
	return out, nil
}

// Link is one member of a franchise.
type Link struct {
	Show  model.Show
	Kind  string
	Start int
}

var follow = map[string]string{"PREQUEL": "main", "SEQUEL": "main", "PARENT": "main", "SIDE_STORY": "side", "SPIN_OFF": "side", "SUMMARY": "summary", "COMPILATION": "summary", "ALTERNATIVE": "alternative"}

// Chain walks the franchise outward and returns it in release order.
func (c *Client) Chain(ctx context.Context, id int) ([]Link, error) {
	return Get(ctx, c.Cache, "chain/"+strconv.Itoa(id), 7*24*time.Hour, func(ctx context.Context) ([]Link, error) {
		links := map[int]*Link{}
		kinds := map[int]string{id: "main"}
		todo := []int{id}
		for round := 0; round < 6 && len(todo) > 0 && len(links) < 60; round++ {
			var d struct{ Page page }
			q := `query($ids:[Int]){Page(perPage:50){media(id_in:$ids,type:ANIME){` + cardFields + ` relations{edges{relationType(version:2) node{id type}}}}}}`
			if err := c.query(ctx, q, map[string]any{"ids": todo[:min(len(todo), 50)]}, &d); err != nil {
				if round > 0 {
					break // part of the franchise is better than none
				}
				return nil, err
			}
			todo = nil
			c.meet(shows(d.Page.Media))
			for i := range d.Page.Media {
				m := &d.Page.Media[i]
				kind := kinds[m.ID]
				if m.Format == "MUSIC" || m.IsAdult {
					continue
				}
				links[m.ID] = &Link{Show: m.show(), Kind: kind, Start: m.StartDate.key()}
				if kind == "alternative" || kind == "summary" {
					continue // their own families are other stories
				}
				for _, e := range m.Relations.Edges {
					k, ok := follow[e.RelationType]
					if !ok || e.Node.Type != "ANIME" || kinds[e.Node.ID] != "" {
						continue
					}
					if kind == "side" && k == "main" && e.RelationType != "PARENT" {
						k = "side"
					}
					kinds[e.Node.ID] = k
					todo = append(todo, e.Node.ID)
				}
			}
		}
		out := make([]Link, 0, len(links))
		for _, l := range links {
			out = append(out, *l)
		}
		slices.SortFunc(out, func(a, b Link) int {
			return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.Show.ID, b.Show.ID))
		})
		return out, nil
	})
}

// ListEntry is one row of a public AniList list.
type ListEntry struct {
	Show            model.Show
	Status          string
	Score, Progress int
	At              int64
}

func (c *Client) List(ctx context.Context, user string) ([]ListEntry, error) {
	var d struct {
		MediaListCollection struct {
			Lists []struct {
				Entries []struct {
					Status    string
					Score     float64
					Progress  int
					UpdatedAt int64
					Media     alMedia
				}
			}
		}
	}
	q := `query($u:String){MediaListCollection(userName:$u,type:ANIME){lists{entries{status score(format:POINT_100) progress updatedAt media{` + cardFields + `}}}}}`
	err := c.query(ctx, q, map[string]any{"u": user}, &d)
	var me *model.Error
	if errors.As(err, &me) && me.Code == "not_found" {
		return nil, model.Err("not_found", "There is no public AniList list by that name.", "Check the spelling, and that the list is public.")
	}
	if err != nil {
		return nil, err
	}
	status := map[string]string{"CURRENT": model.Watching, "REPEATING": model.Watching, "PLANNING": model.Planned, "COMPLETED": model.Completed, "PAUSED": model.Paused, "DROPPED": model.Dropped}
	var out []ListEntry
	for _, l := range d.MediaListCollection.Lists {
		for i := range l.Entries {
			e := &l.Entries[i]
			if st := status[e.Status]; st != "" && e.Media.ID != 0 {
				out = append(out, ListEntry{e.Media.show(), st, int(e.Score), e.Progress, e.UpdatedAt})
			}
		}
	}
	return out, nil
}
