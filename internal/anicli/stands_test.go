package anicli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"serifu/internal/host"
	"serifu/internal/host/hosttest"
)

// The names we answer to must not be ones that busybox answers to itself. These are of 1.39.0-FRP-6354.
func TestNoStandInIsAnApplet(t *testing.T) {
	applets := strings.Fields(`[ [[ ar arch ascii ash awk base32 base64 basename bash bc bunzip2 busybox bzcat bzip2 cal cat cdrop chattr chmod
		cksum clear cmp comm cp cpio crc32 crond crontab cut date dc dd df diff dirname dos2unix dpkg dpkg-deb drop du echo ed egrep env expand
		expr factor false fgrep find flock fold free fsync ftpget ftpput getopt grep groups gunzip gzip hd head hexdump httpd iconv id inotifyd
		install ipcalc jn join kill killall lash less link ln logname ls lsattr lzcat lzma lzop lzopcat make man md5sum mkdir mktemp mv nc nl
		nproc od paste patch pdpmake pdrop pgrep pidof ping ping6 pipe_progress pkill printenv printf ps pwd readlink realpath reset rev rm
		rmdir rpm rpm2cpio sed seq sh sha1sum sha256sum sha384sum sha3sum sha512sum shred shuf sleep sort split ssl_client stat strings stty su
		sum sync tac tail tar tee test time timeout touch tr true truncate ts tsort ttysize uname uncompress unexpand uniq unix2dos unlink
		unlzma unlzop unxz unzip uptime usleep uudecode uuencode uuidgen vi watch wc wget which whoami whois xargs xxd xz xzcat yes zcat`)
	for _, n := range slices.Concat(bridgeNames, curlNames, filmNames, []string{fetchName, tput}) {
		if slices.Contains(applets, n) {
			t.Error(n)
		}
	}
}

func TestStandsAreUsedAgain(t *testing.T) {
	self, _ := os.Executable()
	shed := filepath.Join(t.TempDir(), StandIns)
	os.MkdirAll(filepath.Join(shed, "from an older version"), 0o755)
	var bins []string
	for range 2 {
		bin, err := stands(self, t.TempDir(), shed, []string{"dmenu", "curl", tput})
		if err != nil || !whole(bin, []string{"curl", "dmenu", tput}) || standsAs(bin, "rofi") {
			t.Fatal(bin, err)
		}
		bins = append(bins, bin)
	}
	left, _ := os.ReadDir(shed)
	if host.Symlinks { // they cost nothing, so every run has its own
		if bins[0] == bins[1] || len(left) != 1 {
			t.Error(bins, left)
		}
		return
	}
	if bins[0] != bins[1] || len(left) != 1 {
		t.Error(bins, left)
	}
	os.Remove(filepath.Join(bins[0], "curl"+host.Exe)) // by a virus scanner
	if bin, err := stands(self, t.TempDir(), shed, []string{"dmenu", "curl", tput}); err != nil || !whole(bin, []string{"curl"}) {
		t.Error("it stays broken", err)
	}
}

// The shell has to find them by name, with everything they are given and say coming through.
func TestStandInsInAShell(t *testing.T) {
	d, _ := another(t, `out=$(printf '1 X\n2 Y ü\n' | dmenu -l 20 -p 'Select anime: ') || exit 1
[ "$out" = "2 Y ü" ] || { echo "got $out"; exit 1; }
command -v rofi >/dev/null && command -v tput >/dev/null || exit 1
`+answer)
	r := find(t, d, query(1, "1", "Y ü"))
	if len(r.Links) != 1 {
		t.Errorf("%+v", r)
	}
}

// Without a console of our own, Windows does not hand us the shell's files by itself.
func TestStandInWithoutAConsole(t *testing.T) {
	if host.OS != "windows" {
		t.Skip("only Windows makes that difference")
	}
	hosttest.NeedsShell(t)
	dir := t.TempDir()
	program := filepath.Join(dir, "windowed.exe")
	if out, err := exec.Command("go", "build", "-ldflags", "-H windowsgui", "-o", program, "serifu/cmd/serifu").CombinedOutput(); err != nil {
		t.Skipf("can't build it here: %s", out)
	}
	bin, err := stands(program, dir, "", []string{"dmenu"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, wantFile), []byte(`{"names":["Y"],"ep":"1"}`), 0o600)
	script := filepath.Join(dir, "script")
	os.WriteFile(script, []byte("x=$(printf '1 X\\n2 Y\\n' | dmenu -p 'Select anime: ' | cat); echo \"got $x\"\n"), 0o600)
	sh := host.Shell()
	cmd := exec.Command(sh[0], append(sh[1:], script)...)
	cmd.Env = append(os.Environ(), runEnv+"="+dir, binEnv+"="+bin, "PATH="+hosttest.Path(bin))
	host.Quiet(cmd)
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "got 2 Y" {
		t.Errorf("%v: %q", err, out)
	}
}
