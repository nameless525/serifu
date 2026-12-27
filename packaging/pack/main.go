// Pack makes what a package needs that no other tool here can.
//
//	pack parts <folder>                       fetches ani-cli and what parts.txt lists
//	pack licences <file> <parts> [phone] <name>...    joins the texts in packaging/licences
//	pack page <file> <folder>                 the page as one file, for the Mac
//	pack describe <file>                      prints what the program has to know about a file beside it
//	pack icon <file> <icns>                   the Mac's icon in half the space
//	pack zip <file> <file>...                 a zip with these in it, side by side
//	pack deb <file> <version> <folder>        a .deb of a folder that looks like /
//	pack programs <file or folder>...         fails when a program is one for tests
//	pack sizes <file>...                      fails when a package is too large to send
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/data"
	"serifu/internal/doctor"
)

const most = 10_000_000 // bytes; the smallest limit among the chat programs people use

func main() {
	log.SetFlags(0)
	log.SetPrefix("pack: ")
	if len(os.Args) < 3 {
		log.Fatal("say what to do; see the top of packaging/pack/main.go")
	}
	args := os.Args[2:]
	need := func(n int) {
		if len(args) < n {
			log.Fatalf("%s needs %d things", os.Args[1], n)
		}
	}
	var err error
	switch os.Args[1] {
	case "parts":
		err = parts(args[0])
	case "licences":
		need(3)
		err = licences(args[0], args[1], args[2:])
	case "page":
		need(2)
		err = page(args[0], args[1])
	case "describe":
		var b []byte
		if b, err = os.ReadFile(args[0]); err == nil {
			fmt.Println(data.Describe(b))
		}
	case "icon":
		need(2)
		err = icon(args[0], args[1])
	case "zip":
		need(2)
		err = makeZip(args[0], args[1:])
	case "deb":
		need(3)
		err = deb(args[0], args[1], args[2])
	case "programs":
		err = programs(args)
	case "sizes":
		err = sizes(args)
	default:
		err = fmt.Errorf("can't do %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

// ---- parts

func parts(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	list, err := os.ReadFile("packaging/parts.txt")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(list)) {
		f := strings.Fields(line)
		if len(f) != 3 || strings.HasPrefix(line, "#") {
			continue
		}
		name, sum, url := f[0], f[1], f[2]
		path := filepath.Join(dir, name)
		if data, err := os.ReadFile(path); err == nil && right(name, sum, data) == nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("packaging/kept", name))
		if err != nil {
			err = again(func() (err error) { data, err = get(url); return err })
		}
		if err == nil {
			err = right(name, sum, data)
		}
		if err == nil {
			err = os.WriteFile(path, data, 0o755)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		log.Printf("got %s, %d kB", name, len(data)/1000)
	}
	// The same way and with the same checks as Serifu itself.
	d := doctor.Doctor{Dir: dir}
	path := filepath.Join(dir, "ani-cli")
	if i, err := os.Stat(path); err != nil || time.Since(i.ModTime()) > 24*time.Hour {
		if err := again(func() error { return d.Install(context.Background()) }); err != nil {
			return err
		}
	}
	version, _ := anicli.Script(path)
	if version == "" {
		return errors.New("ani-cli has no version")
	}
	log.Print("ani-cli " + version)
	return os.WriteFile(filepath.Join(dir, "ani-cli.version"), []byte(version+"\n"), 0o644)
}

// again tries something on the internet a few times, because the machines of the workflow miss an answer now and then.
func again(f func() error) (err error) {
	for wait := 2 * time.Second; ; wait *= 3 {
		if err = f(); err == nil || wait > 20*time.Second {
			return err
		}
		log.Printf("once more in %v: %v", wait, err)
		time.Sleep(wait)
	}
}

func get(url string) ([]byte, error) {
	client := http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "serifu-packaging/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

func right(name, sum string, data []byte) error {
	if sum == "-" {
		if len(data) < 1<<20 || len(data) > 4<<20 || !bytes.HasPrefix(data, []byte("MZ")) || !bytes.Contains(data, []byte("Microsoft Corporation")) {
			return errors.New("this is not Microsoft's setup")
		}
		return nil
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
		return fmt.Errorf("this is not the file that parts.txt describes, its sum is %x", got)
	}
	return nil
}

// ---- licences

func licences(out, from string, names []string) error {
	start := "start"
	if names[0] == "phone" { // in the apps for phones it is not the same
		start, names = "start-phone", names[1:]
	}
	b, err := os.ReadFile("packaging/licences/" + start + ".txt")
	if err != nil {
		return err
	}
	version, err := os.ReadFile(filepath.Join(from, "ani-cli.version"))
	if err != nil {
		return err
	}
	b = bytes.ReplaceAll(b, []byte("ANI-CLI-VERSION"), bytes.TrimSpace(version))
	for _, name := range names {
		path := "packaging/licences/" + name + ".txt"
		if name == "ffmpeg" {
			path = "packaging/ffmpeg/LICENCE.txt"
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b = fmt.Appendf(b, "\n\n%s\n%s\n\n%s\n", strings.Repeat("=", 78), name, bytes.TrimSpace(text))
	}
	return os.WriteFile(out, b, 0o644)
}

// ---- page

// page puts the built page into one file. Nothing in it is compressed, because the image that it goes into
// does that better.
func page(out, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		return errors.New("the page has not been built, run make web first")
	}
	return write(out, func(w io.Writer) error {
		z := zip.NewWriter(w)
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name, _ := filepath.Rel(dir, path)
			f, err := z.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Store})
			if err != nil {
				return err
			}
			_, err = f.Write(body)
			return err
		})
		return cmp.Or(err, z.Close())
	})
}

// ---- icon

// icon packs the pictures in an .icns again, without changing one point of them. iconutil is in a hurry.
func icon(out, from string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if len(b) < 8 || string(b[:4]) != "icns" {
		return fmt.Errorf("%s is no icon", from)
	}
	all := []byte("icns\x00\x00\x00\x00")
	for b = b[8:]; len(b) >= 8; {
		n := int(binary.BigEndian.Uint32(b[4:]))
		if n < 8 || n > len(b) {
			return fmt.Errorf("%s is damaged", from)
		}
		body := b[8:n]
		if small, err := repack(body); err != nil {
			return err
		} else if len(small) < len(body) {
			body = small
		}
		all = append(all, b[:4]...)
		all = binary.BigEndian.AppendUint32(all, uint32(len(body)+8))
		all = append(all, body...)
		b = b[n:]
	}
	binary.BigEndian.PutUint32(all[4:], uint32(len(all)))
	return os.WriteFile(out, all, 0o644)
}

// repack compresses the points of a PNG as well as it goes. Anything else comes back as it is.
func repack(b []byte) ([]byte, error) {
	const head = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(b, []byte(head)) {
		return b, nil
	}
	out := []byte(head)
	chunk := func(kind string, body []byte) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(body)))
		at := len(out)
		out = append(append(out, kind...), body...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[at:]))
	}
	var points []byte
	for b = b[len(head):]; len(b) >= 12; {
		n, kind := int(binary.BigEndian.Uint32(b)), string(b[4:8])
		if n > len(b)-12 {
			return nil, errors.New("a picture in the icon is damaged")
		}
		body := b[8 : 8+n]
		b = b[12+n:]
		switch kind {
		case "IDAT":
			points = append(points, body...)
		case "IEND":
			r, err := zlib.NewReader(bytes.NewReader(points))
			if err != nil {
				return nil, err
			}
			var z bytes.Buffer
			w, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
			if _, err := io.Copy(w, r); err != nil {
				return nil, err
			}
			w.Close()
			chunk("IDAT", z.Bytes())
			chunk(kind, body)
		case "eXIf": // says only how large the picture is
		default:
			chunk(kind, body)
		}
	}
	return out, nil
}

// ---- zip

func makeZip(out string, files []string) error {
	return write(out, func(w io.Writer) error {
		z := zip.NewWriter(w)
		z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
		for _, name := range files {
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			f, err := z.CreateHeader(&zip.FileHeader{Name: filepath.Base(name), Method: zip.Deflate, Modified: time.Now()})
			if err != nil {
				return err
			}
			if _, err := f.Write(data); err != nil {
				return err
			}
		}
		return z.Close()
	})
}

func write(path string, fill func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fill(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---- deb

// deb writes the package without dpkg: an ar archive of two tar files. What stands in DEBIAN describes
// the package, the rest is laid out as it will be installed.
func deb(out, version, root string) error {
	var size int64
	var sums bytes.Buffer
	data, err := tarball(root, func(name string, body []byte) ([]byte, bool) {
		if name == "DEBIAN" || strings.HasPrefix(name, "DEBIAN/") {
			return nil, false
		}
		if body != nil {
			size += int64(len(body)+1023) / 1024
			fmt.Fprintf(&sums, "%x  %s\n", md5.Sum(body), name)
		}
		return body, true
	})
	if err != nil {
		return err
	}
	control, err := tarball(filepath.Join(root, "DEBIAN"), func(name string, body []byte) ([]byte, bool) {
		if name == "control" {
			body = bytes.ReplaceAll(body, []byte("VERSION"), []byte(version))
			body = bytes.ReplaceAll(body, []byte("SIZE"), fmt.Append(nil, size))
		}
		return body, true
	}, "md5sums", sums.String())
	if err != nil {
		return err
	}
	return write(out, func(w io.Writer) error {
		var b bytes.Buffer
		b.WriteString("!<arch>\n")
		for _, f := range []struct {
			name string
			data []byte
		}{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", control}, {"data.tar.gz", data}} {
			fmt.Fprintf(&b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", f.name, time.Now().Unix(), 0, 0, "100644", len(f.data))
			b.Write(f.data)
			if len(f.data)%2 == 1 {
				b.WriteByte('\n')
			}
		}
		_, err := w.Write(b.Bytes())
		return err
	})
}

// tarball packs a folder as root would have it. Each file goes through edit, which may leave it out.
func tarball(root string, edit func(name string, body []byte) ([]byte, bool), more ...string) ([]byte, error) {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	t := tar.NewWriter(z)
	add := func(name string, kind byte, mode int64, body []byte, link string) error {
		h := &tar.Header{Name: "./" + name, Typeflag: kind, Mode: mode, Size: int64(len(body)), Linkname: link, ModTime: time.Now(), Uname: "root", Gname: "root", Format: tar.FormatGNU}
		if kind == tar.TypeDir {
			h.Name = strings.TrimSuffix(h.Name, "/") + "/"
		}
		if err := t.WriteHeader(h); err != nil {
			return err
		}
		_, err := t.Write(body)
		return err
	}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		if name == "." {
			name = ""
		}
		name = filepath.ToSlash(name)
		i, err := e.Info()
		if err != nil || e.Name() == ".DS_Store" {
			return err
		}
		switch {
		case e.IsDir():
			if _, ok := edit(name, nil); !ok {
				return fs.SkipDir
			}
			return add(name, tar.TypeDir, 0o755, nil, "")
		case i.Mode()&fs.ModeSymlink != 0:
			to, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return add(name, tar.TypeSymlink, 0o777, nil, to)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if body == nil {
			body = []byte{}
		}
		mode := int64(0o644)
		if i.Mode()&0o111 != 0 {
			mode = 0o755
		}
		if body, ok := edit(name, body); ok {
			return add(name, tar.TypeReg, mode, body, "")
		}
		return nil
	})
	for i := 0; err == nil && i+1 < len(more); i += 2 {
		err = add(more[i], tar.TypeReg, 0o644, []byte(more[i+1]), "")
	}
	err = cmp.Or(err, t.Close(), z.Close())
	return b.Bytes(), err
}

// ---- checks

// programs looks into everything it is given. Builds for tests let Serifu talk to this computer, and
// their orders come from outside, so none may ever get into a package. Neither may a path that says whose
// computer it was made on.
func programs(paths []string) error {
	seen := 0
	home, _ := os.UserHomeDir()
	owned := func(data []byte) bool {
		return len(home) > 1 && (bytes.Contains(data, []byte(filepath.ToSlash(home)+"/")) || bytes.Contains(data, []byte(home+`\`)))
	}
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte("SERIFU_RIG")) {
				return fmt.Errorf("%s is a build for tests", path)
			}
			if owned(data) {
				return fmt.Errorf("%s contains the path of your own folder", path)
			}
			info, err := buildinfo.Read(bytes.NewReader(data))
			if err != nil {
				return nil // not a Go program
			}
			seen++
			for _, d := range info.Deps {
				if d.Replace != nil && filepath.IsAbs(d.Replace.Path) {
					return fmt.Errorf("%s contains the path %s", path, d.Replace.Path)
				}
			}
			for _, s := range info.Settings {
				if s.Key == "-tags" && slices.Contains(strings.FieldsFunc(s.Value, func(r rune) bool { return r == ',' || r == ' ' }), "rig") {
					return fmt.Errorf("%s was built with the tag rig", path)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if seen == 0 {
		return errors.New("there is no Serifu in there")
	}
	return nil
}

func sizes(paths []string) error {
	var large []string
	for _, p := range paths {
		i, err := os.Stat(p)
		if err != nil {
			return err
		}
		log.Printf("%-28s %.2f MB", filepath.Base(p), float64(i.Size())/1e6)
		if i.Size() > most {
			large = append(large, filepath.Base(p))
		}
	}
	if large != nil {
		return fmt.Errorf("over %d MB: %s", most/1_000_000, strings.Join(large, ", "))
	}
	return nil
}
