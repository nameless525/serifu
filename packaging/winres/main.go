// Writes what Windows wants to know about Serifu.exe, its icon, version and manifest, as an object
// file. Go links any .syso that lies in the folder of the package it builds.
//
//	go run ./packaging/winres -version 0.4.0 -icon Serifu.ico -o cmd/serifu-app/rsrc_windows_amd64.syso
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Kinds of resources, by the numbers Windows gave them.
const (
	kindIcon     = 3
	kindGroup    = 14
	kindVersion  = 16
	kindManifest = 24
	english      = 0x409
)

const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="Serifu.Serifu" version="%s" processorArchitecture="*"/>
  <description>Serifu</description>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
    <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
  </application></compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
  </windowsSettings></application>
</assembly>
`

type resource struct {
	kind, id, lang uint32
	data           []byte
}

func words(s string) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, append(utf16.Encode([]rune(s)), 0))
	return b.Bytes()
}

func pad(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// block is one entry of the version resource: a name, a value, and entries inside it. Text counts its
// length in letters, everything else in bytes.
func block(name string, text bool, value []byte, inside ...[]byte) []byte {
	var b bytes.Buffer
	size, kind := len(value), uint16(0)
	if text {
		size, kind = size/2, 1
	}
	binary.Write(&b, binary.LittleEndian, []uint16{0, uint16(size), kind})
	b.Write(words(name))
	pad(&b)
	b.Write(value)
	for _, i := range inside {
		pad(&b)
		b.Write(i)
	}
	binary.LittleEndian.PutUint16(b.Bytes(), uint16(b.Len()))
	return b.Bytes()
}

// number is "0.4.0" as four numbers. What follows a dash is left out.
func number(version string) (n [4]uint16, err error) {
	version, _, _ = strings.Cut(version, "-")
	parts := strings.Split(version, ".")
	if len(parts) > 4 {
		return n, errors.New("a version has four numbers at most")
	}
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return n, fmt.Errorf("%q is not a version", version)
		}
		n[i] = uint16(v)
	}
	return n, nil
}

func versionInfo(version string, n [4]uint16) []byte {
	var fixed bytes.Buffer
	high, low := uint32(n[0])<<16|uint32(n[1]), uint32(n[2])<<16|uint32(n[3])
	binary.Write(&fixed, binary.LittleEndian, []uint32{0xFEEF04BD, 0x10000, high, low, high, low, 0x3F, 0, 0x40004, 1, 0, 0, 0})
	var texts [][]byte
	for _, t := range [][2]string{
		{"CompanyName", "Serifu"}, {"FileDescription", "Serifu"}, {"FileVersion", version}, {"InternalName", "Serifu"},
		{"OriginalFilename", "Serifu.exe"}, {"ProductName", "Serifu"}, {"ProductVersion", version},
	} {
		texts = append(texts, block(t[0], true, words(t[1])))
	}
	return block("VS_VERSION_INFO", false, fixed.Bytes(),
		block("StringFileInfo", true, nil, block("040904B0", true, nil, texts...)),
		block("VarFileInfo", true, nil, block("Translation", false, []byte{0x09, 0x04, 0xB0, 0x04})))
}

// icons takes an .ico apart: every size becomes a resource, and the group lists them.
func icons(ico []byte) ([]resource, error) {
	le := binary.LittleEndian
	if len(ico) < 6 || le.Uint32(ico) != 1<<16 {
		return nil, errors.New("not an icon")
	}
	n := int(le.Uint16(ico[4:]))
	group := bytes.NewBuffer(slices.Clone(ico[:6]))
	var out []resource
	for i := range n {
		if len(ico) < 22+16*i {
			return nil, errors.New("the icon ends early")
		}
		e := ico[6+16*i:][:16]
		size, at := le.Uint32(e[8:]), le.Uint32(e[12:])
		if uint64(at)+uint64(size) > uint64(len(ico)) {
			return nil, errors.New("the icon ends early")
		}
		group.Write(e[:12])
		binary.Write(group, le, uint16(i+1))
		out = append(out, resource{kindIcon, uint32(i + 1), english, ico[at:][:size]})
	}
	return append(out, resource{kindGroup, 1, english, group.Bytes()}), nil
}

// section lays out the tree that Windows expects, kind over id over language, and says where in it
// addresses stand that the linker has to move.
func section(all []resource) (data []byte, moves []uint32) {
	le := binary.LittleEndian
	slices.SortFunc(all, func(a, b resource) int { return int(a.kind<<16|a.id) - int(b.kind<<16|b.id) })
	var kinds []uint32
	for _, r := range all {
		if !slices.Contains(kinds, r.kind) {
			kinds = append(kinds, r.kind)
		}
	}
	dir := func(n int) []byte { // a table of n entries, all by number
		b := make([]byte, 16)
		le.PutUint16(b[14:], uint16(n))
		return b
	}
	const table, entry, leaf = 16, 8, 16
	ids := table + entry*len(kinds)
	langs := ids + table*len(kinds) + entry*len(all)
	leaves := langs + (table+entry)*len(all)
	blobs := leaves + leaf*len(all)
	const deeper = 1 << 31

	var top, second, third, ends, body bytes.Buffer
	top.Write(dir(len(kinds)))
	at := 0
	for _, k := range kinds {
		binary.Write(&top, le, []uint32{k, uint32(ids+second.Len()) | deeper})
		n := 0
		for _, r := range all[at:] {
			if r.kind == k {
				n++
			}
		}
		second.Write(dir(n))
		for _, r := range all[at : at+n] {
			binary.Write(&second, le, []uint32{r.id, uint32(langs+third.Len()) | deeper})
			third.Write(dir(1))
			binary.Write(&third, le, []uint32{r.lang, uint32(leaves + ends.Len())})
			moves = append(moves, uint32(leaves+ends.Len()))
			binary.Write(&ends, le, []uint32{uint32(blobs + body.Len()), uint32(len(r.data)), 0, 0})
			body.Write(r.data)
			for body.Len()%8 != 0 {
				body.WriteByte(0)
			}
		}
		at += n
	}
	return slices.Concat(top.Bytes(), second.Bytes(), third.Bytes(), ends.Bytes(), body.Bytes()), moves
}

// object wraps the section in the least that a linker takes for an object file.
func object(all []resource) []byte {
	le := binary.LittleEndian
	data, moves := section(all)
	const head, sect, move, symbol = 20, 40, 10, 18
	moveAt := head + sect + len(data)
	symbolAt := moveAt + move*len(moves)
	var b bytes.Buffer
	binary.Write(&b, le, []uint16{0x8664, 1})
	binary.Write(&b, le, []uint32{0, uint32(symbolAt), 1})
	binary.Write(&b, le, []uint16{0, 0})
	b.WriteString(".rsrc\x00\x00\x00")
	binary.Write(&b, le, []uint32{0, 0, uint32(len(data)), head + sect, uint32(moveAt), 0})
	binary.Write(&b, le, []uint16{uint16(len(moves)), 0})
	binary.Write(&b, le, uint32(0x40000040)) // data, to be read
	b.Write(data)
	for _, m := range moves {
		binary.Write(&b, le, []uint32{m, 0})
		binary.Write(&b, le, uint16(3)) // an address counted from where the program is loaded
	}
	b.WriteString(".rsrc\x00\x00\x00")
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, []uint16{1, 0})
	b.Write([]byte{3, 0})
	binary.Write(&b, le, uint32(4)) // no long names
	return b.Bytes()
}

func build(version string, ico []byte) ([]byte, error) {
	n, err := number(version)
	if err != nil {
		return nil, err
	}
	all, err := icons(ico)
	if err != nil {
		return nil, err
	}
	dotted := fmt.Sprintf("%d.%d.%d.%d", n[0], n[1], n[2], n[3])
	return object(append(all, resource{kindVersion, 1, english, versionInfo(version, n)},
		resource{kindManifest, 1, english, fmt.Appendf(nil, manifest, dotted)})), nil
}

func main() {
	log.SetFlags(0)
	version := flag.String("version", "0.0.0", "the version to show")
	icon := flag.String("icon", "", "an .ico file")
	out := flag.String("o", "rsrc_windows_amd64.syso", "the file to write")
	flag.Parse()
	ico, err := os.ReadFile(*icon)
	if err != nil {
		log.Fatal(err)
	}
	data, err := build(*version, ico)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
}
