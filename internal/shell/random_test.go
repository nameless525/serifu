//go:build inside

package shell

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestRandomScripts puts odd words through the parts of the language ani-cli leans on, here and in the
// real shell. What POSIX leaves open is left out: "[" with more than four words that look like operators,
// and echo with a first word of "-n".
func TestRandomScripts(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	word := func() string {
		return pick("a", "ab", "-d", "=", "!", "", "a b", "-n", "(", "5", "x*y", "*", "a\nb c\nd e", "1/2/3", "[a]", "a:b:c 200", "é ü", "\n\nq\n")
	}
	pat := func() string {
		return pick(" *", "* ", "*[!0-9]*", "/*", "*/", "?", "*", "[a-c]", ":*", "*:", "b", "\n*", "*\n", "[[:space:]]*", "\\*", "\"$b\"", "$b", "??", "[!a]*", "*b*", " ?")
	}
	bad := 0
	runs := 1500
	if testing.Short() {
		runs = 100
	}
	for range runs {
		var s strings.Builder
		s.WriteString("a=" + quoted(word()) + "\nb=" + quoted(word()) + "\n")
		for range 4 {
			switch r.IntN(8) {
			case 0, 1, 2:
				s.WriteString("printf '<%s>' \"${a" + pick("%", "%%", "#", "##") + pat() + "}\"\n")
			case 3:
				s.WriteString("[ " + pick("\"$a\" = \"$b\"", "\"$a\" != \"$b\"", "-n \"$a\"", "-z \"$a\"", "\"$a\"", "! \"$a\"", "\"$a\" = -d", "-d = \"$b\"", "\"$a\" -eq \"$b\"", "\"$a\" -lt 6", "-f \"$a\"", "-d /", "-e /nothing", "! -z \"$a\"", "! \"$a\" = \"$b\"") + " ] 2>/dev/null; echo $?\n")
			case 4:
				s.WriteString("case \"$a\" in " + pick("a*", "*b", "[a-z]", "-*", "?", "*[!0-9]*", "\"$b\"", "''", "*' '*") + ") echo y;; *) echo n;; esac\n")
			case 5:
				s.WriteString("set -f; for i in $a; do printf '[%s]' \"$i\"; done; set +f; echo\n")
			case 6:
				s.WriteString("printf '%s\\n' \"$a\" | while " + pick("read -r x", "IFS= read -r x", "read x y", "IFS=: read -r x y", "IFS=/ read -r x y z") + "; do echo \"{$x|$y|$z}\"; done\n")
			case 7:
				s.WriteString("echo x \"${a:-" + pick("d", "$b") + "}\" \"${a:+" + pick("d", "$b") + "}\" \"${#a}\"; c=$(printf '%s\\n\\n' \"$a\"); printf '%s' \"$c\"; d=\"$b\"$a; echo \"=$d\"\n")
			}
		}
		want, code := system(t, s.String())
		got, errs, ours := inside(t, s.String())
		if got != want || code != ours {
			if bad++; bad <= 14 {
				t.Errorf("---\n%s\n got %q %d %s\nwant %q %d", s.String(), got, ours, errs, want, code)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d differ", bad, runs)
	}
}
