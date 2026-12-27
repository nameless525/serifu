// Package model is the Go side of web/src/lib/types.ts. JSON names must match it exactly.
package model

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Mode string

const (
	Sub Mode = "sub"
	Dub Mode = "dub"
)

func (m Mode) Valid() bool { return m == Sub || m == Dub }

const (
	Watching  = "watching"
	Planned   = "planned"
	Completed = "completed"
	Paused    = "paused"
	Dropped   = "dropped"
)

func ValidStatus(s string) bool {
	switch s {
	case Watching, Planned, Completed, Paused, Dropped:
		return true
	}
	return false
}

type Title struct {
	Main   string `json:"main"`
	Romaji string `json:"romaji"`
	Native string `json:"native"`
}

type Color struct {
	Hue  float64 `json:"hue"`
	Tint float64 `json:"tint"`
}

type Entry struct {
	Status    string `json:"status"`
	Ep        string `json:"ep"`
	NextEp    string `json:"nextEp,omitempty"`
	Score     int    `json:"score,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type NextAiring struct {
	Ep int   `json:"ep"`
	At int64 `json:"at"`
}

type Card struct {
	ID         int         `json:"id"`
	MalID      int         `json:"malId,omitempty"`
	Title      Title       `json:"title"`
	Cover      string      `json:"cover"`
	CoverSmall string      `json:"coverSmall"`
	Color      Color       `json:"color"`
	Format     string      `json:"format,omitempty"`
	Status     string      `json:"status,omitempty"`
	Episodes   int         `json:"episodes,omitempty"`
	Aired      int         `json:"aired,omitempty"`
	Season     string      `json:"season,omitempty"`
	Year       int         `json:"year,omitempty"`
	Score      int         `json:"score,omitempty"`
	Minutes    int         `json:"minutes,omitempty"`
	Genres     []string    `json:"genres"`
	Next       *NextAiring `json:"next,omitempty"`
	Entry      *Entry      `json:"entry,omitempty"`
}

// Now returns the card as it stands at t: an episode whose air time has passed counts as aired
// even when the cached metadata predates it.
func (c Card) Now(t time.Time) Card {
	if c.Next != nil && c.Next.At <= t.Unix() {
		c.Aired = max(c.Aired, c.Next.Ep)
		c.Next = nil
	}
	return c
}

// Show is a Card plus what only the server needs. It is what gets cached and stored.
type Show struct {
	Card
	Banner     string   `json:"banner,omitempty"`
	Names      []string `json:"names,omitempty"` // synonyms
	Popularity int      `json:"popularity,omitempty"`
}

// AllNames lists every title the show is known by, most useful for searching first.
func (s Show) AllNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range append([]string{s.Title.Main, s.Title.Romaji}, append(s.Names, s.Title.Native)...) {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

type Ribbon struct {
	Bars string      `json:"bars"`
	Op   *[2]float64 `json:"op,omitempty"`
	Ed   *[2]float64 `json:"ed,omitempty"`
	Len  float64     `json:"len"`
}

type Resume struct {
	Card      Card    `json:"card"`
	Kind      string  `json:"kind"`
	Ep        string  `json:"ep"`
	EpTitle   string  `json:"epTitle,omitempty"`
	Pos       float64 `json:"pos"`
	Dur       float64 `json:"dur"`
	At        int64   `json:"at"`
	Mode      Mode    `json:"mode"`
	Line      string  `json:"line,omitempty"`
	Still     string  `json:"still"`
	StillKind string  `json:"stillKind"`
	Ribbon    *Ribbon `json:"ribbon,omitempty"`
	NextEp    string  `json:"nextEp,omitempty"`
}

type Airing struct {
	Card Card  `json:"card"`
	Ep   int   `json:"ep"`
	At   int64 `json:"at"`
}

type Shelf struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Items []Card `json:"items"`
	Query string `json:"query"`
}

type Home struct {
	Resume  []Resume `json:"resume"`
	Today   []Airing `json:"today"`
	Shelves []Shelf  `json:"shelves"`
	At      int64    `json:"at"`
}

type Episode struct {
	N        string  `json:"n"`
	Title    string  `json:"title,omitempty"`
	Synopsis string  `json:"synopsis,omitempty"`
	Still    string  `json:"still,omitempty"`
	AiredAt  int64   `json:"airedAt,omitempty"`
	Minutes  int     `json:"minutes,omitempty"`
	Aired    bool    `json:"aired"`
	Filler   bool    `json:"filler,omitempty"`
	Recap    bool    `json:"recap,omitempty"`
	Ribbon   *Ribbon `json:"ribbon,omitempty"`
}

type Progress struct {
	Ep   string  `json:"ep"`
	Pos  float64 `json:"pos"`
	Dur  float64 `json:"dur"`
	Done bool    `json:"done"`
	At   int64   `json:"at"`
	Mode Mode    `json:"mode"`
}

type Has struct {
	Sub []string `json:"sub,omitempty"`
	Dub []string `json:"dub,omitempty"`
}

type Media struct {
	Card
	Banner   string     `json:"banner,omitempty"`
	Synopsis string     `json:"synopsis"`
	Studios  []string   `json:"studios"`
	Source   string     `json:"source,omitempty"`
	URL      string     `json:"url"`
	Trailer  string     `json:"trailer,omitempty"`
	Eps      []Episode  `json:"eps"`
	Progress []Progress `json:"progress"`
	Resume   *Resume    `json:"resume,omitempty"`
	Has      *Has       `json:"has,omitempty"`
	Similar  []Card     `json:"similar"`
}

type ChainItem struct {
	Card    Card   `json:"card"`
	Kind    string `json:"kind"`
	Current bool   `json:"current"`
}

type PlayRequest struct {
	ID    int    `json:"id"`
	Ep    string `json:"ep"`
	Mode  Mode   `json:"mode"`
	Fresh bool   `json:"fresh,omitempty"`
}

type Server struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	Qualities []int  `json:"qualities"`
	Src       string `json:"src"`
	Local     bool   `json:"local,omitempty"`
	Ms        *int64 `json:"ms"`
	OK        bool   `json:"ok"`
}

type Session struct {
	SID      string   `json:"sid"`
	ID       int      `json:"id"`
	Ep       string   `json:"ep"`
	Mode     Mode     `json:"mode"`
	Title    Title    `json:"title"`
	EpTitle  string   `json:"epTitle,omitempty"`
	Color    Color    `json:"color"`
	Still    string   `json:"still,omitempty"`
	Servers  []Server `json:"servers"`
	ResumeAt float64  `json:"resumeAt"`
	Prev     string   `json:"prev,omitempty"`
	Next     string   `json:"next,omitempty"`
	NextInfo *Episode `json:"nextInfo,omitempty"`
	Cues     string   `json:"cues,omitempty"`
	TookMs   int64    `json:"tookMs"`
	Cached   bool     `json:"cached"`
}

type Cue struct {
	S   float64 `json:"s"`
	E   float64 `json:"e"`
	T   string  `json:"t"`
	Top bool    `json:"top,omitempty"`
	I   bool    `json:"i,omitempty"`
}

type CueTrack struct {
	Cues   []Cue  `json:"cues"`
	Signs  []Cue  `json:"signs"`
	Source string `json:"source"`
}

type Skip struct {
	Kind string  `json:"kind"`
	S    float64 `json:"s"`
	E    float64 `json:"e"`
}

type ProgressReport struct {
	ID   int     `json:"id"`
	Ep   string  `json:"ep"`
	Pos  float64 `json:"pos"`
	Dur  float64 `json:"dur"`
	Mode Mode    `json:"mode"`
	Line string  `json:"line,omitempty"`
}

type Quote struct {
	Key     string  `json:"key"`
	ID      int     `json:"id"`
	Title   Title   `json:"title"`
	Cover   string  `json:"cover"`
	Color   Color   `json:"color"`
	Ep      string  `json:"ep"`
	S       float64 `json:"s"`
	Line    string  `json:"line"`
	Before  string  `json:"before,omitempty"`
	After   string  `json:"after,omitempty"`
	SavedAt int64   `json:"savedAt,omitempty"`
	Marks   []Mark  `json:"marks,omitempty"`
}

// Mark is a part of a text, from and to in UTF-16 units, as the page counts.
type Mark = [2]int

type SearchResult struct {
	Items []Card `json:"items"`
	Page  int    `json:"page"`
	More  bool   `json:"more"`
}

// Found is what the words somebody typed can mean.
type Found struct {
	Order    []string       `json:"order"` // the groups that have something, the one with the best hit first
	Shows    []FoundShow    `json:"shows"`
	Kinds    []FoundKind    `json:"kinds"`
	People   []FoundPerson  `json:"people"`
	Episodes []FoundEpisode `json:"episodes"`
	Lines    []Quote        `json:"lines"`
	More     bool           `json:"more"` // AniList could add something
}

type FoundShow struct {
	Card  Card       `json:"card"`
	Marks []Mark     `json:"marks,omitempty"`
	Also  *FoundAlso `json:"also,omitempty"`
	Ep    string     `json:"ep,omitempty"`
}

// FoundAlso is the name a show was found by, when it is not the one shown.
type FoundAlso struct {
	Name  string `json:"name"`
	Marks []Mark `json:"marks"`
}

// FoundKind is a kind of show. Query goes after /browse?.
type FoundKind struct {
	Label string `json:"label"`
	Query string `json:"query"`
	Count int    `json:"count"`
}

// FoundPerson is a character, who leads to a show, or somebody who made some.
type FoundPerson struct {
	ID    int       `json:"id"`
	Name  string    `json:"name"`
	Marks []Mark    `json:"marks"`
	Role  string    `json:"role"` // "character" or "person"
	Show  *ShowLink `json:"show,omitempty"`
	Does  string    `json:"does,omitempty"`
	Query string    `json:"query,omitempty"`
}

// ShowLink is as much of a show as a small row needs.
type ShowLink struct {
	ID    int    `json:"id"`
	Title Title  `json:"title"`
	Cover string `json:"cover"`
	Color Color  `json:"color"`
}

type FoundEpisode struct {
	ShowLink
	Ep    string `json:"ep"`
	Name  string `json:"name"`
	Marks []Mark `json:"marks"`
}

type Download struct {
	Key     string   `json:"key"`
	ID      int      `json:"id"`
	Title   Title    `json:"title"`
	Cover   string   `json:"cover"`
	Ep      string   `json:"ep"`
	Mode    Mode     `json:"mode"`
	Quality string   `json:"quality"`
	State   string   `json:"state"`
	Pct     *float64 `json:"pct"`
	Speed   string   `json:"speed,omitempty"`
	ETA     string   `json:"eta,omitempty"`
	Held    bool     `json:"held,omitempty"` // the server sends nothing right now
	File    string   `json:"file,omitempty"`
	Missing bool     `json:"missing,omitempty"`
	Bytes   int64    `json:"bytes,omitempty"`
	Error   string   `json:"error,omitempty"`
	At      int64    `json:"at"`
}

// Space is how much room downloads have and take, in bytes.
type Space struct {
	Dir  string `json:"dir"`
	Free int64  `json:"free"`
	Used int64  `json:"used"`
}

type Tool struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Need    string `json:"need"`
	Why     string `json:"why"`
	Install string `json:"install,omitempty"`
	Managed bool   `json:"managed,omitempty"`
	Bundled bool   `json:"bundled,omitempty"` // it came with Serifu
}

type Doctor struct {
	Ready     bool   `json:"ready"`
	Tools     []Tool `json:"tools"`
	CheckedAt int64  `json:"checkedAt"`
}

type AutoSkip struct {
	Op     bool `json:"op"`
	Ed     bool `json:"ed"`
	Recap  bool `json:"recap"`
	Filler bool `json:"filler"`
}

type SubSettings struct {
	Shown bool    `json:"shown"`
	Size  float64 `json:"size"`
	Color string  `json:"color"`
	Font  string  `json:"font"`
	Lift  float64 `json:"lift"`
	Delay float64 `json:"delay"`
	Signs bool    `json:"signs"`
}

type Settings struct {
	Theme           string      `json:"theme"`
	TitleLang       string      `json:"titleLang"`
	Mode            Mode        `json:"mode"`
	Quality         string      `json:"quality"`
	Player          string      `json:"player"`
	AutoNext        bool        `json:"autoNext"`
	AutoSkip        AutoSkip    `json:"autoSkip"`
	HideSpoilers    bool        `json:"hideSpoilers"`
	EpisodeLabels   bool        `json:"episodeLabels"`
	Prefetch        bool        `json:"prefetch"`
	Speed           float64     `json:"speed"`
	NightAudio      bool        `json:"nightAudio"`
	Subs            SubSettings `json:"subs"`
	DownloadDir     string      `json:"downloadDir"`
	DownloadQuality string      `json:"downloadQuality"`
	AniCliPath      string      `json:"aniCliPath"`
	KeepAniCli      bool        `json:"keepAniCli"` // fetch newer versions of our own copy
	SyncHistory     bool        `json:"syncHistory"`
}

// Window is what the server does for a page in a window of ours: it saves pictures, and may choose folders.
type Window struct {
	Folder bool `json:"folder"`
}

type Boot struct {
	Version  string   `json:"version"`
	App      string   `json:"app,omitempty"` // "android" or "ios", when the page is in one of those apps
	Demo     bool     `json:"demo"`
	Window   *Window  `json:"window,omitempty"` // nil in a browser, and where the app does this itself
	Settings Settings `json:"settings"`
	Doctor   Doctor   `json:"doctor"`
	Home     *Home    `json:"home,omitempty"`
	Guest    *Guest   `json:"guest,omitempty"` // only for a page on a phone that this computer let in
}

// Guest is whose page it is, and what that computer calls the phone.
type Guest struct {
	Computer string `json:"computer"`
	Name     string `json:"name"`
}

// Phones is who else may use this Serifu.
type Phones struct {
	On      bool       `json:"on"`
	Ways    []PhoneWay `json:"ways"`
	Phones  []Phone    `json:"phones"`
	Problem string     `json:"problem,omitempty"`
}

// PhoneWay is an address of this computer that a phone can open.
type PhoneWay struct {
	Kind string `json:"kind"` // "home" or "tailscale"
	URL  string `json:"url"`
}

type Phone struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Added int64  `json:"added"`
	Seen  int64  `json:"seen"`
	Here  bool   `json:"here"` // a page of it is open now
}

// PhoneCode lets in one phone.
type PhoneCode struct {
	URL   string   `json:"url"`
	Code  string   `json:"code"`
	QR    []string `json:"qr"`
	Until int64    `json:"until"`
}

// Link is one line of ani-cli's output: one quality on one server. It never leaves the process.
type Link struct {
	Height  int // 0 when ani-cli says "default"
	Server  string
	URL     string
	Referer string
	Origin  string
	HLS     bool
	Audio   string
	Sub     string
}

var epRe = regexp.MustCompile(`^\d{1,5}(\.\d{1,3})?$`)

// ValidEp guards every place an episode number becomes a file name or an argument.
func ValidEp(s string) bool { return epRe.MatchString(s) }

func EpNum(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }
