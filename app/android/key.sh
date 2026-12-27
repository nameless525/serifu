#!/bin/sh
# Makes the key that the Android app is signed with: app/android/key.sh <folder>
#
# Once, and never again. An app can only be updated by one with the same key, so whoever loses it has to ask
# everybody to remove the app first. Keep a copy of the folder somewhere safe, and out of every repository.
set -eu
[ $# = 1 ] || { sed -n '2,5s/^# \{0,1\}//p' "$0"; exit 2; }
[ ! -e "$1/key.p12" ] || { echo "There is a key already: $1/key.p12" >&2; exit 1; }
umask 077
mkdir -p "$1"
head -c 32 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' > "$1/password.txt"
keytool -genkeypair -keystore "$1/key.p12" -storetype PKCS12 -storepass:file "$1/password.txt" -alias serifu \
	-keyalg RSA -keysize 4096 -validity 20000 -dname "CN=Serifu" 2>/dev/null
