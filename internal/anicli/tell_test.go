package anicli

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"serifu/internal/model"
)

func TestTelephone(t *testing.T) {
	var got []model.Link
	p := &telephone{spotted: func(agent string, l model.Link) { got = append(got, l) }}
	if err := p.open(); err != nil {
		t.Fatal(err)
	}
	defer p.close()
	good := tip{URL: "https://a.example/x.m3u8", Agent: "A", Referer: "javascript:1", Origin: "https://o.example"}
	good.tell(p.address(), "wrong")
	tip{URL: "file:///etc/passwd"}.tell(p.address(), p.secret)
	for _, noise := range []string{"", "\n", strings.Repeat("x", 100<<10), p.secret, p.secret + "\n{", p.secret + "\n[]\n", p.secret + "\n"} {
		c, err := net.Dial("tcp", p.address())
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, noise)
		c.Close()
	}
	mute, _ := net.Dial("tcp", p.address()) // one that says nothing must not hold up the rest for long
	defer mute.Close()
	began := time.Now()
	for range 3 {
		good.tell(p.address(), p.secret)
	}
	if d := time.Since(began); d > 3*briefly {
		t.Errorf("took %v", d)
	}
	time.Sleep(briefly / 4)
	p.close()
	if len(got) != 3 || got[0] != (model.Link{URL: good.URL, Origin: good.Origin, HLS: true}) {
		t.Errorf("%+v", got)
	}
	good.tell(p.address(), p.secret) // to nobody
	good.tell("", "")
}
