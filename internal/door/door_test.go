package door

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
)

func TestMain(m *testing.M) {
	hosttest.Main()
	os.Exit(m.Run())
}

func names() (string, string) { return "tea-kettle", "The Tea Kettle" }

// config never listens anywhere but on this computer.
func config(dir string) Config {
	return Config{Dir: dir, Host: "127.0.0.1", Port: -1, Names: names, Awake: func() func() { return func() {} }}
}

// started is an open door with somebody behind it who says which phone came, or nobody.
func started(t *testing.T, dir string) *Door {
	t.Helper()
	d := Open(config(dir))
	d.Start(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }))
	d.Set(true)
	t.Cleanup(func() { d.Stop(context.Background()) })
	return d
}

func code(t *testing.T, d *Door) (secret, digits string) {
	t.Helper()
	c, err := d.Code("")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Code) != 6 || len(c.QR) < 21 || c.Until <= time.Now().Unix() {
		t.Fatalf("%+v", c)
	}
	_, secret, _ = strings.Cut(c.URL, "/pair#")
	return secret, c.Code
}

func let(t *testing.T, d *Door, name string) *Guest {
	t.Helper()
	secret, _ := code(t, d)
	token, err := d.Pair(secret, "", name, "")
	if err != nil {
		t.Fatal(err)
	}
	return d.Know(token)
}

func answers(d *Door) bool {
	ways := d.Phones().Ways
	if len(ways) == 0 {
		return false
	}
	c := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, err := c.Get(ways[0].URL)
	if err != nil {
		return false
	}
	r.Body.Close()
	return true
}

func TestOnAndOff(t *testing.T) {
	dir := t.TempDir()
	d := Open(config(dir))
	d.Start(t.Context(), http.NotFoundHandler())
	if v := d.Phones(); v.On || len(v.Ways) != 0 || v.Ways == nil || v.Phones == nil || v.Problem != "" {
		t.Errorf("before anybody has turned it on: %+v", v)
	}
	if _, err := d.Code(""); err == nil {
		t.Error("a code for a closed door")
	}
	var news []string
	d.Changed = func(in string) { news = append(news, in) }
	d.Set(true)
	if !answers(d) {
		t.Fatalf("%+v", d.Phones())
	}
	at := d.Phones().Ways[0].URL
	let(t, d, "iPhone")
	if !slices.Equal(news, []string{"", "iPhone"}) {
		t.Errorf("%q", news)
	}
	d.Set(false)
	if c, err := net.Dial("tcp4", strings.TrimPrefix(at, "http://")); err == nil {
		c.Close()
		t.Error("still listening")
	}
	if v := d.Phones(); len(v.Phones) != 1 {
		t.Error("turning it off forgot the phones")
	}
	d.Set(true)
	if got := d.Phones().Ways; len(got) != 1 || got[0].URL != at {
		t.Errorf("%v, and was %s", got, at)
	}
	d.Stop(context.Background())
	d.Set(true)
	if answers(d) {
		t.Error("open after the end")
	}

	// The next time it opens by itself, at the same port, with the same phones.
	d = Open(config(dir))
	d.Start(t.Context(), http.NotFoundHandler())
	defer d.Stop(context.Background())
	if v := d.Phones(); !answers(d) || v.Ways[0].URL != at || len(v.Phones) != 1 {
		t.Errorf("%+v", v)
	}
}

// The number is on the Home Screen of the phones that are in, so one bad day must not change it.
func TestATakenPort(t *testing.T) {
	dir := t.TempDir()
	d := started(t, dir)
	was := d.port
	let(t, d, "iPhone")
	d.Stop(context.Background())
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(was)))
	if err != nil {
		t.Skip(err)
	}
	d = started(t, dir)
	if !answers(d) || d.port == was || d.file.Port != was {
		t.Errorf("at %d, and %d is remembered instead of %d", d.port, d.file.Port, was)
	}
	d.Stop(context.Background())
	c := config(dir)
	c.Port = was
	d = Open(c)
	d.Start(t.Context(), http.NotFoundHandler())
	if v := d.Phones(); !v.On || len(v.Ways) != 0 || !strings.Contains(v.Problem, strconv.Itoa(was)) {
		t.Errorf("%+v", v)
	}
	ln.Close()
	if v := d.Phones(); len(v.Ways) != 1 || v.Problem != "" {
		t.Errorf("it does not try again: %+v", v)
	}
	d.Stop(context.Background())
}

func TestGettingIn(t *testing.T) {
	d := started(t, t.TempDir())
	secret, digits := code(t, d)
	if len(secret) < 26 {
		t.Errorf("only %d letters", len(secret))
	}
	in := func(secret, digits string) (string, error) { return d.Pair(secret, digits, "iPhone", "") }
	for _, wrong := range [][2]string{{"", ""}, {"x", ""}, {digits, ""}, {"", secret}, {"", digits[:5]}} {
		if _, err := in(wrong[0], wrong[1]); err != errWrong {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	one, err := in(secret, "")
	if err != nil || d.Know(one) == nil {
		t.Fatal(err)
	}
	for _, again := range [][2]string{{secret, ""}, {"", digits}} {
		if _, err := in(again[0], again[1]); err != errOver {
			t.Errorf("used twice: %v", err)
		}
	}
	_, digits = code(t, d)
	two, err := in("", " "+digits[:3]+" "+digits[3:]+"\n")
	if err != nil || two == one {
		t.Fatal(two, err)
	}
	if g := d.Know(two); g.Name != "iPhone 2" {
		t.Error(g.Name)
	}
	// A new code ends the one before.
	old, _ := code(t, d)
	secret, _ = code(t, d)
	if _, err := in(old, ""); err != errWrong {
		t.Errorf("the old code: %v", err)
	}
	// A phone that is in already stays the same one.
	if token, err := d.Pair(secret, "", "iPad", one); err != nil || token != one || len(d.Phones().Phones) != 2 {
		t.Errorf("%v, %+v", err, d.Phones().Phones)
	}
	for _, no := range []string{"", "x", one + "x", hash(one)} {
		if d.Know(no) != nil {
			t.Errorf("%q is known", no)
		}
	}
}

// Ten wrong tries, and then the right digits are wrong too. The secret can't be guessed, so wrong ones don't
// count, and whoever has the QR code in front of them still gets in: nobody else can spoil that.
func TestGuessing(t *testing.T) {
	d := started(t, t.TempDir())
	secret, digits := code(t, d)
	wrong := "000000"
	if digits == wrong {
		wrong = "000001"
	}
	for i := range pairTries {
		for _, no := range []string{"guess", ""} {
			if _, err := d.Pair(no, "", "x", ""); err != errWrong {
				t.Errorf("a wrong secret: %v", err)
			}
		}
		_, err := d.Pair("guess", wrong, "x", "")
		if want := map[bool]error{true: errOver, false: errWrong}[i == pairTries-1]; err != want {
			t.Errorf("try %d: %v", i+1, err)
		}
	}
	for _, code := range []string{digits, wrong, digits} {
		if _, err := d.Pair("", code, "x", ""); err != errOver {
			t.Errorf("digits after that: %v", err)
		}
	}
	if n := len(d.Phones().Phones); n != 0 {
		t.Errorf("%d got in", n)
	}
	if _, err := d.Pair(secret, "", "x", ""); err != nil {
		t.Errorf("the right secret after that: %v", err)
	}
}

// One device can't take all connections, and all together can't take more than this computer has to give.
func TestTooManyConnections(t *testing.T) {
	open := func() net.Conn {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		far, err := net.Dial("tcp4", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { far.Close() })
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	l := &private{from: map[netip.Addr]int{}}
	one, two, here := netip.MustParseAddr("192.168.1.7"), netip.MustParseAddr("192.168.1.8"), netip.MustParseAddr("127.0.0.1")
	var first net.Conn
	for range maxFrom {
		c := l.count(open(), one)
		if c == nil {
			t.Fatal("too few")
		}
		first = c
	}
	if l.count(open(), one) != nil {
		t.Error("one device may have more than its share")
	}
	if _, ok := first.(io.ReaderFrom); !ok {
		t.Error("files are no longer sent by the system")
	}
	first.Close()
	first.Close() // counts once
	if l.count(open(), one) == nil || l.count(open(), one) != nil {
		t.Error("a closed one still counts, or counts twice")
	}
	if l.count(open(), two) == nil {
		t.Error("another device is kept out")
	}
	for l.all < maxConns {
		if l.count(open(), here) == nil {
			t.Fatal("tailscale serve has a limit of its own")
		}
	}
	if l.count(open(), two) != nil || l.count(open(), here) != nil {
		t.Error("there is no end")
	}
}

// nowhere listens to nothing.
type nowhere struct{ net.Listener }

func (nowhere) Close() error { return nil }

// apart is an open door without a network, for a clock of its own.
func apart(t *testing.T, awake func() func()) *Door {
	c := config(t.TempDir())
	c.Awake = awake
	d := Open(c)
	d.file.On, d.hs, d.ln, d.base, d.port = true, &http.Server{}, nowhere{}, t.Context(), 4650
	return d
}

func TestACodeRunsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := apart(t, nil)
		secret, _ := code(t, d)
		time.Sleep(pairFor - time.Second)
		if _, err := d.Pair(secret, "", "iPhone", ""); err != nil {
			t.Errorf("just in time: %v", err)
		}
		secret, digits := code(t, d)
		time.Sleep(pairFor)
		if _, err := d.Pair(secret, "", "iPhone", ""); err != errOver {
			t.Errorf("too late: %v", err)
		}
		if _, err := d.Pair("", digits, "iPhone", ""); err != errOver {
			t.Errorf("too late: %v", err)
		}
	})
}

func TestStayingAwake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var held, times atomic.Int32
		d := apart(t, func() func() { held.Add(1); times.Add(1); return func() { held.Add(-1) } })
		a, b := let(t, d, "iPhone"), let(t, d, "Pixel 8")
		is := func(what string, awake int32, names ...string) {
			t.Helper()
			synctest.Wait()
			if got := d.Watching(); held.Load() != awake || !slices.Equal(got, names) {
				t.Errorf("%s: held %d times for %q", what, held.Load(), got)
			}
		}
		is("nobody", 0)
		d.Watch(a)
		is("one", 1, "iPhone")
		time.Sleep(2 * time.Minute)
		d.Watch(b)
		is("two", 1, "iPhone", "Pixel 8")
		time.Sleep(90 * time.Second)
		is("the first has stopped", 1, "Pixel 8")
		time.Sleep(90 * time.Second)
		is("both have", 0)
		d.Watch(a)
		is("again", 1, "iPhone")
		d.Remove(a.ID)
		is("removed", 0)
		d.Watch(a)
		is("removed ones don't count", 0)
		d.Watch(b)
		d.Set(false)
		is("turned off", 0)
		d.Watch(b)
		is("while it is off", 0)
		if n := times.Load(); n != 3 {
			t.Errorf("held %d times", n)
		}
	})
}

func TestSeen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := apart(t, nil)
		g := let(t, d, "iPhone")
		file := filepath.Join(d.Dir, File)
		began := d.Phones().Phones[0].Seen
		os.Remove(file)
		for range 59 {
			time.Sleep(time.Second)
			d.Know(g.Token)
		}
		if _, err := os.Stat(file); err == nil || d.Phones().Phones[0].Seen != began {
			t.Error("written down more than once a minute")
		}
		time.Sleep(time.Second)
		d.Know(g.Token)
		if _, err := os.Stat(file); err != nil || d.Phones().Phones[0].Seen != began+60 {
			t.Error("not written down after a minute")
		}
	})
}

func TestWhatIsKept(t *testing.T) {
	dir := t.TempDir()
	d := started(t, dir)
	g := let(t, d, "iPhone")
	d.SetOwn(g.ID, func(json.RawMessage) (json.RawMessage, error) { return json.RawMessage(`{"speed":2}`), nil })
	data, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil || strings.Contains(string(data), g.Token) {
		t.Errorf("the token is in the file: %v", err)
	}
	if i, _ := os.Stat(filepath.Join(dir, File)); host.OS != "windows" && i.Mode().Perm()&0o077 != 0 {
		t.Errorf("everybody may read it: %v", i.Mode())
	}
	d.Stop(context.Background())
	d = started(t, dir)
	if again := d.Know(g.Token); again == nil || again.ID != g.ID || again.Name != "iPhone" || string(d.Own(g.ID)) != `{"speed":2}` {
		t.Errorf("%+v", again)
	}
}

func TestADamagedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, File)
	os.WriteFile(path, []byte(`{"on":true,"phones":[`), 0o600)
	if v := Open(config(dir)).Phones(); v.On || len(v.Phones) != 0 {
		t.Errorf("%+v", v)
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Error("not set aside")
	}
	// A phone without a token must not be let in by none, and the numbers have to be some.
	os.WriteFile(path, []byte(`{"port":99999999,"phones":[null,{"id":"a","name":"A","token":""},{"id":"b","token":"`+hash("")+`"},{"id":"b","token":"`+hash("x")+`"},{"token":"`+hash("y")+`"}]}`), 0o600)
	d := Open(config(dir))
	if d.Know("") != nil || d.Know("x") != nil || d.Know("y") != nil || len(d.Phones().Phones) != 1 || d.file.Port != 0 {
		t.Errorf("%+v", d.Phones())
	}
}

// A removed phone loses what it is in the middle of, even when nobody reads or writes there.
func TestRemovingEndsRequests(t *testing.T) {
	for _, off := range []bool{false, true} {
		d := Open(config(t.TempDir()))
		var token string
		began, ended := make(chan bool, 1), make(chan bool, 1)
		d.Start(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r, done := d.Know(token).Hold(r)
			defer done()
			if From(r.Context()).Name != "iPhone" {
				t.Error("it isn't said who it is")
			}
			began <- true
			for { // until it hangs, because the other side reads nothing
				if _, err := w.Write(make([]byte, 1<<20)); err != nil {
					break
				}
			}
			ended <- r.Context().Err() != nil
		}))
		d.Set(true)
		g := let(t, d, "iPhone")
		token = g.Token
		r, err := http.Get(d.Phones().Ways[0].URL)
		if err != nil {
			t.Fatal(err)
		}
		<-began
		time.Sleep(50 * time.Millisecond)
		if off {
			d.Set(false)
		} else {
			d.Remove(g.ID)
			if d.Know(token) != nil {
				t.Error("still known")
			}
		}
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Error("it goes on")
		}
		r.Body.Close()
		d.Stop(context.Background())
	}
}

// ---- who may ask

type madeUp struct {
	net.Conn
	from, to string
	hung     bool
}

func (c *madeUp) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.from))
}
func (c *madeUp) LocalAddr() net.Addr { return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.to)) }
func (c *madeUp) Close() error        { c.hung = true; return nil }

type madeUps struct {
	net.Listener
	conns []*madeUp
}

func (l *madeUps) Accept() (net.Conn, error) {
	if len(l.conns) == 0 {
		return nil, net.ErrClosed
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}

func TestOnlyFromNearBy(t *testing.T) {
	const here = "192.168.1.5:4650"
	for from, ok := range map[string]bool{
		"10.1.2.3:1": true, "172.16.0.1:1": true, "172.31.255.255:1": true, "192.168.1.9:1": true, "169.254.3.4:1": true, "100.64.0.1:1": true, "100.127.255.255:1": true,
		"127.0.0.1:1": true, "[::ffff:192.168.1.9]:1": true,
		"8.8.8.8:1": false, "172.15.255.255:1": false, "172.32.0.0:1": false, "192.169.0.1:1": false, "100.63.255.255:1": false, "100.128.0.0:1": false, "11.0.0.1:1": false,
		"0.0.0.0:1": false, "[2001:db8::1]:1": false, "[::ffff:8.8.8.8]:1": false,
	} {
		c := &madeUp{from: from, to: here}
		got, _ := (&private{Listener: &madeUps{conns: []*madeUp{c}}}).Accept()
		if (got != nil) != ok || c.hung == ok {
			t.Errorf("%s: taken %v, hung up on %v", from, got != nil, c.hung)
		}
	}
	// This computer by its own public address, and nobody else by that.
	own, other := &madeUp{from: "198.51.100.7:1", to: "198.51.100.7:4650"}, &madeUp{from: "198.51.100.8:1", to: "198.51.100.7:4650"}
	l := &private{Listener: &madeUps{conns: []*madeUp{other, own}}}
	if c, _ := l.Accept(); c != own || !other.hung {
		t.Errorf("%v", c)
	}
}

// ask makes a request the way it arrives.
func ask(from, to, host string, head ...string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr, r.Host = from, host
	for i := 0; i+1 < len(head); i += 2 {
		r.Header.Add(head[i], head[i+1])
	}
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(to)))))
}

const (
	phoneAt = "192.168.1.9:50000"
	here    = "192.168.1.5:4650"
	loop    = "127.0.0.1:4650"
	proxy   = "127.0.0.1:50000"
)

func TestNamed(t *testing.T) {
	d := Open(config(t.TempDir()))
	for _, c := range []struct {
		from, to, host string
		ok             bool
	}{
		{phoneAt, here, here, true},
		{phoneAt, here, "tea-kettle.local:4650", true},
		{phoneAt, here, "Tea-Kettle.LOCAL:4650", true},
		{proxy, loop, loop, true},
		{proxy, loop, "tea-kettle.tail1234.ts.net", true},
		{proxy, loop, "tea-kettle.tail1234.ts.net:8443", true},
		{phoneAt, here, "evil.example:4650", false},
		{phoneAt, here, "192.168.1.5.evil.example:4650", false},
		{phoneAt, here, "192.168.1.5", false},
		{phoneAt, here, "192.168.1.5:80", false},
		{phoneAt, here, "192.168.1.6:4650", false},
		{phoneAt, here, loop, false},
		{phoneAt, here, "localhost:4650", false},
		{phoneAt, here, "tea-kettle.local", false},
		{phoneAt, here, "tea-kettle.local:4649", false},
		{phoneAt, here, "other.local:4650", false},
		{phoneAt, here, "tea-kettle:4650", false},
		{phoneAt, here, "tea-kettle.tail1234.ts.net", false},
		{proxy, loop, "ts.net", false},
		{proxy, loop, "ts.net.evil.example", false},
		{phoneAt, here, "", false},
	} {
		if got := d.Named(ask(c.from, c.to, c.host)); got != c.ok {
			t.Errorf("%q from %s: %v", c.host, c.from, got)
		}
	}
	nameless := Open(Config{Dir: t.TempDir(), Names: func() (string, string) { return "", "" }})
	if nameless.Named(ask(phoneAt, here, ".local:4650")) {
		t.Error("no name is a name")
	}
}

func TestSameOrigin(t *testing.T) {
	const ts = "tea-kettle.tail1234.ts.net"
	for _, c := range []struct {
		r  *http.Request
		ok bool
	}{
		{ask(phoneAt, here, here), true},
		{ask(phoneAt, here, here, "Origin", "http://"+here), true},
		{ask(phoneAt, here, here, "Origin", "https://"+here), false},
		{ask(phoneAt, here, here, "Origin", "https://"+here, "X-Forwarded-Proto", "https"), false},
		{ask(phoneAt, here, here, "Origin", "http://192.168.1.5"), false},
		{ask(phoneAt, here, here, "Origin", "http://192.168.1.5:4649"), false},
		{ask(phoneAt, here, here, "Origin", "null"), false},
		{ask(phoneAt, here, here, "Origin", "https://evil.example"), false},
		{ask(proxy, loop, ts, "Origin", "https://"+ts, "X-Forwarded-Proto", "https"), true},
		{ask(proxy, loop, ts, "Origin", "https://"+ts), false},
		{ask(proxy, loop, ts, "Origin", "http://"+ts, "X-Forwarded-Proto", "https"), false},
	} {
		if got := SameOrigin(c.r); got != c.ok {
			t.Errorf("%s from %s at %s: %v", c.r.Header, c.r.RemoteAddr, c.r.Host, got)
		}
	}
}

func TestFar(t *testing.T) {
	for _, c := range []struct {
		r   *http.Request
		far bool
	}{
		{ask(phoneAt, here, here), false},
		{ask(phoneAt, here, here, "X-Forwarded-For", "8.8.8.8"), false}, // it can say what it likes
		{ask(proxy, loop, loop), false},
		{ask(proxy, loop, loop, "X-Forwarded-For", "100.100.1.2"), false},
		{ask(proxy, loop, loop, "X-Forwarded-For", "fd7a:115c:a1e0::1"), false},
		{ask(proxy, loop, loop, "X-Forwarded-For", "8.8.8.8"), true},
		{ask(proxy, loop, loop, "X-Forwarded-For", "100.100.1.2, 8.8.8.8"), true},
		{ask(proxy, loop, loop, "X-Forwarded-For", "100.100.1.2", "X-Forwarded-For", "2001:db8::1"), true},
		{ask(proxy, loop, loop, "X-Forwarded-For", "x"), true},
		{ask(proxy, loop, loop, "Tailscale-Funnel-Request", "?1"), true},
	} {
		if got := Far(c.r); got != c.far {
			t.Errorf("%s from %s: %v", c.r.Header, c.r.RemoteAddr, got)
		}
	}
}

func TestLocal(t *testing.T) {
	c := config(t.TempDir())
	c.Host = ""
	d := Open(c)
	for _, x := range []struct{ to, host, want string }{
		{here, here, "http://tea-kettle.local:4650"},
		{here, "tea-kettle.local:4650", ""},
		{"100.100.1.2:4650", "100.100.1.2:4650", ""}, // it works away from home, and the name doesn't
	} {
		if got := d.Local(ask(phoneAt, x.to, x.host)); got != x.want {
			t.Errorf("%s: %q", x.host, got)
		}
	}
}

// ---- where to come to

func TestPick(t *testing.T) {
	a := func(s ...string) (out []netip.Addr) {
		for _, x := range s {
			out = append(out, netip.MustParseAddr(x))
		}
		return
	}
	tail := iface{"utun4", true, a("100.101.102.103")}
	for what, c := range map[string]struct {
		all              []iface
		usual, home, tls string
	}{
		"nothing":               {nil, "", "", ""},
		"one":                   {[]iface{{"en0", false, a("192.168.1.5")}}, "192.168.1.5", "192.168.1.5", ""},
		"the usual one":         {[]iface{{"en5", false, a("10.0.0.7")}, {"en0", false, a("192.168.1.5")}}, "192.168.1.5", "192.168.1.5", ""},
		"through a VPN":         {[]iface{{"utun3", true, a("10.8.0.2")}, {"en0", false, a("192.168.1.5")}, tail}, "10.8.0.2", "192.168.1.5", "100.101.102.103"},
		"VPN on Linux":          {[]iface{{"wg0", false, a("10.8.0.2")}, {"wlan0", false, a("192.168.1.5")}}, "10.8.0.2", "192.168.1.5", ""},
		"containers":            {[]iface{{"docker0", false, a("172.17.0.1")}, {"br-1a2b", false, a("172.18.0.1")}, {"eth0", false, a("192.168.1.5")}}, "", "192.168.1.5", ""},
		"virtual machines":      {[]iface{{"bridge100", false, a("192.168.64.1")}, {"vmnet8", false, a("172.16.9.1")}}, "", "", ""},
		"through a real bridge": {[]iface{{"vEthernet (Home)", false, a("192.168.1.5")}, {"vEthernet (WSL)", false, a("172.20.0.1")}}, "192.168.1.5", "192.168.1.5", ""},
		"no router":             {[]iface{{"en5", false, a("169.254.9.9")}, {"en0", false, a("192.168.1.5")}}, "", "192.168.1.5", ""},
		"only a cable":          {[]iface{{"en5", false, a("169.254.9.9")}}, "", "169.254.9.9", ""},
		"on the open internet":  {[]iface{{"en0", false, a("198.51.100.7")}}, "198.51.100.7", "", ""},
		"only Tailscale":        {[]iface{tail}, "100.101.102.103", "", "100.101.102.103"},
	} {
		var usual netip.Addr
		if c.usual != "" {
			usual = netip.MustParseAddr(c.usual)
		}
		home, tail := pick(c.all, usual)
		say := func(a netip.Addr) string {
			if !a.IsValid() {
				return ""
			}
			return a.String()
		}
		if say(home) != c.home || say(tail) != c.tls {
			t.Errorf("%s: %v and %v", what, home, tail)
		}
	}
}

func TestOnlyOneAddress(t *testing.T) {
	c := config(t.TempDir())
	for host, kind := range map[string]string{"192.168.1.5": "home", "100.100.1.2": "tailscale"} {
		c.Host = host
		if got := Open(c).ways(4650); !slices.Equal(got, []model.PhoneWay{{Kind: kind, URL: "http://" + host + ":4650"}}) {
			t.Error(got)
		}
	}
}

func TestLeading(t *testing.T) {
	web := func(at, to string) string {
		return `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true},"80":{"HTTP":true}},"Web":{"` + at + `":{"Handlers":{` + to + `}}}}`
	}
	const kettle = "kettle.tail1234.ts.net"
	for said, want := range map[string]string{
		web(kettle+":443", `"/":{"Proxy":"http://127.0.0.1:4650"}`):                                "https://" + kettle,
		web(kettle+":443", `"/":{"Proxy":"http://localhost:4650/"}`):                               "https://" + kettle,
		web(kettle+":443", `"/":{"Proxy":"127.0.0.1:4650"}`):                                       "https://" + kettle,
		web(kettle+":8443", `"/":{"Proxy":"http://127.0.0.1:4650"}`):                               "https://" + kettle + ":8443",
		`{"Foreground":{"x":` + web(kettle+":443", `"/":{"Proxy":"http://127.0.0.1:4650"}`) + `}}`: "https://" + kettle,
		web(kettle+":80", `"/":{"Proxy":"http://127.0.0.1:4650"}`):                                 "", // not https
		web(kettle+":443", `"/":{"Proxy":"http://127.0.0.1:4649"}`):                                "", // never the first door
		web(kettle+":443", `"/x":{"Proxy":"http://127.0.0.1:4650"}`):                               "",
		web(kettle+":443", `"/":{"Proxy":"http://127.0.0.1:4650/api"}`):                            "",
		web(kettle+":443", `"/":{"Proxy":"http://192.168.1.7:4650"}`):                              "",
		web(kettle+":443", `"/":{"Path":"/srv"}`):                                                  "",
		web("evil.example:443", `"/":{"Proxy":"http://127.0.0.1:4650"}`):                           "",
		`{}`: "", ``: "", `null`: "", `[1]`: "",
	} {
		if got := leading([]byte(said), 4650); got != want {
			t.Errorf("%s: %q", said, got)
		}
	}
}

// Whatever Tailscale does, nobody waits long for it, and it is only ever asked.
func TestAskingTailscale(t *testing.T) {
	dir := t.TempDir()
	good := hosttest.Program(t, filepath.Join(dir, "tailscale"), "#!/bin/sh\necho \"$@\"\n")
	// A busy computer may need longer than we wait otherwise.
	if got := strings.TrimSpace(string(status(good, time.Minute))); got != "serve status --json" {
		t.Errorf("%q", got)
	}
	// Some package managers put a launcher in front. Stopping only that would leave the program itself.
	log := filepath.Join(dir, "pid")
	slow := hosttest.Program(t, filepath.Join(dir, "slow"), "#!/bin/sh\nsh -c 'echo $$ >\"$1\"; sleep 60; :' x '"+log+"'\n:\n")
	began := time.Now()
	if got := status(slow, 3*patience); len(got) != 0 { // so that a slow computer gets to starting the second one
		t.Errorf("%q", got)
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("waited %v", took)
	}
	data, _ := os.ReadFile(log)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; host.Alive(pid); n++ {
		if n == 100 {
			t.Fatal("what it started lives on")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
