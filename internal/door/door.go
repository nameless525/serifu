// Package door lets phones in: which ones, how they get in, how they find this computer, and the listener
// they come through. What they may do once they are in is up to the server. docs/SPEC.md, section 18.
package door

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
)

const (
	UsualPort = 4650
	// File is where the phones are kept, in the library.
	File = "phones.json"

	watchFor  = 3 * time.Minute // a phone that asked for video this recently is watching
	seenEvery = 60              // seconds
)

type Config struct {
	Dir     string                          // of the library
	Host    string                          // the only address to listen on, "" for all
	Port    int                             // 0 means the one from last time, or else the usual one, or else any. Less than that: any from the start
	Names   func() (local, computer string) // what this computer is called, nil to ask the system
	Awake   func() (release func())         // nil for host.KeepAwake
	Changed func(in string)                 // hears of every change. in is the name of a phone that has just been let in, or ""
}

// phone is one that was let in.
type phone struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Token string          `json:"token"` // only its SHA-256
	Added int64           `json:"added"`
	Seen  int64           `json:"seen"`
	Own   json.RawMessage `json:"own,omitempty"` // the settings it doesn't share

	ctx     context.Context // until it is removed
	end     context.CancelFunc
	watched time.Time
}

type file struct {
	On     bool     `json:"on"`
	Port   int      `json:"port,omitempty"`
	Phones []*phone `json:"phones"`
}

type Door struct {
	Config

	mu      sync.Mutex
	file    file
	base    context.Context // nil until Start
	handler http.Handler
	hs      *http.Server // nil while closed
	ln      net.Listener
	port    int // of hs
	problem string
	pair    *pair
	release func() // while the computer is held awake
	calm    *time.Timer

	about about // this computer
}

// Open reads who was let in before. Nothing listens until Start.
func Open(c Config) *Door {
	d := &Door{Config: c}
	path := filepath.Join(c.Dir, File)
	if err := fsx.ReadJSON(path, &d.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("set aside an unreadable file", "file", path, "err", err)
		_ = os.Rename(path, path+".bad")
		d.file = file{}
	}
	if d.file.Port < 0 || d.file.Port > 65535 {
		d.file.Port = 0
	}
	seen := map[string]bool{"": true}
	d.file.Phones = slices.DeleteFunc(d.file.Phones, func(p *phone) bool {
		if p == nil || len(p.Token) != 2*sha256.Size || seen[p.ID] {
			return true
		}
		seen[p.ID] = true
		p.ctx, p.end = context.WithCancel(context.Background())
		return false
	})
	return d
}

// save writes everything down. The caller holds the lock.
func (d *Door) save() {
	data, err := json.Marshal(d.file)
	if err == nil {
		err = fsx.WriteAtomic(filepath.Join(d.Dir, File), data, 0o600)
	}
	if err != nil {
		slog.Error("could not save", "file", File, "err", err)
	}
}

// ---- open and closed

// Start opens the door if it was open last time. h answers whoever comes through it, until ctx ends.
func (d *Door) Start(ctx context.Context, h http.Handler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.base, d.handler = ctx, h
	d.open()
}

// Set turns it on or off. Off ends every connection there is.
func (d *Door) Set(on bool) {
	d.mu.Lock()
	if d.file.On != on {
		d.file.On = on
		d.save()
	}
	if on {
		d.open()
	} else {
		d.close()
	}
	d.mu.Unlock()
	d.tell("")
}

// open listens, unless it does already. The caller holds the lock.
func (d *Door) open() {
	if d.hs != nil || !d.file.On || d.base == nil || d.base.Err() != nil {
		return
	}
	ports := []int{d.Port}
	if d.Port <= 0 {
		ports = []int{d.file.Port, 0}
		if d.file.Port == 0 && d.Port == 0 {
			ports[0] = UsualPort
		}
	}
	var ln net.Listener
	var err error
	for _, p := range ports {
		if ln, err = net.Listen("tcp4", net.JoinHostPort(cmp.Or(d.Host, "0.0.0.0"), strconv.Itoa(p))); err == nil {
			break
		}
	}
	if err != nil {
		slog.Warn("not open for phones", "err", err)
		d.problem = "This computer doesn't let Serifu open a way in for phones."
		if d.Port > 0 {
			d.problem = "Port " + strconv.Itoa(d.Port) + " is taken by another program."
		}
		return
	}
	d.problem, d.port = "", ln.Addr().(*net.TCPAddr).Port
	// Phones that are in know the old number. It may only have been taken for once.
	if len(d.file.Phones) == 0 && d.file.Port != d.port {
		d.file.Port = d.port
		d.save()
	}
	base := d.base
	hs := &http.Server{Handler: d.handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		DisableGeneralOptionsHandler: true, // it answers before we have looked at who asks
		BaseContext:                  func(net.Listener) context.Context { return base },
		ConnContext:                  func(ctx context.Context, c net.Conn) context.Context { return context.WithValue(ctx, connKey{}, c) }}
	d.hs, d.ln = hs, ln
	go func() {
		err := hs.Serve(&private{Listener: ln, from: map[netip.Addr]int{}})
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		slog.Warn("no longer open for phones", "err", err)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.hs == hs {
			d.close()
			time.AfterFunc(time.Second, func() { d.mu.Lock(); defer d.mu.Unlock(); d.open() })
		}
	}()
}

// close ends the listener and all that came through it. The caller holds the lock.
func (d *Door) close() {
	if d.hs != nil {
		_ = d.hs.Close()
		_ = d.ln.Close() // hs doesn't know it yet if this comes right after open, and the port has to be free
		d.hs, d.ln = nil, nil
	}
	d.pair, d.problem = nil, ""
	for _, p := range d.file.Phones {
		p.watched = time.Time{}
	}
	d.rest()
}

// Stop is for the end of Serifu. What is under way may finish until ctx ends.
func (d *Door) Stop(ctx context.Context) {
	d.mu.Lock()
	hs := d.hs
	d.mu.Unlock()
	if hs != nil {
		_ = hs.Shutdown(ctx)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.close()
	d.base = nil
}

// Phones is what the page of this computer shows. Nobody here knows which pages are open.
func (d *Door) Phones() model.Phones {
	d.mu.Lock()
	d.open() // in case it couldn't before
	v := model.Phones{On: d.file.On, Ways: []model.PhoneWay{}, Phones: []model.Phone{}, Problem: d.problem}
	for _, p := range d.file.Phones {
		v.Phones = append(v.Phones, model.Phone{ID: p.ID, Name: p.Name, Added: p.Added, Seen: p.Seen})
	}
	port := 0
	if d.hs != nil {
		port = d.port
	}
	d.mu.Unlock()
	if port > 0 {
		v.Ways = append(v.Ways, d.ways(port)...)
	}
	return v
}

func (d *Door) tell(in string) {
	if d.Changed != nil {
		d.Changed(in)
	}
}

// ---- who is in

// Guest is a phone that has shown its token.
type Guest struct {
	ID, Name string
	Token    string
	ctx      context.Context
}

type (
	connKey  struct{}
	guestKey struct{}
)

// From is the phone that a request comes from, nil when it comes from this computer's own page.
func From(ctx context.Context) *Guest { g, _ := ctx.Value(guestKey{}).(*Guest); return g }

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// know finds the phone with this token. Comparing hashes tells nobody anything about a token, however long
// it takes. The caller holds the lock.
func (d *Door) know(token string) *phone {
	if token == "" {
		return nil
	}
	h := hash(token)
	for _, p := range d.file.Phones {
		if p.Token == h {
			return p
		}
	}
	return nil
}

func (d *Door) byID(id string) *phone {
	for _, p := range d.file.Phones {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Know returns the phone with this token, or nil.
func (d *Door) Know(token string) *Guest {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.know(token)
	if p == nil {
		return nil
	}
	if now := time.Now().Unix(); now-p.Seen >= seenEvery || now < p.Seen {
		p.Seen = now
		d.save()
	}
	return &Guest{ID: p.ID, Name: p.Name, Token: token, ctx: p.ctx}
}

// Hold marks a request as this phone's. When the phone is removed the request ends at once, with its
// connection, whatever it is waiting for. done has to be called.
func (g *Guest) Hold(r *http.Request) (_ *http.Request, done func()) {
	ctx, cancel := context.WithCancel(context.WithValue(r.Context(), guestKey{}, g))
	stop := context.AfterFunc(g.ctx, func() {
		cancel()
		if c, ok := ctx.Value(connKey{}).(net.Conn); ok {
			c.Close()
		}
	})
	return r.WithContext(ctx), func() { stop(); cancel() }
}

// Remove forgets a phone. Its token is worth nothing from now on.
func (d *Door) Remove(id string) {
	d.mu.Lock()
	p := d.byID(id)
	if p != nil {
		p.end()
		d.file.Phones = slices.DeleteFunc(d.file.Phones, func(x *phone) bool { return x == p })
		d.save()
		d.rest()
	}
	d.mu.Unlock()
	if p != nil {
		d.tell("")
	}
}

// Own is what a phone has set for itself, nil when that is nothing.
func (d *Door) Own(id string) json.RawMessage {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.byID(id); p != nil {
		return p.Own
	}
	return nil
}

// SetOwn changes that.
func (d *Door) SetOwn(id string, change func(json.RawMessage) (json.RawMessage, error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.byID(id)
	if p == nil {
		return nil
	}
	own, err := change(p.Own)
	if err != nil {
		return err
	}
	if !slices.Equal(own, p.Own) {
		p.Own = own
		d.save()
	}
	return nil
}

// ---- getting in

const (
	pairFor   = 10 * time.Minute
	pairTries = 10
)

// pair is the way in for one phone: the secret in the QR code, or the digits.
type pair struct {
	secret, code string
	until        time.Time
	left         int // wrong digits that still may come
}

// Code makes a new way in, and ends the one before. way is a kind of model.PhoneWay, "" for the best.
func (d *Door) Code(way string) (v model.PhoneCode, err error) {
	ways := d.Phones().Ways
	i := slices.IndexFunc(ways, func(w model.PhoneWay) bool { return way == "" || w.Kind == way })
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case !d.file.On:
		return v, model.BadRequest("Turn it on first, so that phones can get in.")
	case d.hs == nil:
		return v, model.Err("unknown", cmp.Or(d.problem, "Phones can't get in right now."), "")
	case i < 0 && len(ways) > 0:
		return v, model.BadRequest("There is no such way to this computer.")
	case i < 0:
		return v, model.Err("offline", "This computer isn't in a network.", "Connect it to the one that your phone is in.")
	}
	d.pair = &pair{secret: rand.Text(), code: digits(), until: time.Now().Add(pairFor), left: pairTries}
	v = model.PhoneCode{URL: ways[i].URL + "/pair#" + d.pair.secret, Code: d.pair.code, Until: d.pair.until.Unix()}
	v.QR, err = encode(v.URL)
	return v, err
}

var (
	errWrong = model.Err("bad_request", "That code isn't right.", "Look at the six digits on your computer again.")
	errOver  = model.Err("bad_request", "That code doesn't work any more.", "Make a new one on your computer, in Settings under Your phone.")
)

// Pair lets in a phone that knows the secret or the digits, and returns its token. A phone that is in
// already, by the token it has, stays the same phone.
func (d *Door) Pair(secret, code, name, token string) (string, error) {
	d.mu.Lock()
	in, err := d.admit(secret, code, name, &token)
	d.mu.Unlock()
	if err != nil {
		return "", err
	}
	d.tell(in)
	return token, nil
}

// admit does the work of Pair and returns the phone's name. The caller holds the lock.
func (d *Door) admit(secret, code, name string, token *string) (string, error) {
	p := d.pair
	if p == nil || !d.file.On || !time.Now().Before(p.until) {
		d.pair = nil
		return "", errOver
	}
	// Nobody guesses the secret, so only wrong digits count, and they only end the digits. Or anybody in the
	// network could keep a phone out that has the QR code in front of it.
	if code = strings.Join(strings.Fields(code), ""); !same(secret, p.secret) {
		if code != "" && p.left == 0 {
			return "", errOver
		}
		if !same(code, p.code) {
			if code != "" {
				if p.left--; p.left == 0 {
					return "", errOver
				}
			}
			return "", errWrong
		}
	}
	d.pair = nil
	now := time.Now().Unix()
	x := d.know(*token)
	if x == nil {
		b := make([]byte, 32)
		rand.Read(b) // never fails
		*token = base64.RawURLEncoding.EncodeToString(b)
		x = &phone{ID: strings.ToLower(rand.Text()[:12]), Name: d.free(name), Token: hash(*token), Added: now}
		x.ctx, x.end = context.WithCancel(context.Background())
		d.file.Phones = append(d.file.Phones, x)
	}
	x.Seen = now
	if d.hs != nil {
		d.file.Port = d.port // the one that this phone will come back to
	}
	d.save()
	return x.Name, nil
}

// free makes a name that no phone has yet.
func (d *Door) free(name string) string {
	taken := func(s string) bool {
		return slices.ContainsFunc(d.file.Phones, func(p *phone) bool { return p.Name == s })
	}
	out := name
	for n := 2; taken(out); n++ {
		out = name + " " + strconv.Itoa(n)
	}
	return out
}

// ---- watching

// Watch says that a phone is being sent video right now.
func (d *Door) Watch(g *Guest) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.byID(g.ID)
	if p == nil || d.hs == nil {
		return
	}
	p.watched = time.Now()
	if d.release == nil {
		awake := d.Awake
		if awake == nil {
			awake = host.KeepAwake
		}
		d.release = awake()
		d.calm = time.AfterFunc(watchFor, func() { d.mu.Lock(); defer d.mu.Unlock(); d.rest() })
	}
}

// Watching is the names of the phones that are.
func (d *Door) Watching() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	names, _ := d.watching()
	return names
}

func (d *Door) watching() (names []string, left time.Duration) {
	names = []string{}
	for _, p := range d.file.Phones {
		if l := watchFor - time.Now().Sub(p.watched); l > 0 {
			names, left = append(names, p.Name), max(left, l)
		}
	}
	return
}

// rest lets the computer sleep again, once nobody watches. The caller holds the lock.
func (d *Door) rest() {
	if d.release == nil {
		return
	}
	if _, left := d.watching(); left > 0 {
		d.calm.Reset(left)
		return
	}
	d.calm.Stop()
	d.release()
	d.release = nil
}
