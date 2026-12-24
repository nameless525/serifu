//go:build darwin

// Writes the .DS_Store that tells Finder how the window of the disk image looks: its size, the picture
// behind the icons, and where they stand. Finder could write it itself, but then the Finder of whoever
// makes the package has to open windows for it.
//
//	go run ./packaging/mac <mounted image> <its name>
package main

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf16"
)

const wide, high = 600, 420 // background.swift has the same

var places = map[string][2]uint32{"Serifu.app": {150, 170}, "Applications": {450, 170}, "How to install.txt": {300, 330}}

var big = binary.BigEndian

type record struct {
	name, code, kind string
	data             []byte
}

func wideText(s string) []byte {
	var b bytes.Buffer
	binary.Write(&b, big, utf16.Encode([]rune(s)))
	return b.Bytes()
}

// store lays out the records as Finder does: blocks of sizes that are powers of two, in a tree that here
// is a single leaf. Addresses count from the fifth byte and carry the size in their lowest bits.
func store(all []record) ([]byte, error) {
	slices.SortFunc(all, func(a, b record) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.code, b.code))
	})
	var leaf bytes.Buffer
	binary.Write(&leaf, big, []uint32{0, uint32(len(all))})
	for _, r := range all {
		name := wideText(r.name)
		binary.Write(&leaf, big, uint32(len(name)/2))
		leaf.Write(name)
		leaf.WriteString(r.code + r.kind)
		if r.kind == "blob" {
			binary.Write(&leaf, big, uint32(len(r.data)))
		}
		leaf.Write(r.data)
	}
	const head, tree, info, page, end = 0, 32, 2048, 4096, 8192
	if leaf.Len() > end-page {
		return nil, fmt.Errorf("%d bytes are more than one page holds", leaf.Len())
	}
	out := make([]byte, 4+end)
	at := func(n int) []byte { return out[4+n:] }
	big.PutUint32(out, 1)
	copy(at(head), "Bud1")
	for i, v := range []uint32{info, info, info, 0x100C, 0x87, 0x200B, 0} { // where the table of blocks is, how long, and where again
		big.PutUint32(at(4+4*i), v)
	}
	for i, v := range []uint32{2, 0, uint32(len(all)), 1, page} {
		big.PutUint32(at(tree+4*i), v)
	}
	copy(at(page), leaf.Bytes())

	var b bytes.Buffer
	blocks := make([]uint32, 256)
	blocks[0], blocks[1], blocks[2] = info|11, tree|5, page|12
	binary.Write(&b, big, []uint32{3, 0})
	binary.Write(&b, big, blocks)
	binary.Write(&b, big, uint32(1))
	b.WriteString("\x04DSDB")
	binary.Write(&b, big, uint32(1))
	for size := range 32 { // what is free, by size
		if size >= 6 && size <= 10 || size >= 13 && size <= 30 {
			binary.Write(&b, big, []uint32{1, 1 << size})
		} else {
			binary.Write(&b, big, uint32(0))
		}
	}
	copy(at(info), b.Bytes())
	return out, nil
}

const epoch = 2082844800 // from 1904, where the Mac counted from, to 1970

// alias is how Finder remembers a file: by name, by number, and by the volume and its birthday.
func alias(root, volume, file string) ([]byte, error) {
	stat := func(p string) (id uint32, born int64, err error) {
		var s syscall.Stat_t
		err = syscall.Stat(p, &s)
		return uint32(s.Ino), s.Birthtimespec.Sec + epoch, err
	}
	dir, name := filepath.Split(file)
	dir = filepath.Clean(dir)
	_, volumeBorn, err := stat(root)
	folder, _, err2 := stat(filepath.Join(root, dir))
	id, born, err3 := stat(filepath.Join(root, file))
	if err := cmp.Or(err, err2, err3); err != nil {
		return nil, err
	}
	pascal := func(s string, room int) []byte {
		b := make([]byte, room)
		b[0] = byte(copy(b[1:], s))
		return b
	}
	var b bytes.Buffer
	put := func(v any) { binary.Write(&b, big, v) }
	put([]uint32{0})
	put([]uint16{0, 2, 0}) // the length comes last; version 2; a file
	b.Write(pascal(volume, 28))
	put(uint32(volumeBorn))
	b.WriteString("H+")
	put(uint16(5)) // a volume that can be ejected
	put(folder)
	b.Write(pascal(name, 64))
	put([]uint32{id, uint32(born), 0, 0})
	put([]int16{-1, -1})
	put(uint32(0))
	b.Write(make([]byte, 12))
	tag := func(kind uint16, data []byte) {
		put([]uint16{kind, uint16(len(data))})
		b.Write(data)
		if len(data)%2 == 1 {
			b.WriteByte(0)
		}
	}
	long := func(s string) []byte {
		return append(big.AppendUint16(nil, uint16(len(utf16.Encode([]rune(s))))), wideText(s)...)
	}
	tag(0, []byte(filepath.Base(dir)))
	tag(16, big.AppendUint64(nil, uint64(volumeBorn)<<16))
	tag(17, big.AppendUint64(nil, uint64(born)<<16))
	tag(1, big.AppendUint32(nil, folder))
	tag(2, []byte(volume+":"+strings.ReplaceAll(file, "/", ":")))
	tag(14, long(name))
	tag(15, long(volume))
	tag(18, []byte("/"+file))
	tag(19, []byte("/Volumes/"+volume))
	put([]uint16{0xFFFF, 0})
	big.PutUint16(b.Bytes()[4:], uint16(b.Len()))
	return b.Bytes(), nil
}

func plist(inside string) ([]byte, error) {
	cmd := exec.Command("plutil", "-convert", "binary1", "-o", "-", "-")
	cmd.Stdin = strings.NewReader(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` + inside + `</dict></plist>`)
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func look(root, volume string) ([]byte, error) {
	picture, err := alias(root, volume, ".background/background.tiff")
	if err != nil {
		return nil, err
	}
	// The title bar is 28 high and belongs to the window.
	window, err := plist(fmt.Sprintf(`<key>WindowBounds</key><string>{{240, 180}, {%d, %d}}</string>
		<key>ShowStatusBar</key><false/><key>ShowToolbar</key><false/><key>ShowSidebar</key><false/><key>ContainerShowSidebar</key><false/>
		<key>ShowPathbar</key><false/><key>ShowTabView</key><false/><key>PreviewPaneVisibility</key><false/><key>SidebarWidth</key><integer>180</integer>`, wide, high+28))
	if err != nil {
		return nil, err
	}
	icons, err := plist(`<key>viewOptionsVersion</key><integer>1</integer><key>backgroundType</key><integer>2</integer>
		<key>backgroundImageAlias</key><data>` + base64.StdEncoding.EncodeToString(picture) + `</data>
		<key>backgroundColorRed</key><real>0.44</real><key>backgroundColorGreen</key><real>0.5</real><key>backgroundColorBlue</key><real>0.54</real>
		<key>gridOffsetX</key><real>0</real><key>gridOffsetY</key><real>0</real><key>gridSpacing</key><real>100</real>
		<key>arrangeBy</key><string>none</string><key>labelOnBottom</key><true/><key>showIconPreview</key><true/><key>showItemInfo</key><false/>
		<key>textSize</key><real>13</real><key>iconSize</key><real>104</real>
		<key>scrollPositionX</key><real>0</real><key>scrollPositionY</key><real>0</real>`)
	if err != nil {
		return nil, err
	}
	all := []record{{".", "bwsp", "blob", window}, {".", "icvp", "blob", icons}, {".", "icvl", "type", []byte("icnv")}, {".", "vSrn", "long", []byte{0, 0, 0, 1}}}
	for name, p := range places {
		at := big.AppendUint32(big.AppendUint32(nil, p[0]), p[1])
		all = append(all, record{name, "Iloc", "blob", append(at, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0, 0)})
	}
	return store(all)
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("usage: mac <mounted image> <its name>")
	}
	data, err := look(os.Args[1], os.Args[2])
	if err == nil {
		err = os.WriteFile(filepath.Join(os.Args[1], ".DS_Store"), data, 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
}
