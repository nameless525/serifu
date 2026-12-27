//go:build inside

package shell

import "testing"

// The word of ${x:-word} runs only when it is needed, and the status of an assignment is that of its last $(...).
func TestDefaultsAreLazy(t *testing.T) {
	for _, s := range []string{
		"P=debug\nx=\"${P:-$(false)}\" || echo died; echo $x",
		"P=debug\ncase \"$(uname -a | cut -d ' ' -f 1,3-)\" in\n *zz*) ;;\n *) x=\"${P:-$(false)}\" || echo died ;; # c\nesac; echo $x",
		"f() { [ -e no ] && echo y; [ a != a ] && f; }\nP=debug\nc=$(f)\necho $?\nx=\"${P:-$(f \"a,$HOME/.x/,/var/\")}\" || echo died; echo $x",
		"false; x=\"${P:-d}\" || echo died; false; x=d || echo died2; x=$(false) || echo died3; false; x=\"$(true)\" || echo died4",
		"P=debug; case \"$(false)\" in *) x=\"${P:-$(false)}\" || echo died;; esac; case x in x) y=1 || echo died; echo $?;; esac",
		"x=1; y=${x:=$(echo ran >&2; echo 2)}; echo $x $y; z=${u:=$(echo 3)}; echo $z $u; echo ${x:+$(echo ran)} ${none:+$(echo not)} ${x-$(echo not)}",
		"set -- a b; echo \"${*:-$(echo not)}\" \"${@:-$(echo not)}\"; set --; echo \"${*:-$(echo ran)}\"",
		"x=; echo \"[${x-$(echo not)}] [${x:-$(echo ran)}]\"; (: ${x?$(echo no)}) && echo fine; (: ${x:?$(echo no)}) 2>/dev/null || echo ends",
		"P=debug; false; case y in *) x=\"$P\" || echo died5;; esac",
	} {
		want, _ := system(t, s)
		got, errs, _ := inside(t, s)
		if got != want {
			t.Errorf("%s\n got %q %s\nwant %q", s, got, errs, want)
		}
	}
}

// Quotes in the word of ${x:+word} count, and nothing else in it stays together.
func TestWordsOfDefaults(t *testing.T) {
	for _, s := range []string{
		`x=a; printf '[%s]' ${x:+-H "Origin: $x"}`,
		`x=a; printf '[%s]' ${x:+-H "Origin: b"}`,
		`x="a b"; printf '[%s]' ${x:+-H "Origin: $x"} ${x:+"$x"} ${x:+$x}`,
		`x="a b"; f() { printf '[%s]' "$@"; }; f ${x:+-H "Origin: $x"} "${x:+-H "Origin: $x"}"`,
		`x="a b"; f() { printf '[%s]' "$@"; }; y=$(f ${x:+-H "Origin: $x"} 2>/dev/null) || echo no; echo "$y"`,
		`x="a b"; y=z; printf '[%s]' ${x:+-H "Origin: $x"} ${y:+-H "Referer: $y"}`,
		`x="a b"; printf '[%s]' ${x:+$n -H "Origin: $x" -i "$x$y"}`,
		`x="a b"; printf '[%s]' ${x:+'c d' "e f"g h} ${x:+ a } ${x:+a\ b c} ${x:+$(echo 1 2) "$(echo 3 4)"}`,
		`IFS=:; x="a:b c"; printf '[%s]' ${x:+$x "$x"} ${n:-a:b}; unset IFS; printf '[%s]' ${n:-${m:-"a b" $x}} "${n:-${m:-"a b" $x}}"`,
		`set -- "a b" c; printf '[%s]' ${1:+"$@"} ${n:-"$@" d} ${n:+"$@"} ${@:+"$1"}; HOME=/h; printf '[%s]' ${n:-~/x} "${n:-~/x}"; y=${n:-a  "b  c"}; echo "$y"`,
		`x="a b"; printf '[%s]' ${n:-"$x" c d} ${n:-} "${n:-}" ${n:-""} pre${x:+"c d" e}post`,
	} {
		want, _ := system(t, s)
		got, errs, _ := inside(t, s)
		if got != want {
			t.Errorf("%s\n got %q %s\nwant %q", s, got, errs, want)
		}
	}
	// The bash of a Mac drops an empty word there. dash and zsh keep it, and so do we.
	if got, _, _ := inside(t, `x=a; printf '[%s]' ${x:+a "" b} ${x:+-i "$n"} ${x:+""}`); got != "[a][][b][-i][][]" {
		t.Errorf("empty words: %q", got)
	}
}
