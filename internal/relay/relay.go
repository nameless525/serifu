// Package relay streams video from the servers ani-cli found, sending the headers they expect.
// The page only ever sees signed, same-origin addresses.
package relay

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/model"
)

const (
	maxPlaylist = 4 << 20
	maxTargets  = 60_000
	maxVariants = 60
	maxAhead    = 60
	maxAddress  = 8 << 10  // one address
	maxHeld     = 32 << 20 // all the addresses of a session
	maxSessions = 16
	idleLimit   = 6 * time.Hour
	probeLimit  = 2500 * time.Millisecond
	probeBytes  = 128 << 10

	// DefaultAgent is used when ani-cli's own cannot be read.
	DefaultAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

type Options struct {
	AllowPrivate bool // tests only
	// Wrap lets the demo and tests stand between the relay and the network.
	Wrap func(http.RoundTripper) http.RoundTripper
}

type Relay struct {
	client *http.Client
	key    []byte
	bufs   sync.Pool

	mu       sync.Mutex
	sessions map[string]*Session
}

func New(o Options) *Relay {
	var rt http.RoundTripper = newTransport(o.AllowPrivate)
	if o.Wrap != nil {
		rt = o.Wrap(rt)
	}
	key := make([]byte, 32)
	rand.Read(key)
	return &Relay{
		key:      key,
		sessions: map[string]*Session{},
		bufs:     sync.Pool{New: func() any { b := make([]byte, 64<<10); return &b }},
		client: &http.Client{Transport: rt, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 || r.URL.Scheme != "https" && r.URL.Scheme != "http" {
				return errors.New("refused redirect")
			}
			return nil
		}},
	}
}

// target is one upstream address and the server whose headers it needs.
type target struct {
	url    string
	server int
}

type Session struct {
	ID    string
	relay *Relay
	agent string

	mu      sync.Mutex
	ahead   *Ahead // until the race is over
	used    time.Time
	servers []*server
	targets []target
	index   map[target]uint32
	held    int // bytes of addresses in targets
}

type server struct {
	name  string
	hls   bool
	given []model.Link // from ani-cli, best first; never changes

	// The rest is under Session.mu.
	links  []model.Link // what there is to play, best first: given, or what its playlists turned out to hold
	opened bool         // those playlists have been read
	absent bool         // they were refused, so there is nothing to choose here
	probed bool
	ok     bool
	gone   bool // answered, and the answer was no
	ms     int64
	dur    float64
	cached map[string]*fetched // playlists already read
}

type fetched struct {
	body []byte
	base *url.URL
}

// Ahead tries servers while ani-cli is still busy, before it is known which is which.
type Ahead struct {
	relay *Relay
	ctx   context.Context
	Stop  context.CancelFunc // ends whatever is still under way

	mu    sync.Mutex
	tries map[string]*try
}

// try is one playlist or one piece of video being fetched.
type try struct {
	done chan struct{}
	list *fetched // the playlist
	ms   int64    // or how long the piece took
	err  error
}

func (r *Relay) Ahead() *Ahead {
	a := &Ahead{relay: r, tries: map[string]*try{}}
	a.ctx, a.Stop = context.WithCancel(context.Background())
	return a
}

// Spot starts on a server, and does all that the race will ask for.
func (a *Ahead) Spot(agent string, l model.Link) {
	a.list(agent, l, l.URL, func(f *fetched) {
		if !isMaster(f.body) {
			a.piece(agent, l, f)
		} else if q := bestFirst(unfold(f.body, f.base, l)); len(q) > 0 {
			a.list(agent, l, q[0].URL, func(f *fetched) { a.piece(agent, l, f) })
			a.list(agent, l, q[0].Audio, func(f *fetched) { a.piece(agent, l, f) }) // the picture waits for its sound
		}
	})
}

// list reads a playlist. then runs before anyone hears of it, so that what it starts can be found.
func (a *Ahead) list(agent string, l model.Link, url string, then func(*fetched)) {
	a.start(url, func(ctx context.Context, t *try) {
		if t.list, t.err = a.relay.read(ctx, agent, l, url); t.err == nil {
			then(t.list)
		}
	})
}

func (a *Ahead) piece(agent string, l model.Link, f *fetched) {
	seg, _ := inspect(f.body, f.base)
	a.start(seg, func(ctx context.Context, t *try) { t.ms, t.err = a.relay.taste(ctx, agent, l, seg) })
}

func (a *Ahead) start(url string, f func(context.Context, *try)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if url == "" || a.tries[url] != nil || len(a.tries) >= maxAhead {
		return
	}
	t := &try{done: make(chan struct{})}
	a.tries[url] = t
	go func() {
		defer close(t.done)
		ctx, cancel := context.WithTimeout(a.ctx, probeLimit)
		defer cancel()
		f(ctx, t)
	}()
}

// take waits for a fetch that is under way. It returns nil when there is none, or none that worked.
func (a *Ahead) take(ctx context.Context, url string) *try {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	t := a.tries[url]
	a.mu.Unlock()
	if t == nil {
		return nil
	}
	select {
	case <-t.done:
		if t.err == nil {
			return t
		}
	case <-ctx.Done():
	}
	return nil
}

// Open groups links by server and makes them playable. agent is the User-Agent to send, and ahead
// what has been read already, or nil.
func (r *Relay) Open(agent string, links []model.Link, ahead *Ahead) *Session {
	id := make([]byte, 12)
	rand.Read(id)
	s := &Session{ID: base64.RawURLEncoding.EncodeToString(id), relay: r, agent: agent, ahead: ahead, used: time.Now(), index: map[target]uint32{}}
	byName := map[string]*server{}
	for _, l := range links {
		k := l.Server + "\x00" + strconv.FormatBool(l.HLS)
		sv := byName[k]
		if sv == nil {
			sv = &server{name: l.Server, hls: l.HLS, cached: map[string]*fetched{}}
			byName[k] = sv
			s.servers = append(s.servers, sv)
		}
		sv.given = append(sv.given, l)
	}
	for _, sv := range s.servers {
		sv.given = bestFirst(sv.given)
		sv.links = sv.given
	}
	r.mu.Lock()
	r.sweep()
	r.sessions[s.ID] = s
	r.mu.Unlock()
	return s
}

func bestFirst(links []model.Link) []model.Link {
	slices.SortStableFunc(links, func(a, b model.Link) int { return cmp.Compare(b.Height, a.Height) })
	return slices.CompactFunc(links, func(a, b model.Link) bool { return a.Height == b.Height && a.Height > 0 })
}

// sweep drops idle sessions, and the least recently used beyond a fixed number.
func (r *Relay) sweep() {
	type aged struct {
		id string
		at time.Time
	}
	var all []aged
	for id, s := range r.sessions {
		s.mu.Lock()
		all = append(all, aged{id, s.used})
		s.mu.Unlock()
	}
	slices.SortFunc(all, func(a, b aged) int { return b.at.Compare(a.at) })
	for i, a := range all {
		if i >= maxSessions-1 || time.Since(a.at) > idleLimit {
			delete(r.sessions, a.id)
		}
	}
}

func (r *Relay) Session(id string) *Session {
	r.mu.Lock()
	s := r.sessions[id]
	r.mu.Unlock()
	if s != nil {
		s.mu.Lock()
		s.used = time.Now()
		s.mu.Unlock()
	}
	return s
}

func (r *Relay) Close(id string) {
	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// ---- tokens

func (s *Session) sign(n uint32) string {
	var b [16]byte
	binary.BigEndian.PutUint32(b[:4], n)
	m := hmac.New(sha256.New, s.relay.key)
	m.Write([]byte(s.ID))
	m.Write(b[:4])
	copy(b[4:], m.Sum(nil))
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// link returns the same-origin address that stands for an upstream one.
func (s *Session) link(server int) func(string) string {
	return func(u string) string {
		t := target{u, server}
		s.mu.Lock()
		n, ok := s.index[t]
		if !ok {
			if len(s.targets) >= maxTargets || len(u) > maxAddress || s.held+len(u) > maxHeld {
				s.mu.Unlock()
				return "data:,"
			}
			n = uint32(len(s.targets))
			s.targets = append(s.targets, t)
			s.index[t] = n
			s.held += len(u)
		}
		s.mu.Unlock()
		return "/relay/" + s.ID + "/u/" + s.sign(n)
	}
}

func (s *Session) lookup(token string) (target, bool) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 16 {
		return target{}, false
	}
	n := binary.BigEndian.Uint32(b)
	if !hmac.Equal([]byte(s.sign(n)), []byte(token)) {
		return target{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if int(n) >= len(s.targets) {
		return target{}, false
	}
	return s.targets[n], true
}

// ---- upstream

func (s *Session) get(ctx context.Context, t target, rng string) (*http.Response, error) {
	return s.relay.get(ctx, s.agent, s.servers[t.server].given[0], t.url, rng)
}

// get asks for url with the headers that go with l.
func (r *Relay) get(ctx context.Context, agent string, l model.Link, url, rng string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
		return nil, errors.New("refused address")
	}
	req.Header.Set("User-Agent", cmp.Or(agent, DefaultAgent))
	req.Header.Set("Accept", "*/*")
	if l.Referer != "" {
		req.Header.Set("Referer", l.Referer)
	}
	if l.Origin != "" {
		req.Header.Set("Origin", l.Origin)
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := r.client.Do(req)
	if err == nil && len(resp.Request.URL.String()) > maxAddress { // every line of a playlist would repeat it
		resp.Body.Close()
		return nil, errors.New("refused address")
	}
	return resp, err
}

type statusError int

func (e statusError) Error() string { return "HTTP " + strconv.Itoa(int(e)) }

// playlist returns a whole playlist, from memory when it has been read before.
func (s *Session) playlist(ctx context.Context, t target) (*fetched, error) {
	sv := s.servers[t.server]
	s.mu.Lock()
	f, ahead := sv.cached[t.url], s.ahead
	s.mu.Unlock()
	if f != nil {
		return f, nil
	}
	if a := ahead.take(ctx, t.url); a != nil && a.list != nil {
		f = a.list
	} else {
		var err error
		if f, err = s.relay.read(ctx, s.agent, sv.given[0], t.url); err != nil {
			return nil, err
		}
	}
	if isMaster(f.body) || bytes.Contains(f.body, []byte("#EXT-X-ENDLIST")) { // a live playlist must stay live
		s.mu.Lock()
		sv.cached[t.url] = f
		s.mu.Unlock()
	}
	return f, nil
}

// read fetches a playlist.
func (r *Relay) read(ctx context.Context, agent string, l model.Link, url string) (*fetched, error) {
	resp, err := r.get(ctx, agent, l, url, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	body, err := readPlaylist(resp.Body)
	if err != nil {
		return nil, err
	}
	if !isPlaylist(body) {
		return nil, errors.New("not a playlist")
	}
	return &fetched{body, resp.Request.URL}, nil
}

func readPlaylist(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxPlaylist+1))
	if err == nil && len(b) > maxPlaylist {
		err = errors.New("the playlist is too large")
	}
	return b, err
}

// Text fetches a small file, such as subtitles, with the headers of the server that named it.
func (s *Session) Text(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	n := slices.IndexFunc(s.servers, func(sv *server) bool {
		return slices.ContainsFunc(sv.given, func(l model.Link) bool { return l.Sub == rawURL })
	})
	resp, err := s.get(ctx, target{rawURL, max(n, 0)}, "")
	return small(resp, err, limit)
}

// Subtitles fetches the subtitle file of a link outside of any session.
func (r *Relay) Subtitles(ctx context.Context, agent string, l model.Link) ([]byte, error) {
	resp, err := r.get(ctx, agent, l, l.Sub, "")
	return small(resp, err, 6<<20)
}

func small(resp *http.Response, err error, limit int64) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// Subs lists the distinct subtitle files, in server order, those of refused servers last.
func (s *Session) Subs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, absent := range []bool{false, true} {
		for _, sv := range s.servers {
			for _, l := range sv.given {
				if sv.absent == absent && l.Sub != "" && !slices.Contains(out, l.Sub) {
					out = append(out, l.Sub)
				}
			}
		}
	}
	return out
}

// ---- the race

// Race probes every server at once. It returns when the first healthy one has answered and the
// others have had grace longer, or when all are done. The rest finish on their own.
func (s *Session) Race(ctx context.Context, grace time.Duration) {
	results := make(chan bool, len(s.servers))
	var running sync.WaitGroup
	for i := range s.servers {
		running.Go(func() { results <- s.probe(i) })
	}
	go func() { // what is left of it would only take up memory, and grow old
		running.Wait()
		s.mu.Lock()
		s.ahead = nil
		s.mu.Unlock()
	}()
	var late <-chan time.Time
	for range s.servers {
		select {
		case ok := <-results:
			if ok && late == nil {
				late = time.After(grace)
			}
		case <-late:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (s *Session) probe(i int) bool {
	sv := s.servers[i]
	limited := func(f func(ctx context.Context) error) (err error, late bool) {
		ctx, cancel := context.WithTimeout(context.Background(), probeLimit)
		defer cancel()
		err = f(ctx)
		return err, ctx.Err() != nil
	}
	var dur float64
	var ms int64
	began := time.Now()
	err, late := limited(func(ctx context.Context) error { return s.open(ctx, i) })
	if err == nil {
		err, late = limited(func(ctx context.Context) (err error) { dur, ms, err = s.taste(ctx, i); return })
	}
	if err != nil {
		ms = time.Since(began).Milliseconds()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sv.probed, sv.ok, sv.ms = true, err == nil, ms
	sv.gone = err != nil && !late
	sv.dur = dur
	return sv.ok
}

// open reads the playlists of the links ani-cli gave no height for, and puts the qualities it finds
// inside in their place. That is what ani-cli does itself when it is left to read them.
func (s *Session) open(ctx context.Context, i int) error {
	sv := s.servers[i]
	s.mu.Lock()
	opened := sv.opened || !sv.hls
	s.mu.Unlock()
	if opened {
		return nil
	}
	found, errs := make([][]model.Link, len(sv.given)), make([]error, len(sv.given))
	var wg sync.WaitGroup
	unknown := false
	for n, l := range sv.given {
		found[n] = []model.Link{l}
		if l.Height > 0 && len(sv.given) > 1 { // a lone link is opened all the same, since a master playlist cannot hold another
			continue
		}
		unknown = unknown || l.Height == 0
		wg.Go(func() {
			f, err := s.playlist(ctx, target{l.URL, i})
			if err == nil && isMaster(f.body) {
				if found[n] = unfold(f.body, f.base, l); len(found[n]) == 0 {
					err = errEmpty
				}
			}
			if err != nil {
				found[n], errs[n] = nil, err
			}
		})
	}
	wg.Wait()
	links, err := bestFirst(slices.Concat(found...)), cmp.Or(errs...)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case errors.Is(ctx.Err(), context.Canceled): // whoever wanted to know has left, which says nothing about the server
		return ctx.Err()
	case len(links) == 0:
		sv.absent = unknown && ctx.Err() == nil
		return err
	}
	sv.links, sv.opened, sv.absent = links, true, false
	return nil
}

var errEmpty = errors.New("empty playlist")

// taste tries the first piece of the best quality.
func (s *Session) taste(ctx context.Context, i int) (dur float64, ms int64, err error) {
	s.mu.Lock()
	l, ahead := s.servers[i].links[0], s.ahead
	s.mu.Unlock()
	seg := l.URL
	if l.HLS {
		if l.Audio != "" { // the player asks for it next
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), probeLimit)
				defer cancel()
				_, _ = s.playlist(ctx, target{l.Audio, i})
			}()
		}
		f, err := s.playlist(ctx, target{seg, i})
		if err != nil {
			return 0, 0, err
		}
		if seg, dur = inspect(f.body, f.base); seg == "" || isMaster(f.body) {
			return 0, 0, errEmpty
		}
	}
	if t := ahead.take(ctx, seg); t != nil && t.list == nil {
		return dur, t.ms, nil
	}
	ms, err = s.relay.taste(ctx, s.agent, s.servers[i].given[0], seg)
	return dur, ms, err
}

// taste fetches the start of a piece of video, and says how long that took.
func (r *Relay) taste(ctx context.Context, agent string, l model.Link, url string) (ms int64, err error) {
	began := time.Now()
	resp, err := r.get(ctx, agent, l, url, fmt.Sprintf("bytes=0-%d", probeBytes-1))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, statusError(resp.StatusCode)
	}
	body := bufio.NewReaderSize(resp.Body, 4096)
	head, _ := body.Peek(512)
	if isPage(head) {
		return 0, errPage
	}
	n, err := io.Copy(io.Discard, io.LimitReader(body, probeBytes))
	if n == 0 && err == nil {
		err = errors.New("empty segment")
	}
	return time.Since(began).Milliseconds(), err
}

var errPage = errors.New("a web page instead of video")

// isPage spots a block page or an error page sent with status 200 where video should be. Segments
// can be encrypted, so anything that is not plainly a page has to pass.
func isPage(head []byte) bool {
	head = bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(head, []byte("\ufeff"))))
	return bytes.HasPrefix(head, []byte("<!doctype")) || bytes.HasPrefix(head, []byte("<html")) || bytes.HasPrefix(head, []byte("<head"))
}

// Servers describes the servers for the page, fastest healthy first, then those not measured yet,
// then those that failed.
func (s *Session) Servers() []model.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	order := s.ranked()
	names := slices.Sorted(slices.Values(order)) // labels follow ani-cli's order
	out := make([]model.Server, 0, len(order))
	for _, i := range order {
		sv := s.servers[i]
		n, _ := slices.BinarySearch(names, i)
		m := model.Server{Name: sv.name, Label: "Server " + strconv.Itoa(n+1), Kind: "hls", OK: sv.ok || !sv.probed, Qualities: []int{},
			Src: fmt.Sprintf("/relay/%s/%d/master.m3u8", s.ID, i)}
		for _, l := range sv.links {
			if l.Height > 0 {
				m.Qualities = append(m.Qualities, l.Height)
			}
		}
		if !sv.hls {
			m.Kind, m.Src = "mp4", fmt.Sprintf("/relay/%s/%d/file", s.ID, i)
		}
		if sv.probed {
			ms := sv.ms
			m.Ms = &ms
		}
		out = append(out, m)
	}
	return out
}

// ranked lists the servers worth showing, best first. One whose playlist was refused is left out, as
// ani-cli leaves it out, unless there is no other. The caller holds the lock.
func (s *Session) ranked() []int {
	var out []int
	for i, sv := range s.servers {
		if !sv.absent {
			out = append(out, i)
		}
	}
	if out == nil {
		for i := range s.servers {
			out = append(out, i)
		}
	}
	rank := func(sv *server) int {
		switch {
		case sv.ok:
			return 0
		case !sv.probed:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b int) int {
		x, y := s.servers[a], s.servers[b]
		if c := cmp.Compare(rank(x), rank(y)); c != 0 || !x.probed {
			return c
		}
		return cmp.Compare(x.ms, y.ms)
	})
	return out
}

// Plays reports that some server has sent video.
func (s *Session) Plays() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.servers, func(sv *server) bool { return sv.ok })
}

// Dead reports that every server answered and none of them would play.
func (s *Session) Dead() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !slices.ContainsFunc(s.servers, func(sv *server) bool { return !sv.gone })
}

// Length is the episode's length if a playlist has told us, else 0.
func (s *Session) Length() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.servers {
		if sv.dur > 0 {
			return sv.dur
		}
	}
	return 0
}

// Best picks the link an external player should open: the healthiest server, nearest quality.
func (s *Session) Best(quality string) (model.Link, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.servers) == 0 {
		return model.Link{}, false
	}
	return Choose(s.servers[s.ranked()[0]].links, quality), true
}

// Choose applies a quality setting to links sorted best first.
func Choose(links []model.Link, quality string) model.Link {
	want, _ := strconv.Atoi(quality)
	switch {
	case quality == "worst":
		return links[len(links)-1]
	case want > 0:
		for _, l := range links {
			if l.Height <= want {
				return l
			}
		}
	}
	return links[0]
}

// ---- serving

var errExpired = model.Err("expired", "This stream has expired.", "Start the episode again.")

// Serve answers /relay/{sid}/{server}/master.m3u8, /relay/{sid}/{server}/file and
// /relay/{sid}/u/{token}. It returns an error only while nothing has been written.
func (r *Relay) Serve(w http.ResponseWriter, req *http.Request) error {
	p := strings.Split(strings.TrimPrefix(req.URL.Path, "/relay/"), "/")
	if len(p) != 3 {
		return model.Err("not_found", "No such stream.", "")
	}
	s := r.Session(p[0])
	if s == nil {
		return errExpired
	}
	if p[1] == "u" {
		t, ok := s.lookup(p[2])
		if !ok {
			return model.Err("not_found", "No such stream.", "")
		}
		return s.serve(w, req, t)
	}
	i, err := strconv.Atoi(p[1])
	if err != nil || i < 0 || i >= len(s.servers) {
		return model.Err("not_found", "No such server.", "")
	}
	sv := s.servers[i]
	switch {
	case p[2] == "master.m3u8" && sv.hls:
		_ = s.open(req.Context(), i) // if it fails, so will what follows, and the player moves on
		s.mu.Lock()
		links := sv.links
		s.mu.Unlock()
		writePlaylist(w, master(links, s.link(i)))
		return nil
	case p[2] == "file" && !sv.hls:
		return s.serve(w, req, target{Choose(sv.given, req.URL.Query().Get("q")).URL, i})
	}
	return model.Err("not_found", "No such stream.", "")
}

func writePlaylist(w http.ResponseWriter, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/vnd.apple.mpegurl")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

func (s *Session) serve(w http.ResponseWriter, req *http.Request, t target) error {
	s.mu.Lock()
	f := s.servers[t.server].cached[t.url]
	s.mu.Unlock()
	if f != nil {
		writePlaylist(w, rewrite(f.body, f.base, s.link(t.server)))
		return nil
	}
	resp, err := s.get(req.Context(), t, req.Header.Get("Range"))
	if err != nil {
		if req.Context().Err() != nil {
			return nil
		}
		return model.Err("offline", "This server isn't answering.", "Try another server.")
	}
	defer resp.Body.Close()
	h := w.Header()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
	case http.StatusRequestedRangeNotSatisfiable:
		h.Set("Content-Range", resp.Header.Get("Content-Range"))
		w.WriteHeader(resp.StatusCode)
		return nil
	default:
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests { // worth another try, so say so in the status
			return model.Err("offline", "This server is having trouble.", "Try another server.")
		}
		return model.Err("no_sources", "This server stopped sending the episode.", "Try another server.")
	}

	body := bufio.NewReaderSize(resp.Body, 4096)
	head, err := body.Peek(512)
	if len(head) == 0 && err != nil && err != io.EOF {
		return model.Err("offline", "This server stopped answering.", "Try another server.")
	}
	if isPage(head) {
		return model.Err("no_sources", "This server sent a web page instead of the episode.", "Try another server.")
	}
	if isPlaylist(head) {
		data, err := readPlaylist(body)
		if err != nil {
			return model.Err("offline", "This server stopped answering.", "Try another server.")
		}
		f := &fetched{data, resp.Request.URL}
		if bytes.Contains(data, []byte("#EXT-X-ENDLIST")) {
			s.mu.Lock()
			s.servers[t.server].cached[t.url] = f
			s.mu.Unlock()
		}
		writePlaylist(w, rewrite(data, f.base, s.link(t.server)))
		return nil
	}

	h.Set("Content-Type", kindOf(head, !s.servers[t.server].hls))
	h.Set("Cache-Control", "private, max-age=3600")
	if resp.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	for _, k := range []string{"Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	buf := s.relay.bufs.Get().(*[]byte)
	defer s.relay.bufs.Put(buf)
	// The wrappers hide ReadFrom and WriteTo, which would bring their own buffers.
	_, err = io.CopyBuffer(struct{ io.Writer }{w}, struct{ io.Reader }{body}, *buf)
	if err != nil && req.Method != http.MethodHead && req.Context().Err() == nil {
		panic(http.ErrAbortHandler) // the upstream broke off, and a clean end would pass the part off as the whole
	}
	return nil
}

// kindOf names the content by its first bytes. Upstream labels are often wrong on purpose.
func kindOf(b []byte, file bool) string {
	if len(b) > 8 {
		switch string(b[4:8]) {
		case "ftyp", "styp", "moof", "sidx", "moov":
			return "video/mp4"
		}
	}
	switch {
	case file:
		return "video/mp4"
	case len(b) > 188 && b[0] == 0x47 && b[188] == 0x47, len(b) > 0 && len(b) <= 188 && b[0] == 0x47:
		return "video/mp2t"
	case bytes.HasPrefix(b, []byte("ID3")), len(b) > 2 && b[0] == 0xff && b[1]&0xf0 == 0xf0:
		return "audio/aac"
	case bytes.HasPrefix(b, []byte("WEBVTT")):
		return "text/vtt"
	}
	return "application/octet-stream"
}
