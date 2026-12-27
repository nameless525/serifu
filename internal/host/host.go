// Package host is the only one that knows which system Serifu is on: how programs are started and
// stopped there, where things belong, and what the desktop can do.
package host

import (
	"encoding/binary"
	"errors"
	"flag"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// OS is "darwin", "windows" or "linux", for what is only a matter of words.
const OS = runtime.GOOS

// ToolDirs are the folders with the tools that came in Serifu's package.
func ToolDirs() []string {
	if phone != nil {
		return []string{phone.Tools}
	}
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	return toolDirs(self, OS)
}

func toolDirs(self, system string) (out []string) {
	dir := filepath.Dir(self)
	dirs := []string{filepath.Join(dir, "tools")}
	if system == "darwin" { // a script may not lie beside the programs of a signed app
		dirs = []string{filepath.Join(dir, "../Helpers"), filepath.Join(dir, "../Resources/tools")}
	}
	for _, d := range dirs {
		if i, err := os.Stat(d); err == nil && i.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// SearchDirs are the folders of PATH, and after them the ones that a program started from the
// desktop often lacks.
func SearchDirs() []string {
	if phone != nil {
		return nil
	}
	var out []string
	for _, d := range append(filepath.SplitList(os.Getenv("PATH")), usualDirs...) {
		if filepath.IsAbs(d) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// Find looks for a program in these folders, by its name without ".exe".
func Find(name string, dirs []string) string {
	for _, d := range dirs {
		if p := filepath.Join(d, name+Exe); filepath.IsAbs(d) && IsProgram(p) {
			return p
		}
	}
	return ""
}

// Tool finds a program that came with Serifu.
func Tool(name string) string { return Find(name, ToolDirs()) }

// Name is a program's name as other systems have it: without its folder and without ".exe".
func Name(program string) string {
	n := filepath.Base(program)
	if Exe != "" {
		n = strings.TrimSuffix(strings.ToLower(n), Exe)
	}
	return n
}

// atHome are the folders of whoever started this program, as they were then.
var atHome = map[string]string{}

func init() {
	for name, dir := range homes {
		atHome[name], _ = dir()
	}
}

var homes = map[string]func() (string, error){
	"home": os.UserHomeDir, "config": os.UserConfigDir, "cache": os.UserCacheDir,
	// Git Bash goes by HOME, which Windows itself doesn't set.
	"shell": func() (string, error) {
		if h := os.Getenv("HOME"); filepath.IsAbs(h) {
			return h, nil
		}
		return os.UserHomeDir()
	},
}

func inTest() bool { return flag.Lookup("test.v") != nil }

// of finds one of these folders. No test may touch what is somebody's, whatever it forgets, so unless it
// has named another place it is sent to one that is nobody's.
func of(name string) (string, error) {
	dir, err := homes[name]()
	if err == nil && inTest() && dir == atHome[name] {
		return filepath.Join(os.TempDir(), "serifu-tests-"+strconv.Itoa(os.Getpid()), name), nil
	}
	return dir, err
}

// Home is the person's own folder. Everything here asks for it with this.
func Home() (string, error) { return of("home") }

// ShellHome is what ani-cli takes for it when somebody runs it in a terminal.
func ShellHome() (string, error) {
	if phone != nil {
		return "", errPhone
	}
	return of("shell")
}

// LibraryDir is where the library and the settings are kept.
func LibraryDir() (string, error) {
	base, name := "config", "serifu"
	if OS == "windows" { // the other one follows people from computer to computer, stills and all
		base, name = "cache", "Serifu"
	}
	dir, err := of(base)
	return filepath.Join(dir, name), err
}

// VideosDir is where this system keeps people's films.
func VideosDir() (string, error) {
	if phone != nil {
		return phone.Videos, nil
	}
	return usersDir(videos)
}

// PicturesDir is the same for pictures.
func PicturesDir() (string, error) {
	if phone != nil {
		return phone.Pictures, nil
	}
	return usersDir(pictures)
}

// userDir is one of the folders every person has, by its usual name, and by the one the desktop has for it.
type userDir struct{ name, mac, xdg, windows string }

var (
	videos   = userDir{"Videos", "Movies", "XDG_VIDEOS_DIR", "18989B1D99B5455B841CAB7C74E4DDFC"}
	pictures = userDir{"Pictures", "Pictures", "XDG_PICTURES_DIR", "33E281304E1E4676835A98395C3BC3BB"}
)

func usersDir(d userDir) (string, error) {
	home, err := Home()
	if err != nil {
		return "", err
	}
	if inTest() { // the desktop only knows the real ones
		return filepath.Join(home, d.name), nil
	}
	if dir := toldDir(d, home); filepath.IsAbs(dir) && dir != filepath.Clean(home) {
		return dir, nil
	}
	if OS == "darwin" {
		return filepath.Join(home, d.mac), nil
	}
	return filepath.Join(home, d.name), nil
}

// xdgDir finds a folder in the desktop's list of them: XDG_VIDEOS_DIR="$HOME/Filme".
func xdgDir(list, name, home string) string {
	for line := range strings.Lines(list) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			return filepath.Clean(strings.Replace(strings.Trim(v, `"`), "$HOME", home, 1))
		}
	}
	return ""
}

// Computer is what people call the thing in front of them.
func Computer() string {
	if phone != nil {
		return phone.Name
	}
	switch OS {
	case "darwin":
		return "This Mac"
	case "windows":
		return "This PC"
	}
	return "This computer"
}

var errTarget = errors.New("neither a web address nor a folder")

// Open shows a web address in the browser, or a folder in the file manager.
func Open(target string) error {
	open := open
	if phone != nil {
		open = phone.Open
	}
	if u, err := url.Parse(target); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return open(u.String())
	}
	if i, err := os.Stat(target); err != nil {
		return err
	} else if !i.IsDir() || !filepath.IsAbs(target) {
		return errTarget
	}
	return open(target)
}

// Reveal shows a file in the file manager.
func Reveal(file string) error {
	if _, err := os.Lstat(file); err != nil {
		return err
	}
	if phone != nil {
		return phone.Reveal(filepath.Clean(file))
	}
	return reveal(filepath.Clean(file))
}

// away starts a program nobody waits for.
func away(cmd *exec.Cmd) error {
	Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// selecting is explorer's command line. It has rules of its own for quotes, so no library can make it.
func selecting(explorer, file string) string { return `"` + explorer + `" /select,"` + file + `"` }

// fileURI is a file's address for the desktop bus, whose tool takes a comma for the next address.
func fileURI(file string) string {
	return strings.ReplaceAll((&url.URL{Scheme: "file", Path: file}).String(), ",", "%2C")
}

// inherited reads the first three handles out of what a C program tells its children.
func inherited(b []byte) (out [3]uint64) {
	const open, size = 1, 8
	if len(b) < 4 {
		return
	}
	n := int(binary.LittleEndian.Uint32(b))
	if n < 0 || n > 1<<13 || len(b) < 4+n*(1+size) {
		return
	}
	for i := range min(n, len(out)) {
		if b[4+i]&open != 0 {
			out[i] = binary.LittleEndian.Uint64(b[4+n+i*size:])
		}
	}
	return
}
