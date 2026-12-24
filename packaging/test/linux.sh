#!/bin/bash
# Tries the finished packages on a real Linux, under Xvfb.
#
#   linux.sh <kit>
#
# With the Chrome that is there, and at the end with no browser at all. <kit> is what the first job of the
# workflow made. This installs a package and uses the real library folder: it is for machines that are
# thrown away afterwards.
set -u
here=$(cd "$(dirname "$0")" && pwd)
kit=$(cd "$1" && pwd)
[ "${GITHUB_ACTIONS:-}" ] || { echo "This installs and deletes things for real. It only runs on the machines of the workflow."; exit 1; }
shots=${SHOTS:-$PWD/shots}
mkdir -p "$shots/logs"
export DISPLAY=${DISPLAY:-:99}
rig=$kit/rig-linux
library=${XDG_CONFIG_HOME:-$HOME/.config}/serifu
image="$kit/Serifu for Linux.AppImage"
app=/usr/lib/serifu
pids=()
trap 'for p in "${pids[@]}"; do kill "$p" 2>/dev/null; done' EXIT

now=
step() { now=$1; echo "== $1 ($SECONDS s)"; }
# Whatever may wait forever has a limit, because a job that runs out of time loses its log.
photo() { timeout 20 import -window root "$shots/$(printf %02d "$(($(find "$shots" -name '*.png' | wc -l) + 1))")-$1.png"; }
# The page has painted: a window that is still empty has a handful of colours, a page with pictures thousands.
painted() {
	local w; w=$(xdotool search --onlyvisible --class serifu | tail -1)
	[ "$w" ] || return 1 # without a window, import waits for somebody to click on one
	[ "$(timeout 10 import -window "$w" png:- | identify -format %k png:-)" -gt 2000 ]
}
fail() {
	photo "FAILED-$(tr -cs 'A-Za-z0-9\n' - <<<"$now")" || true
	tail -n 40 "$shots"/logs/*.log 2>/dev/null
	echo "::error::FAILED: $now. $*"
	exit 1
}
must() { "$@" || fail "$*"; }
until_() { # seconds, then a command
	local n=$(($1 * 5)); shift
	while [ $n -gt 0 ]; do "$@" >/dev/null 2>&1 && return 0; sleep 0.2; n=$((n - 1)); done
	fail "waited for: $*"
}
gone() { ! kill -0 "$1" 2>/dev/null; }
page() { curl -fs -m 2 http://127.0.0.1:4649/api/health; }
no_page() { ! page; }
no_browser_left() { ! pgrep -f "user-data-dir=$library"; }

# As a person does. xdotool's own windowclose only tears the window away, and the browser stays.
close_window() {
	timeout 10 xdotool windowactivate --sync "$(xdotool search --onlyvisible --class serifu | tail -1)"
	xdotool key --clearmodifiers alt+F4
}

if ! xdpyinfo >/dev/null 2>&1; then
	Xvfb "$DISPLAY" -screen 0 1440x900x24 >"$shots/logs/xvfb.log" 2>&1 &
	pids+=($!)
	until_ 10 xdpyinfo
	openbox >/dev/null 2>&1 &
	pids+=($!)
fi

source_on() {
	"$rig/source" serve "$kit/rig/film" >>"$shots/logs/source.log" 2>&1 &
	source=$!
	pids+=($source)
	until_ 10 curl -fs -m 2 http://127.0.0.1:47190/episodes
}
drive() { SHOTS="$shots" SCREEN="import -window root" timeout -k 5 240 node "$here/drive.mjs" 9333 "$@" || { now="driving: $*"; fail "see above"; }; }
start() { # name, program...
	local name=$1; shift
	"$@" >>"$shots/logs/$name.log" 2>&1 &
	serifu=$!
	pids+=($serifu)
}

step "the desktop files are right"
must dpkg-deb --info "$kit"/serifu_*_amd64.deb
rm -rf squashfs-root
chmod +x "$image" # a download loses this, and How to install says so
timeout 60 "$image" --appimage-extract >/dev/null || fail "the AppImage does not unpack"
must desktop-file-validate squashfs-root/usr/share/applications/serifu.desktop
appstreamcli validate --no-net squashfs-root/usr/share/metainfo/app.serifu.Serifu.metainfo.xml || echo "   (only a warning)"

step "the .deb installs"
sudo dpkg -i "$kit"/serifu_*_amd64.deb >"$shots/logs/dpkg.log" 2>&1 || sudo apt-get -qy -f install >>"$shots/logs/dpkg.log" 2>&1 || fail "$(cat "$shots/logs/dpkg.log")"
must test -x /usr/bin/serifu
must desktop-file-validate /usr/share/applications/serifu.desktop
$app/tools/ffmpeg -version | head -1

step "the installed one opens"
start deb serifu
until_ 20 page
until_ 20 xdotool search --onlyvisible --class serifu
sleep 1
photo deb-at-once
until_ 25 painted
sleep 2
photo deb
xprop -id "$(xdotool search --onlyvisible --class serifu | tail -1)" WM_CLASS _NET_WM_NAME
curl -fs -m 10 http://127.0.0.1:4649/titles.txt | grep -q 'Open Database License' || fail "it does not give out its catalogue, as Licences.txt says"
step "it ends with its window"
close_window
until_ 20 gone $serifu
until_ 5 no_page
until_ 10 no_browser_left

step "the AppImage opens"
start appimage "$image"
until_ 30 page
until_ 20 xdotool search --onlyvisible --class serifu
until_ 25 painted
sleep 2
photo appimage
close_window
until_ 20 no_page
until_ 10 no_browser_left

step "a build for tests, with the made-up source"
sudo cp "$rig/serifu" $app/serifu
sudo cp "$rig/tools/ani-cli" $app/tools/ani-cli
source_on
start rig env SERIFU_RIG=1 SERIFU_RIG_PORT=9333 serifu
until_ 20 page
drive welcome home search show play full download
step "mistakes in a search, without AniList"
sudo cp /etc/hosts "$shots/logs/hosts"
echo "127.0.0.1 graphql.anilist.co" | sudo tee -a /etc/hosts >/dev/null
sleep 6 # so long a name is remembered
drive typos
sudo cp "$shots/logs/hosts" /etc/hosts
step "the source is gone"
kill $source
drive offline
source_on
drive slow
step "a second start joins the first"
start second env SERIFU_RIG=1 serifu
sleep 3
photo second-start
step "closing while something is downloading"
close_window
sleep 3
photo closed-while-downloading
kill $serifu 2>/dev/null
sleep 1
pkill -TERM -x serifu
until_ 20 no_page

step "what was downloaded is still there after a new start"
start again env SERIFU_RIG=1 SERIFU_RIG_PORT=9333 serifu
until_ 20 page
drive again
kill $serifu
until_ 20 no_page

step "without a browser it says what it needs"
sudo rm -f /usr/bin/google-chrome* /usr/bin/chromium* /usr/bin/microsoft-edge* /usr/bin/firefox* /usr/local/bin/chrom* /snap/bin/firefox /snap/bin/chromium
kill $source # what was downloading would go on, and this one may not ask 127.0.0.1
start alone serifu
until_ 30 grep -q 'none was found' "$shots/logs/alone.log"
sleep 1
photo no-browser
pkill -x xmessage; pkill -x zenity
until_ 90 gone $serifu

step "removing the package leaves the library"
sudo dpkg -r serifu >>"$shots/logs/dpkg.log" 2>&1 || fail "$(tail -5 "$shots/logs/dpkg.log")"
must test ! -e /usr/lib/serifu
must test ! -e /usr/share/applications/serifu.desktop
must test -e "$library/library.json"
echo "All of it works."
