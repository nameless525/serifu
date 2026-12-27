package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/downloads"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/relay"
	"serifu/internal/store"
	"serifu/internal/subs"
)

const (
	keepLinks  = 30 * time.Minute
	soonAfter  = 2 * time.Minute
	raceGrace  = 50 * time.Millisecond  // the first to answer is the best to start with, so there is little to wait for
	calmGrace  = 400 * time.Millisecond // while nobody is waiting, the others may as well be measured
	subsLimit  = 8 * time.Second
	maxSubFile = 6 << 20
	maxSubs    = 6
)

// flight is one episode being looked for. Everyone who wants that episode waits on the same one.
type flight struct {
	done    chan struct{}
	fresh   bool        // nothing kept from earlier is used
	urgent  atomic.Bool // a person is waiting
	waiters int         // under Server.mu
	cancel  context.CancelFunc
	p       *played
	err     error
}

// played is an episode that has been found and is ready to stream.
type played struct {
	sid    string
	req    model.PlayRequest
	file   *downloads.Job // a finished download. sess and res are then nil
	sess   *relay.Session
	res    *anicli.Result
	at     time.Time
	tookMs int64

	raced   chan struct{} // closed when the servers have been tried
	trackMu sync.Mutex
	track   *model.CueTrack
}

// resolve finds an episode, on this computer or in memory when it can. cached is true when nothing
// had to run.
func (s *Server) resolve(ctx context.Context, req model.PlayRequest, urgent bool) (p *played, cached bool, err error) {
	if !req.Fresh {
		if p = s.local(req); p != nil {
			return p, true, nil
		}
	}
	for range 3 {
		p, cached, err = s.join(ctx, req, urgent)
		// A prefetch may be killed in the moment a person asks for it. Then it is simply asked again.
		if !urgent || !errors.Is(err, context.Canceled) || ctx.Err() != nil {
			break
		}
	}
	return p, cached, err
}

func (s *Server) join(ctx context.Context, req model.PlayRequest, urgent bool) (p *played, cached bool, err error) {
	fresh, plain := req.Fresh, false
	req.Fresh = false
	s.mu.Lock()
	if old := s.played[req]; old != nil && old.file == nil {
		// Asked again so soon, a quick answer has looked good and then not played.
		plain = fresh && old.res.Quick && time.Since(old.at) < soonAfter
		if !fresh && time.Since(old.at) < keepLinks && s.Relay.Session(old.sess.ID) != nil {
			s.mu.Unlock()
			return old, true, nil
		}
		delete(s.played, req) // its relay session lives on for whoever is still watching it
	}
	f := s.flights[req]
	if f == nil || fresh && !f.fresh { // whoever waits for the one under way still gets it
		f = s.launch(req, urgent, fresh, plain)
	}
	if urgent {
		f.waiters++
		f.urgent.Store(true)
	}
	s.mu.Unlock()

	select {
	case <-f.done:
		p, err = f.p, f.err
	case <-ctx.Done():
		err = ctx.Err()
	}
	if urgent {
		s.mu.Lock()
		if f.waiters--; f.waiters == 0 {
			f.urgent.Store(false) // nobody is waiting any more, so it may be pushed aside
		}
		s.mu.Unlock()
	}
	return p, false, err
}

// launch starts looking. The caller holds s.mu.
func (s *Server) launch(req model.PlayRequest, urgent, fresh, plain bool) *flight {
	for other, f := range s.flights {
		if other != req && !f.urgent.Load() {
			f.cancel() // a newer guess beats an older one
			delete(s.flights, other)
		}
	}
	ctx, cancel := context.WithCancel(s.base)
	f := &flight{done: make(chan struct{}), cancel: cancel, fresh: fresh}
	f.urgent.Store(urgent)
	if s.closed {
		cancel()
		f.err = context.Canceled
		close(f.done)
		return f
	}
	s.flights[req] = f
	s.running.Go(func() {
		defer cancel()
		began := time.Now()
		s.toAll(resolveEvent{"resolve", req.ID, req.Ep, req.Mode, "running", 0})
		p, err := s.find(ctx, req, anicli.Query{Urgent: &f.urgent, Fresh: fresh, Plain: plain})
		state, ms := "ready", time.Since(began).Milliseconds()
		if err != nil {
			state = "failed"
		} else {
			p.tookMs = ms
		}
		f.p, f.err = p, err
		s.mu.Lock()
		if s.flights[req] == f {
			delete(s.flights, req)
		}
		if err == nil {
			s.keep(req, p)
		}
		s.mu.Unlock()
		close(f.done)
		s.toAll(resolveEvent{"resolve", req.ID, req.Ep, req.Mode, state, ms})
	})
	return f
}

func (s *Server) keep(req model.PlayRequest, p *played) {
	for k, o := range s.played {
		if time.Since(o.at) > keepLinks {
			delete(s.played, k)
		}
	}
	s.played[req] = p
}

func (s *Server) find(ctx context.Context, req model.PlayRequest, q anicli.Query) (_ *played, err error) {
	show, err := s.show(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	var p *played
	began, found := time.Now(), time.Duration(0)
	defer func() { // so that somebody's log can tell what was slow
		all := time.Since(began)
		if found == 0 {
			found = all
		}
		slog.Info("looked for an episode", "id", req.ID, "ep", req.Ep, "mode", req.Mode, "ani-cli", found.Round(time.Millisecond), "servers", (all - found).Round(time.Millisecond), "err", err)
	}()
	ahead := s.Relay.Ahead()
	q.Spotted = ahead.Spot
	q.ID, q.Names, q.Ep, q.Mode, q.Over = req.ID, show.AllNames(), req.Ep, req.Mode, show.Status == "FINISHED"
	q.Plays = func(res *anicli.Result) bool {
		found = time.Since(began)
		if p != nil {
			s.Relay.Close(p.sess.ID)
		}
		p = s.open(ctx, req, res, ahead, q.Urgent.Load())
		return p.sess.Plays()
	}
	res, err := s.Finder.Find(ctx, q)
	if res != nil && len(res.Eps) > 0 { // worth keeping even when the episode itself was not there
		if s.Store.LearnEps(req.ID, req.Mode, res.Eps) {
			s.toAll(hasEvent{"has", req.ID, req.Mode, res.Eps})
		}
	}
	if err == nil && len(res.Links) == 0 {
		err = anicli.ErrNoSources
	}
	if err == nil && (p == nil || p.res != res) {
		q.Plays(res)
	}
	if err == nil && p.sess.Dead() {
		err = model.Err("no_sources", "Every server ani-cli found refused to play.", "Try again in a while, or switch between sub and dub.")
	}
	if err != nil {
		ahead.Stop()
		if p != nil {
			s.Relay.Close(p.sess.ID)
		}
		return nil, err
	}
	return p, nil
}

// open tries the servers, and reads the subtitles in the meantime.
func (s *Server) open(ctx context.Context, req model.PlayRequest, res *anicli.Result, ahead *relay.Ahead, urgent bool) *played {
	p := &played{req: req, sess: s.Relay.Open(res.Agent, res.Links, ahead), res: res, at: time.Now(), raced: make(chan struct{})}
	p.sid = p.sess.ID
	go s.cueTrack(p)
	grace := calmGrace
	if urgent {
		grace = raceGrace
	}
	p.sess.Race(ctx, grace)
	close(p.raced)
	return p
}

// cueTrack reads the subtitles once per session. It returns nil when there are none to read, and
// tries again next time, since a server that hiccups once usually recovers.
func (s *Server) cueTrack(p *played) *model.CueTrack {
	p.trackMu.Lock()
	defer p.trackMu.Unlock()
	if p.track == nil {
		p.track = s.readTrack(p)
	}
	return p.track
}

func (s *Server) readTrack(p *played) *model.CueTrack {
	if p.file != nil {
		return s.fileTrack(p.file)
	}
	k := subs.Key{ID: p.req.ID, Ep: p.req.Ep}
	if p.res.Track != nil {
		<-p.raced
		s.Subs.Save(k, p.req.Mode, *p.res.Track, p.sess.Length())
		return p.res.Track
	}
	ctx, cancel := context.WithTimeout(s.base, subsLimit)
	defer cancel()
	files := map[string]chan *model.CueTrack{}
	all := p.sess.Subs()
	for _, u := range all[:min(len(all), maxSubs)] { // at once: one that does not answer must not hold up the others
		c := make(chan *model.CueTrack, 1)
		files[u] = c
		go func() {
			data, err := p.sess.Text(ctx, u, maxSubFile)
			if t, perr := subs.Parse(data); err == nil && perr == nil && len(t.Cues)+len(t.Signs) > 0 {
				c <- &t
			}
			close(c)
		}()
	}
	<-p.raced // now it is known which servers are any good, and how long the episode is
	for _, u := range p.sess.Subs() {
		c, asked := files[u]
		if !asked {
			continue
		}
		if t := <-c; t != nil {
			if p.sess.Plays() {
				s.Subs.Save(k, p.req.Mode, *t, p.sess.Length())
				go s.markSkips(p.req.ID, p.req.Ep, p.sess.Length())
			}
			return t
		}
	}
	if t, ok := s.Subs.Track(k, p.req.Mode); ok { // read on an earlier day
		return &t
	}
	return nil
}

// markSkips puts the opening and ending on the ribbon, asking AniSkip if need be.
func (s *Server) markSkips(id int, ep string, length float64) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	show, err := s.show(ctx, id)
	if err != nil {
		return
	}
	if k, err := s.Meta.Skips(ctx, show.MalID, ep, length); err == nil {
		s.Subs.Mark(subs.Key{ID: id, Ep: ep}, k)
	}
}

func (s *Server) readPlay(r *http.Request) (model.PlayRequest, error) {
	var req model.PlayRequest
	if err := read(r, 4096, &req); err != nil {
		return req, err
	}
	if req.Mode == "" {
		req.Mode = s.settings(r).Mode
	}
	if !req.Mode.Valid() {
		return req, model.BadRequest("Mode is sub or dub.")
	}
	return req, s.checkEp(req.ID, req.Ep)
}

func (s *Server) postPlay(w http.ResponseWriter, r *http.Request) error {
	began := time.Now()
	req, err := s.readPlay(r)
	if err != nil {
		return err
	}
	s.fetchInfo(req.ID)
	p, cached, err := s.resolve(r.Context(), req, true)
	if err != nil {
		return err
	}
	show, err := s.showFor(r.Context(), p)
	if err != nil {
		return err
	}
	out := model.Session{SID: p.sid, ID: req.ID, Ep: req.Ep, Mode: req.Mode, Title: show.Title, Color: show.Color,
		Servers: p.servers(), TookMs: time.Since(began).Milliseconds(), Cached: cached}
	if p.file != nil && guest(r) != nil {
		out.Servers[0].Label = "Your computer"
	}

	eps := s.episodes(show, s.Meta.PeekEpisodes(req.ID))
	order := s.order(p, eps)
	if i := slices.Index(order, req.Ep); i >= 0 {
		if i > 0 {
			out.Prev = order[i-1]
		}
		if i+1 < len(order) {
			out.Next = order[i+1]
		}
	}
	for i := range eps {
		switch eps[i].N {
		case req.Ep:
			out.EpTitle, out.Still = eps[i].Title, eps[i].Still
		case out.Next:
			out.NextInfo = &eps[i]
		}
	}
	if s.Store.Settings().HideSpoilers && !s.finished(req.ID, req.Ep) {
		out.Still = ""
	}
	if out.Still == "" {
		out.Still = show.Banner
	}
	if s.hasCues(p) {
		out.Cues = "/api/cues/" + p.sid
	}
	if t, ok := s.Store.Title(req.ID); ok {
		if e := t.Eps[req.Ep]; e != nil && e.Pos > 10 && !store.Finished(e.Pos, e.Dur, s.skips(show, req.Ep)) {
			out.ResumeAt = e.Pos
		}
	}
	return reply(w, out)
}

func (s *Server) postPrefetch(w http.ResponseWriter, r *http.Request) error {
	req, err := s.readPlay(r)
	if err != nil {
		return err
	}
	if s.Store.Settings().Prefetch && s.Doctor.Last().Ready {
		s.prefetch(req)
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (s *Server) prefetch(req model.PlayRequest) {
	req.Fresh = false
	if s.isHere(req) {
		return
	}
	go s.resolve(context.Background(), req, false)
	s.fetchInfo(req.ID)
}

// prefetchResumes finds what the person is most likely to play first: the show at the top of the home
// page and then, if ani-cli has found it before and one request will do, the next. Any newer guess ends it.
func (s *Server) prefetchResumes(ctx context.Context) {
	for n, r := range s.resumes(2) {
		if s.isHere(model.PlayRequest{ID: r.Card.ID, Ep: r.Ep, Mode: r.Mode}) {
			continue
		}
		if _, known := s.Store.Pick(r.Card.ID); n > 0 && !known {
			return
		}
		s.fetchInfo(r.Card.ID)
		if _, _, err := s.resolve(ctx, model.PlayRequest{ID: r.Card.ID, Ep: r.Ep, Mode: r.Mode}, false); errors.Is(err, context.Canceled) {
			return
		}
	}
}

// fetchInfo gets episode titles and stills on their way. They arrive long before ani-cli answers.
func (s *Server) fetchInfo(id int) {
	go func() {
		ctx, cancel := context.WithTimeout(s.base, 5*time.Second)
		defer cancel()
		s.Meta.Episodes(ctx, id, s.infoAge(id))
	}()
}

func (s *Server) getCues(w http.ResponseWriter, r *http.Request) error {
	sid := r.PathValue("sid")
	var p *played
	s.mu.Lock()
	for _, x := range s.played {
		if x.sid == sid {
			p = x
		}
	}
	s.mu.Unlock()
	if p == nil {
		return model.Err("expired", "This stream has expired.", "Start the episode again.")
	}
	t := s.cueTrack(p)
	if t == nil {
		return model.Err("not_found", "These subtitles can't be read.", "Another server may have its own.")
	}
	return reply(w, t)
}

func (s *Server) postExternal(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		model.PlayRequest
		Player string  `json:"player"`
		Pos    float64 `json:"pos"`
	}
	if err := read(r, 4096, &req); err != nil {
		return err
	}
	if req.Mode == "" {
		req.Mode = s.Store.Settings().Mode
	}
	if !req.Mode.Valid() {
		return model.BadRequest("Mode is sub or dub.")
	}
	if err := s.checkEp(req.ID, req.Ep); err != nil {
		return err
	}
	p, _, err := s.resolve(r.Context(), req.PlayRequest, true)
	if err != nil {
		return err
	}
	show, err := s.showFor(r.Context(), p)
	if err != nil {
		return err
	}
	link, ok := p.best(s.settings(r).Quality)
	if !ok {
		return anicli.ErrNoSources
	}
	var saved time.Time
	err = s.Players.Play(External{
		Player: req.Player, Link: link, Title: show.Title.Main + " Episode " + req.Ep, Pos: max(req.Pos, 0),
		Report: func(state string, pos, dur float64) {
			s.events.send(externalEvent{"external", req.ID, req.Ep, req.Player, state, pos, dur}, nil) // it plays here, not on a phone
			if dur > 0 && pos > 0 && (state != "playing" || time.Since(saved) > 10*time.Second) {
				saved = time.Now()
				s.progress(show, model.ProgressReport{ID: req.ID, Ep: req.Ep, Pos: pos, Dur: dur, Mode: req.Mode})
				if state == "closed" {
					s.libraryChanged()
				}
			}
		},
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// info finds one episode's details among those cached.
func info(infos []meta.EpInfo, ep string) meta.EpInfo {
	for _, i := range infos {
		if i.N == ep {
			return i
		}
	}
	return meta.EpInfo{}
}
