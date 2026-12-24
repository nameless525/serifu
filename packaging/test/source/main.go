// A made-up source of episodes for the tests of the finished packages, all on this computer.
//
//	source patch <ani-cli> <out>    a copy of the script that asks here and nowhere else
//	source film <folder> <ffmpeg>   draws the film that every episode is
//	source serve <folder>           serves both, until it is stopped
//
// Only the three functions that find things are replaced. The rest of ani-cli runs as it is.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	episodes = 6
	seconds  = 90
	site     = "127.0.0.1:47190" // answers what ani-cli asks
	server   = "127.0.0.1:47191" // has the videos
)

// The shows have to exist, because their names and pictures come from AniList: the first of those that a
// new Serifu suggests, and one that drive.mjs searches for.
const shows = "al:153518:made-up:0\tDelicious in Dungeon\nal:1:made-up:1\tCowboy Bebop\n"

const functions = `
# From here to the end of the comment, a test: everything is found on this computer.
made_up() { $curl_exe -sL -A "$agent" --max-time 10 -w ' %{http_code}' "$@" | sed '$s/ 200$//'; }
NAME_search() { made_up "http://` + site + `/search" --get --data-urlencode "q=$1"; }
NAME_episodes() { made_up "http://` + site + `/episodes?of=$1"; }
NAME_media() {
	mal_id=$anime_id
	links=$(made_up "http://` + site + `/servers?ep=$1&kind=$2" | while IFS='|' read -r _name _url _sub; do
		_list=$(made_up -H "Origin: http://` + site + `" -H "Referer: http://` + site + `/" "$_url" | tr -d '\r')
		_all=$(printf "%s\n" "$_list" | sed -n '/^#EXT-X-STREAM-INF/{s/.*RESOLUTION=[0-9]*x\([0-9]*\).*/\1p/;N;s/\n/ >/;p;}' | sed "s|>|>${_url%/*}/|")
		[ -n "$_all" ] || _all="default >$_url"
		printf "%s\n" "$_all" | while IFS= read -r _line; do
			printf '%s %s %s|http://` + site + `/|http://` + site + `|1||%s\n' "${_line%% *}" "$_name" "${_line#* }" "$_sub"
		done
	done | sort -s -k 1,1nr)
	[ -n "$links" ]
}
# The end of the test.

`

func patch(from, to string) error {
	script, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	text := string(script)
	name := regexp.MustCompile(`(?m)^(\w+)_episodes\(\)`).FindStringSubmatch(text)
	head, tail, ok := strings.Cut(text, "\n# setup\n")
	if name == nil || !ok || !strings.Contains(text, "\n"+name[1]+"_search()") || !strings.Contains(text, "\n"+name[1]+"_media()") {
		return fmt.Errorf("ani-cli has changed: the functions to replace are not where they were")
	}
	// No other address may be left in what runs.
	tail = regexp.MustCompile(`(?m)^(\w+_base)=.*$`).ReplaceAllString(tail, `$1="http://`+site+`"`)
	return os.WriteFile(to, []byte(head+"\n"+strings.ReplaceAll(functions, "NAME", name[1])+"# setup\n"+tail), 0o755)
}

// film draws a clock on moving colours, in two sizes. The second server has it encrypted.
func film(dir, ffmpeg string) error {
	key := []byte("only-for-a-test!")
	for _, name := range []string{"plain", "locked"} {
		for _, high := range []int{360, 720} {
			out := filepath.Join(dir, name, fmt.Sprint(high))
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=%dx%d:r=24:d=%d", high*16/9, high, seconds),
				"-f", "lavfi", "-i", fmt.Sprintf("sine=f=330:b=4:d=%d", seconds), "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-g", "48", "-b:v", fmt.Sprint(high*2, "k"),
				"-c:a", "aac", "-b:a", "96k", "-ac", "2", "-f", "hls", "-hls_time", "4", "-hls_playlist_type", "vod", "-hls_segment_filename", filepath.Join(out, "%03d.ts")}
			if name == "locked" {
				info := filepath.Join(dir, "key.info")
				if err := os.WriteFile(filepath.Join(out, "key"), key, 0o644); err != nil {
					return err
				}
				if err := os.WriteFile(info, []byte("key\n"+filepath.Join(out, "key")+"\n"), 0o644); err != nil {
					return err
				}
				args = append(args, "-hls_key_info_file", info)
			}
			cmd := exec.Command(ffmpeg, append(args, filepath.Join(out, "list.m3u8"))...)
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return err
			}
		}
		master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1700000,RESOLUTION=1280x720\n720/list.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=640x360\n360/list.m3u8\n"
		if err := os.WriteFile(filepath.Join(dir, name, "all.m3u8"), []byte(master), 0o644); err != nil {
			return err
		}
	}
	var vtt strings.Builder
	vtt.WriteString("WEBVTT\n\n")
	for t := 1; t < seconds-3; t += 3 {
		fmt.Fprintf(&vtt, "00:%02d:%02d.000 --> 00:%02d:%02d.600\nThis is line %d of the test.\n\n", t/60, t%60, (t+2)/60, (t+2)%60, t/3+1)
	}
	return os.WriteFile(filepath.Join(dir, "lines.vtt"), []byte(vtt.String()), 0o644)
}

func serve(dir string) error {
	logged := func(name string, h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %s", name, r.URL)
			h.ServeHTTP(w, r)
		})
	}
	find := http.NewServeMux()
	find.HandleFunc("GET /search", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, shows)
	})
	find.HandleFunc("GET /episodes", func(w http.ResponseWriter, r *http.Request) {
		for n := range episodes {
			fmt.Fprintln(w, n+1)
		}
	})
	find.HandleFunc("GET /servers", func(w http.ResponseWriter, r *http.Request) {
		for _, s := range []string{"First|plain", "Second|locked"} {
			name, kind, _ := strings.Cut(s, "|")
			fmt.Fprintf(w, "%s|http://%s/%s/%s/all.m3u8|http://%s/lines.vtt\n", name, server, r.FormValue("ep"), kind, server)
		}
	})
	files := http.FileServer(http.Dir(dir))
	videos := http.NewServeMux()
	videos.Handle("GET /lines.vtt", files)
	videos.HandleFunc("GET /{ep}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("ep") == "3" && strings.HasSuffix(r.URL.Path, ".ts") {
			time.Sleep(4 * time.Second) // the episode that is still on its way when someone closes the window
		}
		r.URL.Path = "/" + r.PathValue("rest")
		files.ServeHTTP(w, r)
	})
	end := make(chan error)
	go func() { end <- http.ListenAndServe(site, logged("site", find)) }()
	go func() { end <- http.ListenAndServe(server, logged("server", videos)) }()
	return <-end
}

func main() {
	log.SetFlags(log.Ltime)
	var err error
	switch a := os.Args[1:]; {
	case len(a) == 3 && a[0] == "patch":
		err = patch(a[1], a[2])
	case len(a) == 3 && a[0] == "film":
		err = film(a[1], a[2])
	case len(a) == 2 && a[0] == "serve":
		err = serve(a[1])
	default:
		log.Fatal("see the top of packaging/test/source/main.go")
	}
	if err != nil {
		log.Fatal(err)
	}
}
