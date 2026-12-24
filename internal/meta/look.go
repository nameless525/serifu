package meta

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/model"
)

// Person is a character, or somebody who makes shows.
type Person struct {
	ID        int             `json:"id"`
	Name      string          `json:"name"`
	Native    string          `json:"native,omitempty"`
	Names     []string        `json:"names,omitempty"` // others, none that spoils
	Character bool            `json:"character,omitempty"`
	Fans      int             `json:"fans,omitempty"`
	Does      string          `json:"does,omitempty"`
	Show      *model.ShowLink `json:"show,omitempty"` // the best known one
}

// Wanted is what one request can bring.
type Wanted struct {
	Cards  []int
	Titles []string // to look for among the titles
	Names  []string // and among characters and people
}

func (w Wanted) None() bool { return len(w.Cards)+len(w.Titles)+len(w.Names) == 0 }

func askKey(kind, q string) string {
	q = strings.Join(strings.Fields(strings.ToLower(strings.ToValidUTF8(q, ""))), " ")
	if r := []rune(q); len(r) > 100 {
		q = strings.TrimSpace(string(r[:100]))
	}
	return kind + q
}

func (c *Client) peekAsked(key string) (asked, bool) {
	c.cards.open()
	defer c.cards.mu.Unlock()
	a := c.cards.asked[key]
	if a == nil || a.old() {
		return asked{}, false
	}
	return *a, true
}

// PeekTitles is what AniList's search brought for a title. ok is false when it wasn't asked lately.
func (c *Client) PeekTitles(q string) (ids []int, ok bool) {
	a, ok := c.peekAsked(askKey("t ", q))
	return a.IDs, ok
}

// PeekPeople is the same for a name.
func (c *Client) PeekPeople(q string) ([]Person, bool) {
	a, ok := c.peekAsked(askKey("n ", q))
	return a.People, ok
}

// Unasked leaves out of w what is here already. Old cards stay out too: they are no reason to ask.
func (c *Client) Unasked(w Wanted) (rest Wanted) {
	if len(w.Cards) > 0 {
		rest.Cards = c.PeekCards(w.Cards).Lack
	}
	for _, q := range w.Titles {
		if _, ok := c.PeekTitles(q); !ok {
			rest.Titles = append(rest.Titles, q)
		}
	}
	for _, q := range w.Names {
		if _, ok := c.PeekPeople(q); !ok {
			rest.Names = append(rest.Names, q)
		}
	}
	return rest
}

// patience is how long a Look waits before it uses up a request, when many went out within the last
// minute. AniList allows thirty, and the other pages want some of them.
var patience = []struct {
	sent int
	wait time.Duration
}{{20, -1}, {14, time.Second}, {8, 400 * time.Millisecond}, {0, 0}}

// may lets a request out. It says no when ctx ends first, or when there were too many.
func (c *Client) may(ctx context.Context) bool {
	c.mu.Lock()
	c.looks = slices.DeleteFunc(c.looks, func(t time.Time) bool { return old(t, time.Minute) })
	n, dead := len(c.looks), !old(c.dead, 3*time.Second)
	c.mu.Unlock()
	if dead {
		return false
	}
	i := slices.IndexFunc(patience, func(p struct {
		sent int
		wait time.Duration
	}) bool {
		return n >= p.sent
	})
	wait := patience[i].wait
	if wait < 0 {
		return false
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
	}
	if ctx.Err() != nil || c.Busy() {
		return false
	}
	c.mu.Lock()
	c.looks = append(c.looks, time.Now())
	c.mu.Unlock()
	return true
}

// Look asks AniList for everything in w that isn't here yet, in one request, and remembers it. What it
// can't bring is left out. Nothing is sent once ctx has ended, but what was sent is read to its end,
// because it has been counted.
func (c *Client) Look(ctx context.Context, w Wanted) {
	if tired := c.PeekCards(w.Cards).Tired; !c.Unasked(w).None() {
		c.look(ctx, func() Wanted {
			rest := c.Unasked(w)
			if !rest.None() {
				rest.Cards = append(rest.Cards, tired...)
			}
			return rest
		})
	} else if len(tired) > 0 { // what is here will do for now
		go c.look(context.Background(), func() Wanted { return Wanted{Cards: c.PeekCards(tired).Tired} })
	}
}

// look waits for its turn, asks what is wanted by then, and sends that.
func (c *Client) look(ctx context.Context, want func() Wanted) {
	if c.Busy() {
		return
	}
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return
	}
	w := want()
	if w.None() || !c.may(ctx) {
		<-c.turn
		return
	}
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		defer func() { <-c.turn }()
		c.send(context.WithoutCancel(ctx), w)
	}()
	select {
	case <-sent:
	case <-ctx.Done():
	}
}

const (
	linkFields = `id type isAdult title{english romaji native} coverImage{large color}`
	nameFields = `id favourites name{full native alternative}` // alternativeSpoiler is just that
)

type alPerson struct {
	ID         int
	Favourites int
	Name       struct {
		Full, Native string
		Alternative  []string
	}
	Media struct{ Nodes []alMedia }

	PrimaryOccupations []string
	StaffMedia         struct {
		Edges []struct {
			StaffRole string
			Node      alMedia
		}
	}
	CharacterMedia struct{ Nodes []alMedia }
}

func (c *Client) send(ctx context.Context, w Wanted) {
	w.Cards = w.Cards[:min(len(w.Cards), perLook)]
	var decl, parts []string
	vars := map[string]any{}
	if len(w.Cards) > 0 {
		vars["ids"] = w.Cards
		decl = append(decl, "$ids:[Int]")
		parts = append(parts, fmt.Sprintf(`cards:Page(perPage:%d){media(id_in:$ids,type:ANIME,isAdult:false){...card}}`, perLook))
	}
	for i, q := range w.Titles {
		vars[fmt.Sprint("t", i)] = askKey("", q)
		decl = append(decl, fmt.Sprintf("$t%d:String", i))
		parts = append(parts, fmt.Sprintf(`t%d:Page(perPage:15){media(search:$t%[1]d,type:ANIME,isAdult:false,sort:SEARCH_MATCH){...card}}`, i))
	}
	for i, q := range w.Names {
		vars[fmt.Sprint("n", i)] = askKey("", q)
		decl = append(decl, fmt.Sprintf("$n%d:String", i))
		parts = append(parts, fmt.Sprintf(`c%d:Page(perPage:12){characters(search:$n%[1]d,sort:FAVOURITES_DESC){`+nameFields+` media(type:ANIME,sort:POPULARITY_DESC,perPage:3){nodes{...link}}}}
s%[1]d:Page(perPage:12){staff(search:$n%[1]d,sort:FAVOURITES_DESC){`+nameFields+` primaryOccupations staffMedia(type:ANIME,sort:POPULARITY_DESC,perPage:5){edges{staffRole node{...link}}} characterMedia(sort:POPULARITY_DESC,perPage:2){nodes{...link}}}}`, i))
	}
	q := "query(" + strings.Join(decl, ",") + "){\n" + strings.Join(parts, "\n") + "\n}"
	if len(w.Cards)+len(w.Titles) > 0 {
		q += "\nfragment card on Media{" + cardFields + "}"
	}
	if len(w.Names) > 0 {
		q += "\nfragment link on Media{" + linkFields + "}"
	}
	var d map[string]*struct{ Media, Characters, Staff json.RawMessage }
	_ = c.query(ctx, q, vars, &d) // d has what came, even then

	// A part that is broken counts as not asked.
	media := func(name string) ([]model.Show, bool) {
		var ms []alMedia
		if p := d[name]; p == nil || json.Unmarshal(p.Media, &ms) != nil || ms == nil {
			return nil, false
		}
		return shows(ms), true
	}
	var met []model.Show
	var gone []int
	if got, ok := media("cards"); ok {
		met = got
		gone = slices.DeleteFunc(slices.Clone(w.Cards), func(id int) bool {
			return slices.ContainsFunc(got, func(x model.Show) bool { return x.ID == id })
		})
		if len(got) == 0 && len(gone) > 2 {
			gone = nil // more likely that something is wrong over there
		}
	}
	now := time.Now().Unix()
	news := map[string]*asked{}
	for i, q := range w.Titles {
		if got, ok := media(fmt.Sprint("t", i)); ok {
			a := &asked{at: now}
			for _, x := range got {
				a.IDs = append(a.IDs, x.ID)
			}
			met = append(met, got...)
			news[askKey("t ", q)] = a
		}
	}
	for i, q := range w.Names {
		var chars, staff []alPerson
		cp, sp := d[fmt.Sprint("c", i)], d[fmt.Sprint("s", i)]
		if cp == nil || sp == nil || json.Unmarshal(cp.Characters, &chars) != nil || json.Unmarshal(sp.Staff, &staff) != nil {
			continue
		}
		a := &asked{at: now}
		for _, p := range chars {
			if x, ok := p.character(); ok {
				a.People = append(a.People, x)
			}
		}
		for _, p := range staff {
			if x, ok := p.maker(); ok {
				a.People = append(a.People, x)
			}
		}
		news[askKey("n ", q)] = a
	}
	c.meet(met) // before the answers that name them
	if len(news)+len(gone) > 0 {
		k := &c.cards
		k.open()
		maps.Copy(k.asked, news)
		for _, id := range gone {
			k.shows[id] = &card{at: now, used: now}
		}
		k.touch()
		k.mu.Unlock()
	}
	if len(gone) > 0 && c.Lost != nil {
		c.Lost(gone)
	}
}

func (p *alPerson) person() Person {
	names := slices.DeleteFunc(slices.Clone(p.Name.Alternative), func(n string) bool { return strings.TrimSpace(n) == "" })
	return Person{ID: p.ID, Name: strings.Join(strings.Fields(p.Name.Full), " "), Native: p.Name.Native, Names: names, Fans: p.Favourites}
}

// link is the first of the shows that can be shown.
func link(ms []alMedia) *model.ShowLink {
	for i := range ms {
		if m := &ms[i]; m.ID != 0 && !m.IsAdult && m.Type == "ANIME" {
			c := m.show().Card
			return &model.ShowLink{ID: c.ID, Title: c.Title, Cover: c.CoverSmall, Color: c.Color}
		}
	}
	return nil
}

func (p *alPerson) character() (Person, bool) {
	out := p.person()
	out.Character, out.Show = true, link(p.Media.Nodes)
	return out, p.ID != 0 && out.Name != "" && out.Show != nil
}

// jobs are what makes somebody worth finding, by words in what AniList calls it.
var jobs = []struct {
	does  string
	words []string
}{
	{"Voice actor", []string{"voice act", "seiyuu"}},
	{"Director", []string{"director"}},
	{"Writer", []string{"original creator", "original story", "mangaka", "series composition", "script", "screenplay", "writer", "author", "novelist"}},
	{"Composer", []string{"music", "composer"}},
}

var lesser = []string{"assistant", "episode", "(ep", "animation director", "sound director", "art director", "photography", "unit director", "action director", "technical", "cg ", "3d", "theme song", "insert song"}

func job(s string) string {
	s = strings.ToLower(s)
	in := func(w string) bool { return strings.Contains(s, w) }
	if !slices.ContainsFunc(lesser, in) {
		for _, j := range jobs {
			if slices.ContainsFunc(j.words, in) {
				return j.does
			}
		}
	}
	return ""
}

// maker is somebody who directed, wrote, composed or voices.
func (p *alPerson) maker() (Person, bool) {
	out := p.person()
	for _, o := range p.PrimaryOccupations {
		out.Does = cmp.Or(out.Does, job(o))
	}
	var made []alMedia
	for _, e := range p.StaffMedia.Edges { // the best known shows first
		if does := job(e.StaffRole); does != "" {
			made = append(made, e.Node)
			out.Does = cmp.Or(out.Does, does)
		}
	}
	if len(p.CharacterMedia.Nodes) > 0 {
		out.Does = cmp.Or(out.Does, "Voice actor")
	}
	out.Show = cmp.Or(link(made), link(p.CharacterMedia.Nodes))
	if out.Does == "Voice actor" {
		out.Show = cmp.Or(link(p.CharacterMedia.Nodes), link(made))
	}
	return out, p.ID != 0 && out.Name != "" && out.Does != "" && out.Show != nil
}

// Works lists the shows somebody made or has a voice in, the best known first.
func (c *Client) Works(ctx context.Context, id int) ([]model.Show, error) {
	return Get(ctx, c.Cache, "person/"+strconv.Itoa(id), 7*24*time.Hour, func(ctx context.Context) ([]model.Show, error) {
		var d struct {
			Staff struct{ A, B, C, D struct{ Nodes []alMedia } }
		}
		q := `query($id:Int){Staff(id:$id){a:staffMedia(type:ANIME,sort:POPULARITY_DESC,page:1,perPage:25){nodes{...card}} b:staffMedia(type:ANIME,sort:POPULARITY_DESC,page:2,perPage:25){nodes{...card}}
c:characterMedia(sort:POPULARITY_DESC,page:1,perPage:25){nodes{...card}} d:characterMedia(sort:POPULARITY_DESC,page:2,perPage:25){nodes{...card}}}}
fragment card on Media{type ` + cardFields + `}`
		if err := c.query(ctx, q, map[string]any{"id": id}, &d); err != nil {
			return nil, err
		}
		all := slices.Concat(d.Staff.A.Nodes, d.Staff.B.Nodes, d.Staff.C.Nodes, d.Staff.D.Nodes)
		out := shows(slices.DeleteFunc(all, func(m alMedia) bool { return m.Type != "ANIME" }))
		slices.SortStableFunc(out, func(a, b model.Show) int { return cmp.Compare(b.Popularity, a.Popularity) })
		c.meet(out)
		return out, nil
	})
}
