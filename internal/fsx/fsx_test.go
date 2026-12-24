package fsx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var odd = map[string]string{
	"Lantern Road": "Lantern Road", "What/If?": "What-If", `a<b>c:d"e/f\g|h?i*j`: "a(b)c-d'e-f-g-hi-j", "": "untitled", "...": "untitled", " .hidden. ": "hidden",
	"Ends with dots...": "Ends with dots", "a\x00b\nc": "ab c", "Frieren: Beyond Journey’s End": "Frieren - Beyond Journey’s End", "Re:Zero": "Re-Zero", "Fate/Zero": "Fate-Zero", "A / B |C": "A - B - C", "Who? Me: *Really*?": "Who Me - Really",
	": Road :": "Road", "???": "untitled", "../../up": "up", "K-On!!": "K-On!!", "台詞": "台詞",
	"CON": "_CON", "nul": "_nul", "Aux.mp4": "_Aux.mp4", "com1": "_com1", "LPT9.x.y": "_LPT9.x.y", "COM¹": "_COM¹", "con .txt": "_con .txt", "CONOUT$": "_CONOUT$",
	"Con Artist": "Con Artist", "Null": "Null", "com": "com", "COM10": "COM10", "Aux Champs": "Aux Champs",
}

func TestSafeName(t *testing.T) {
	for in, want := range odd {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{strings.Repeat("長", 200), strings.Repeat("a", 119) + " .b", strings.Repeat("a.", 100)} {
		if got := SafeName(s); len(got) > 120 || strings.HasSuffix(got, ".") || strings.HasSuffix(got, " ") || strings.ContainsRune(got, '\uFFFD') {
			t.Errorf("%q", got)
		}
	}
}

// On every system, and it means most on Windows: the file made is the file asked for.
func TestSafeNamesAreFiles(t *testing.T) {
	dir := t.TempDir()
	for in := range odd {
		name := SafeName(in)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(in), 0o600); err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		if list, err := os.ReadDir(dir); err != nil || len(list) != 1 || list[0].Name() != name {
			t.Errorf("%q became %v, %v", name, list, err)
		}
		os.Remove(filepath.Join(dir, name))
	}
}

func TestOldNames(t *testing.T) {
	for in, want := range map[string]string{"Frieren: Beyond": "Frieren_ Beyond", "What/If?": "What_If_", "Gintama.": "Gintama", "": "untitled", "nul": "_nul"} {
		if got := OldName(in); got != want {
			t.Errorf("OldName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShorten(t *testing.T) {
	long := strings.Repeat("Reborn as a Lighthouse ", 12)
	for _, c := range []struct{ name, end string }{
		{long + "Episode 12.5.mp4", " Episode 12.5.mp4"}, {long + "Episode 3 (Dub).vtt", " Episode 3 (Dub).vtt"},
		{strings.Repeat("灯", 100) + ".mp4", ".mp4"}, {long + "Episode " + long, ""},
	} {
		for _, n := range []int{40, 100, 240} {
			got := Shorten(c.name, n)
			if len(got) > n || len(got) < n-4-len(" .") || !strings.HasSuffix(got, c.end) || !strings.HasPrefix(c.name, got[:20]) {
				t.Errorf("%d: %q", n, got)
			}
		}
	}
	if got := Shorten("a.mp4", 40); got != "a.mp4" {
		t.Error(got)
	}
}

func TestWriteAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "file")
	for _, text := range []string{"one", "two"} {
		if err := WriteAtomic(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != text {
			t.Errorf("%q", got)
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind %v", left)
	}
}
