//go:build inside

// These need the corrected library, see packaging/phone/shell.go.

package shell

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func inside(t *testing.T, script string, env ...string) (out, errs string, code int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	code, err := Run(ctx, Script{Path: path, Env: env, Dir: dir, Out: &o, Err: &e})
	if err != nil {
		t.Fatalf("%s\n%v", script, err)
	}
	return o.String(), e.String(), code
}

func system(t *testing.T, script string) (string, int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = t.TempDir()
	locale := "C.UTF-8"
	if runtime.GOOS == "darwin" {
		locale = "en_US.UTF-8"
	}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=" + locale}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

const page = `x={items:[{id:"alpha-1",names:{en:"One"},external_ids:{anilist:11,mal:5},title:{en:"First: \"A\""},format:"TV"},{id:"b2",external_ids:{anilist:22},title:{en:"Second"},format:"TV"}],entityItems:[1]}
a,number:1,{number:2;number:3.5,b.number=10.number=4
tracks:[{track:"sub",provider:"p1",subtitles:q,streams:[{url:"u/1",format:"hls",quality:"1080p"},{url:"u/2",format:"mp4",quality:"720p"}]},{track:"dub",x:1}],config:9
`

const playlist = "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,DEFAULT=YES,URI=\"a/s.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360\nlow/i.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=9,RESOLUTION=1920x1080,X=1\n/top/i.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=9\n//other/i.m3u8\n"

// Each is run by the system's own shell and tools too, and has to come out the same.
var same = []string{
	`printf 'a b c\n' | sed 's/b/[&]/'`,
	`printf 'aaa\n' | sed 's/a/b/2'`,
	`printf 'aaa\nbbb\n' | sed -n 's/a/x/gp'`,
	`printf 'abcabc\n' | sed 's/\(a\)\(b\)/\2\1/g'`,
	`printf 'abcabc\n' | sed -E 's/(a)(b)?/\2\1/g'`,
	`printf 'foo.bar\n' | sed 's|[.]|\\.|g'`,
	`printf 'one two\n' | sed 's|^ ||;s| |+|g'`,
	`printf '  x y  \n' | sed 's/^ *//;s/ *$//'`,
	`printf 'a/b/c\n' | sed 's/[^/]*$//'`,
	`printf 'a/b/c\n' | sed 's|/|_|2'`,
	`printf 'a/b/c\n' | sed 's/\//_/g'`,
	`printf 'x*y\n' | sed 's/x*y/z/;s/*/s/'`,
	`printf '*y\n' | sed 's/^*/q/'`,
	`printf 'a^b$c\n' | sed 's/a^b/1/;s/$c/2/'`,
	"printf 'aXbXc\\n' | sed 's/X/\\\n/g'",
	`printf '1\n2\n3\n4\n5\n' | sed -n '2,4p'`,
	`printf '1\n2\n3\n4\n5\n' | sed '2,4d'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '/2/,/4/p'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '/^2$/,/^2$/p'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '$p'`,
	`printf '1\n2\n3\n4\n5\n' | sed '$!d'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '/^3$/{n;p;}'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '/^3$/{g;1!p;};h'`,
	`printf '1\n2\n3\n4\n5\n' | sed -n '/^1$/{g;1!p;};h'`,
	`printf '1\n2\n3\n4\n5\n' | sed '3q'`,
	`printf '1\n2\n3\n' | sed -n '3,1p'`,
	`printf '1\n2\n3\n4\n5\n' | sed '1!G;h;$!d'`,
	`printf '1\n2\n3\n4\n' | sed 'N;s/\n/-/'`,
	`printf '1\n2\n3\n4\n' | sed '$!N;P;D'`,
	`printf '1\n2\n3\n' | sed -e ':a' -e '$!{N;ba' -e '}' -e 's/\n/,/g'`,
	`printf 'aaa\n' | sed -e ':a' -e 's/a/b/;ta'`,
	`printf 'hello\n' | sed 'y/abcdefgh/ABCDEFGH/'`,
	`printf 'a\nb\n' | sed '1!s/b/c/;='`,
	`printf 'a\nb\n' | sed -n '/a/!p'`,
	`printf 'x\n' | sed 's/x/a\&b/'`,
	`printf 'x1x\n' | sed -E '/x[0-9]/s//Q/'`,
	`printf 'aaa{2}\n' | sed 's/a\{2\}/x/;s/{2}/y/'`,
	`printf 'aaa\n' | sed -E 's/a{2,}/x/'`,
	`printf 'Grüße\n' | sed 's/ü/ue/;s/.e$/X/'`,
	`printf 'one\ntwo\n' | sed 's/^.*$/<&>/'`,
	`printf 'ab12cd\n' | sed 's/[[:digit:]][[:digit:]]*/#/;s/[^[:alpha:]#]//g'`,
	`printf 'a]b-c\n' | sed 's/[]-]/_/g'`,
	`printf 'k:"v",k2:"w"\n' | sed -nE 's/.*k:"([^"]*)".*/\1/p'`,
	`printf 'aa bb\n' | sed 's/x*/-/g'`,

	`printf 'a\nb\nab\n' | grep b`,
	`printf 'a\nb\nab\n' | grep -v b`,
	`printf 'a\nb\nab\n' | grep -c b`,
	`printf 'a\nb\nab\n' | grep -n b`,
	`printf 'a\nb\nab\n' | grep -m 1 b`,
	`printf 'a\nb\n' | grep -q c; echo $?`,
	`printf 'a\nb\n' | grep -q a; echo $?`,
	`printf 'A.b\nAxb\n' | grep -F 'A.b'`,
	`printf 'A.b\nAxb\n' | grep -i 'a.B'`,
	`printf 'a1b22c\n' | grep -oE '[0-9]+'`,
	`printf 'a1b22c\n' | grep -o '[0-9][0-9]*'`,
	`printf 'foobar foo\n' | grep -oE 'foo|foobar'`,
	`printf 'foo bar\nfoobar\n' | grep -w foo`,
	`printf 'foo\nfoobar\n' | grep -x foo`,
	`printf '1\n2\n3\n4\n5\n6\n7\n' | grep -A1 -B1 '[26]'`,
	`printf '1\n2\n3\n' | grep -A1 1`,
	`printf 'a\nb\nc\n' | grep -e a -e c`,
	"printf 'a\\nb\\nc\\n' | grep 'a\nc'",
	`printf 'x{y\n' | grep 'x{y' && printf 'x+y\n' | grep 'x+y'`,
	`printf 'a(b)\n' | grep 'a(b)' ; printf 'ab\n' | grep -E 'a(b)'`,
	`printf '1080p x\ndefault y\n' | grep -E '^[0-9]{3,4}'`,
	`printf 'abc' | grep abc`,
	`printf '' | grep x; echo $?`,

	`printf 'a:b:c\n' | cut -d: -f2`,
	`printf 'a:b:c\nnone\n' | cut -d: -f1,3`,
	`printf 'a:b:c\nnone\n' | cut -s -d: -f2-`,
	`printf 'a\tb\tc\n' | cut -f 2,3`,
	`printf 'abcdef\n' | cut -c 2-`,
	`printf 'abcdef\n' | cut -c -2,5`,
	`printf 'https://h/p/q\n' | cut -d / -f 1-3`,
	`printf 'a b c\n' | tr ' ' '+'`,
	`printf 'Hello\n' | tr '[:upper:]' '[:lower:]'`,
	`printf 'a  b   c\n' | tr -s '[:space:]' ' '`,
	`printf 'a  b\n' | tr -s ' '`,
	`printf ' 12 \n' | tr -d '[:space:]'`,
	`printf 'a\r\nb\r\n' | tr -d '\r'`,
	`printf 'a\nb\r' | tr '\n\r' '  '`,
	`printf 'hello\n' | tr a-y b-z`,
	`printf 'a<b>:"/\\|?*z\n' | tr '<>:"/\\|?*' '_________'`,
	`printf 'a<b>:"/\\|?*z\n' | tr '<>:"/\\|?*' '_'`,
	`printf 'abc123\n' | tr -cd '0-9\n'`,
	`printf 'a-b\n' | tr -- - _`,
	`printf '1\n2\n3\n' | head -n 1`,
	`printf '1\n2\n3\n' | head -2`,
	`printf '1\n2\n3' | head -n 5`,
	`printf '1\n2\n3\n' | head -c 3`,
	`printf '1\n2\n3\n' | tail -n 1`,
	`printf '1\n2\n3\n' | tail -n +2`,
	`printf '1\n2\n3' | tail -n 2`,
	`printf '10\n9\n2\n1\n' | LC_ALL=C sort`,
	`printf '10\n9\n2\n10\n1\n' | LC_ALL=C sort -nu`,
	`printf '1.5\n10\n1\n' | sort -n`,
	`printf 'b 1\na 2\nc 1\n' | sort -k 2,2n`,
	`printf 'b 1\na 2\nc 1\n' | sort -s -k 2,2nr`,
	`printf '720p a\n1080p b\ndefault c\n1080p a\n' | sort -s -k 1,1nr`,
	`printf 'b\na\nb\n' | sort -u`,
	`printf 'b\na\nc\n' | sort -r`,
	`printf 'x:2\ny:1\n' | sort -t : -k 2`,
	`printf 'a\na\nb\na\n' | uniq`,
	`printf 'a\nb\n' | nl -w 2`,
	`printf 'a b\nc\n' | wc -l | tr -d ' '`,
	`printf 'a b\nc' | wc -w | tr -d ' '`,
	`printf 'aGk=' | base64 -d`,
	`printf 'hello' | base64`,
	`seq 3; seq 2 4; seq 5 -2 1`,
	`basename /a/b.txt .txt; dirname /a/b.txt; basename a; dirname a`,
	`echo hi > f; cat f; mv f g; cat g; rm g; rm g 2>/dev/null; echo $?; rm -f g; echo $?`,
	`mkdir -p a/b; [ -d a/b ] && echo yes; mkdir a 2>/dev/null; echo $?; rm -r a; [ -d a ] || echo no`,

	// The shell itself, as far as ani-cli leans on it.
	`f() { local x=1; x=$((x + 2)); printf '%s\n' "$x"; }; x=9; f; echo $x`,
	`v='a>b>c'; echo "${v%%>*} ${v#*>} ${v##*>} ${v%>*}"`,
	`unset u; echo "${u:-d}${u:+e}"; u=1; echo "${u:-d}${u:+e}" ${u:+"x y"}`,
	`printf 'a|b||d\n' | { IFS='|' read -r p q r s; echo "$p,$q,$r,$s"; }`,
	"IFS='|' read -r a b c <<EOF\n1|2|3|4\nEOF\necho \"$a.$b.$c\"",
	`printf '1\n2\n' | while read -r l; do echo "<$l>"; done`,
	`printf '1\n2' | while read -r l || [ -n "$l" ]; do echo "<$l>"; done`,
	`x=$(printf 'a\nb\n\n\n'); printf '[%s]' "$x"`,
	`case abc in x|a*) echo 1;; *) echo 2;; esac; case "$(uname -s)" in Q*) echo q;; *) echo other;; esac`,
	`set -- a 'b c' d; for i in "$@"; do echo "$i"; done; shift; echo $# "$*"`,
	`i=0; while [ $i -lt 3 ]; do i=$((i+1)); [ $i = 2 ] && continue; echo $i; done`,
	`(exit 3); echo $?; false || echo no; ! true; echo $?`,
	`(sleep 0.05; echo late) & wait; echo done`,
	`(echo a; echo b >&2) 2>&1 | sort`,
	`{ echo a; echo b; } | { read x; read y; echo $y$x; }`,
	`printf '%s-%s\n' a b c; printf '%d %03d %x\n' 5 7 255; printf '\033[1m\101\n'; printf '%b' 'a\tb\n'; printf '%5s|%-5s|\n' a b`,
	`f() { return 4; }; f; echo $?; f || echo failed`,
	`[ "a" = "a" ] && [ 1 -lt 2 ] && [ -z "" ] && [ -n x ] && echo ok; [ "abc" -eq "abc" ] 2>/dev/null || echo not; echo $((1 && 0))`,
	`for i in 5 x "" 1080p " 7" -3; do [ "$i" -eq "$i" ] 2>/dev/null && echo "number $i"; done; [ 2 -gt 10 ] || echo less`,
	`eval 'q=5; echo $q'; cd /; pwd; exit 7`,
	`command -v nothing-like-this || echo missing; command -v sed >/dev/null; echo $?`,
	`nothing-like-this 2>/dev/null; echo $?`,
	`a="x  y"; echo $a "$a"; b='*nothing*'; echo $b`,
	"a=1\ncat <<'EOF'\n$a \\n\nEOF\ncat <<EOF\n$((1+1)) $(echo in) $a\nEOF",
}

func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// The ways in which ani-cli takes apart what it is sent, on something made up.
var taking = []string{
	`printf '%s\n' "$p" | grep 'items:\[' | sed 's/.*items:\[//; s/\],entityItems:.*//; s/},{id:"/}\n{id:"/g'`,
	`printf '%s\n' "$p" | grep 'items:\[' | sed 's/.*items:\[//; s/\],entityItems:.*//; s/},{id:"/}\n{id:"/g' | sed -nE 's/^\{id:"([^"]+)".*external_ids:\{(.*)\},title:\{(.*)\},format:.*/\1:\n\2\n\3/p'`,
	`printf '%s' "$p" | grep -oE '[,{;]number:[0-9]+([.][0-9]+)?|[.]number=[0-9]+([.][0-9]+)?' | sed 's/^[,{;]number://; s/^[.]number=//' | LC_ALL=C sort -nu`,
	`printf '%s\n' "$p" | grep 'tracks:\[' | sed 's/.*tracks:\[//; s/\],config:.*//; s/{track:"/\n{track:"/g' | grep -m 1 -F '{track:"sub"' | grep -o 'streams:\[[^]]*\]' | head -n 1 | sed 's/^streams:\[//; s/\]$//; s/},{url:"/}\n{url:"/g' | grep '^{url:"' | sed -nE 's/.*url:"([^"]+)".*quality:"([^"]+)".*/\2 >\1/p'`,
	`printf '%s\n' "$p" | sed -n 's/.*subtitles:\([a-z]\)[,}].*/\1/p' | head -n 1`,
	`printf '%s\n' "$l" | sed -nE '/^#EXT-X-STREAM-INF:/{s/.*RESOLUTION=[0-9]+x([0-9]+).*/\1p/;s/^#.*/default/;N;s/\n([^#[:space:]])/ >\1/p;}' | sed 's|>//|>https://|; s|>/|>https://h/|; \|>https*://|!s|>|>https://h/d/|' | sort -s -k 1,1nr`,
	`printf '%s\n' "$l" | grep '^#EXT-X-MEDIA:.*TYPE=AUDIO' | grep -m 1 'DEFAULT=YES' | sed -nE 's/.*URI="([^"]*)".*/>\1/p' | cut -c 2-`,
	`printf 'x:1,default:false\ny:2,default:true}\nz:3\n' | sed -n '1h;/[,{]default:true[,}]/h;$!d;x;p'`,
}

func TestLikeTheRealOnes(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("there is no shell here to compare with")
	}
	all := same
	for _, s := range taking {
		all = append(all, "p="+quoted(page)+"\nl="+quoted(playlist)+"\n"+s)
	}
	for _, s := range all {
		want, code := system(t, s)
		got, errs, ours := inside(t, s)
		if got != want || ours != code {
			t.Errorf("%s\n got %q, %d (%s)\nwant %q, %d", s, got, ours, strings.TrimSpace(errs), want, code)
		}
	}
}

// What only GNU's can do, or only we have to.
func TestMoreThanPosix(t *testing.T) {
	for s, want := range map[string]string{
		`printf 'ab\n' | sed 's/a/\U&x\E&/'`:              "AXab\n",
		`printf 'word\n' | sed 's/w/\u&/'`:                "Word\n",
		`printf 'a\n' | sed 's/a/x\ty/'`:                  "x\ty\n",
		`printf 'aXYb\n' | sed 's/x\(y\)/\1/I'`:           "aYb\n",
		`printf 'aaa\n' | sed 's/a/b/2g'`:                 "abb\n",
		`printf '1\n2\n3\n4\n' | sed -n '1~2p'`:           "1\n3\n",
		`printf '1\n2\n3\n4\n' | sed -n '2,+1p'`:          "2\n3\n",
		`printf '1\n2\n1\n' | sed -n '0,/1/p'`:            "1\n",
		`printf '1\n2\n3\n' | sed 'N;s/\n/-/'`:            "1-2\n3\n",
		`printf 'a b\n' | sed 's/\w\+/<&>/g'`:             "<a> <b>\n",
		`printf 'foobar foo\n' | grep -o 'foo\|foobar'`:   "foobar\nfoo\n",
		`printf 'a\nb' | sed 's/b/c/'`:                    "a\nc",
		`printf 'a\n' | sed '1a b'`:                       "a\nb\n",
		`printf 'a\n' | sed '1i b'`:                       "b\na\n",
		`printf 'foo1\n' | grep -oP '\d'`:                 "1\n",
		`command -v sed; basename "$0"`:                   "sed\nscript\n",
		`trap 'echo no; exit 1' INT TERM; echo yes`:       "yes\n",
		`printf 'a\n\nb\n' | nl -w 3`:                     "  1\ta\n    \n  2\tb\n",
		`printf 'x\377y' | tr x a | od 2>/dev/null; echo`: "\n",
		`nohup echo hi 2>&1; tput cuu1 && tput el`:        "echo: not found\n",
		`d=$(mktemp -d); [ -d "$d" ] && rm -r "$d"`:       "",
		`printf 'a\n' > x; sed -i 's/a/b/' x; cat x`:      "b\n",
		`printf 'a\nb\n' > x; grep -q b x && grep -c . x`: "2\n",
	} {
		if got, errs, _ := inside(t, s, "TMPDIR="+t.TempDir()); got != want {
			t.Errorf("%s\n got %q (%s)\nwant %q", s, got, strings.TrimSpace(errs), want)
		}
	}
}

func TestRefuses(t *testing.T) {
	for _, s := range []string{
		`sed 's/a/b'`, `sed 's/\(a/b/'`, `sed 'k'`, `sed '{p'`, `sed 'b nowhere'`, `sed --what`, `sed 's/a/\3/'`, `sed 's/\(a\)\1/b/'`, `sed 0p`, `sed`,
		`grep '['`, `grep -z x`, `grep`, `cut -f 0`, `cut`, `tr`, `tr a`, `head -n x`, `sort -k x`, `date -d tomorrow`, `seq a`, `sleep x`,
	} {
		out, errs, code := inside(t, "echo a | "+s)
		if out != "" || errs == "" || code == 0 {
			t.Errorf("%s: %q, %q, %d", s, out, errs, code)
		}
	}
}

func TestStops(t *testing.T) {
	for _, s := range []string{"while true; do :; done", "sleep 60", "while true; do echo a; done | sed -n '$p'", "sleep 60 & wait", "seq 999999999 | sort | head -n 1", `echo a | sed ':a;ba'`} {
		path := filepath.Join(t.TempDir(), "script")
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		began := time.Now()
		_, err := Run(ctx, Script{Path: path, Dir: t.TempDir()})
		cancel()
		if took := time.Since(began); !errors.Is(err, context.DeadlineExceeded) || took > 3*time.Second {
			t.Errorf("%s: %v after %v", s, err, took)
		}
	}
}

func TestPrograms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script")
	text := "x=$(printf 'in' | mine -a 'b c'); echo \"$x $?\"; mine >/dev/null || echo \"it said $?\"; V=5 mine; /usr/bin/mine x | cat"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	mine := func(_ context.Context, c Call) int {
		var in bytes.Buffer
		in.ReadFrom(c.In)
		c.Out.Write([]byte(c.Name + strings.Join(append([]string{in.String()}, c.Args...), ",") + c.Env("V") + "\n"))
		if len(c.Args) == 0 {
			return 9
		}
		return 0
	}
	code, err := Run(t.Context(), Script{Path: path, Dir: t.TempDir(), Out: &out, Err: &errs, Env: []string{"V=1"}, Programs: map[string]Program{"mine": mine}})
	if want := "minein,-a,b c1 0\nit said 9\nmine5\nmine,x1\n"; err != nil || code != 0 || out.String() != want {
		t.Errorf("%v, %d, %q (%s)", err, code, out.String(), errs.String())
	}
}

func TestUnknown(t *testing.T) {
	text := "f() { sed x; new-thing a | cut -f 1; }\nf; $x y; nohup other >/dev/null & command -v z; curl a; if third; then :; fi; echo \"$(fourth)\"; new-thing"
	got, err := Unknown("x", []byte(text), []string{"curl"})
	if want := "fourth new-thing other third"; err != nil || strings.Join(got, " ") != want {
		t.Errorf("%v, %v", got, err)
	}
	if _, err := Unknown("x", []byte("if then"), nil); err == nil {
		t.Error("that is no script")
	}
}

func FuzzPattern(f *testing.F) {
	for _, s := range []string{`a*b\{2,3\}[^]x-z[:alpha:]]\(c\|d\)$`, `(a|b)+?{2}`, `[[.a.]-z]`, `\`, `[a`, `a**`, `^*`} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, extended bool) {
		if re, err := compile(s, flavour{extended: extended}); err == nil {
			re.FindIndex([]byte("abcabc"))
		}
		_, _ = parseSed("s/"+s+"/x/;/"+s+"/p", extended)
		_, _ = parseSed(s, extended)
	})
}
