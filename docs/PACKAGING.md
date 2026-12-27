# Making a release

Someone gets one file in a chat, opens it, and watches. `SPEC.md`, section 15, says what each package has to be.

1. **Set the version.** `VERSION` in the `Makefile`. Everything else takes it from there.
2. **Push to the repository.** The workflow *packages* builds everything on Ubuntu, then installs and uses it on a real Windows and a real Linux. It takes about 15 minutes. Wait until it is green, and look at the pictures in *shots-windows* and *shots-linux*: a test can't see that something is ugly.
3. **Get the packages** for Windows and Linux, with the number of the green run. Without a number, gh takes the newest, green or not:

       gh run list --branch main --status success
       gh run download <number> -n packages -D dist/packages

4. **Make the one for the Mac** on a Mac. The first line takes less than a minute and is only needed once for each version of ffmpeg:

       packaging/ffmpeg/build.sh darwin-universal dist/parts/ffmpeg/darwin-universal
       make web dmg

5. **Make the apps for phones** on the same Mac. The one for Android has to be signed with the same key every time, see below:

       make web phones

6. **Put them on the Releases page**, at the commit they were built from. The words after `#` are what the page shows:

       gh release create v0.7.0 --target <commit> --title "Serifu 0.7.0" "dist/packages/Serifu for Windows.zip#Serifu for Windows.zip" …

7. **Send them.** Whoever gets one on Windows sees "Windows protected your PC" and on a Mac "can't be opened". `How to install.txt` says what to press. Serifu is not signed, and nothing in it tries to get around that.

Never send anything called *kit*: those builds take orders from outside. `make packages` fails when one of them gets into a package, and when a package is over 10 MB.

# The apps for phones

`SPEC.md`, section 17, says how they work. `make android` needs the Android SDK with build tools, the platform 36 and the NDK, and Java 17 or later; `make iphone` needs a Mac with Xcode. Both first build ffmpeg's libraries, which takes a minute and is only needed once. Neither uses Gradle or an Xcode project: `app/android/build.sh` and `app/ios/build.sh` show every step.

- **The key for Android.** Android only lets a new version replace an old one when both are signed with the same key. Make it once with `app/android/key.sh "$HOME/Library/Application Support/serifu-signing"` (or somewhere else, and set `SIGNING`). **Keep a copy of that folder in a safe place, and never put it into the repository or the workflow.** Whoever loses it can't update the app any more: everybody has to remove it and install the new one, and their library goes with it. Whoever finds it can make an "update" of Serifu. Without a key `make android` stops. With `THROWAWAY=1`, as in the workflow, it signs with one that is thrown away; never give that file to anyone.
- **The iPhone's app isn't signed.** Apple only lets people install what a paid developer account has signed, or what they sign with an Apple ID of their own. The README says how that goes.
- **For tests**, `TRY=1 app/android/build.sh …` makes a build that can be debugged and takes the made-up source of `packaging/test`. With `adb reverse tcp:47190 tcp:47190` (and 47191) a phone finds it on this computer. `go run packaging/phone/try.go android 5210` shows the page as the app has it, in a browser.

# On your own computer

    make packages       # what this computer can make, into dist/packages
    make windows        # one of them: windows, dmg, deb, appimage
    make fetch-parts    # the ffmpegs for Windows and Linux, from the last green run of the workflow
    make packages DIST=/some/folder     # leaves dist alone
    make test-own       # ani-cli in Serifu's own shell, as on Windows and on phones

A Mac makes all but the AppImage, which needs `mksquashfs`. `make windows` needs `makensis`. The page is taken as it was last built, so run `make web` first.

The program for Windows has to be built with `-modfile`, as the `Makefile` does it: that brings in the corrected shell library (`packaging/phone/shell.go`). Without it everything still works, but ani-cli runs in busybox, and each lookup takes seconds longer.

# What is where

| | |
|---|---|
| `packaging/parts.txt` | what is fetched, from where, and its sum. ani-cli is fetched fresh, with the checks Serifu makes itself |
| `packaging/ffmpeg` | builds the small ffmpeg |
| `packaging/draw` | draws the icon and the installer's button. The Mac's icon comes from `app/icon` |
| `packaging/winres` | icon, version and manifest of `Serifu.exe`, linked in as a `.syso` |
| `packaging/windows/installer.nsi` | the setup and the uninstaller |
| `packaging/mac` | the window of the disk image: `background.swift` draws it, `main.go` writes the `.DS_Store` |
| `packaging/linux` | desktop files, AppStream data, and what dpkg wants to know |
| `packaging/pack` | fetches parts, joins licences, writes the zip and the .deb, checks the result |
| `packaging/phone` | `shell.go` corrects the shell library that the phone apps are built with, `try.go` shows their page in a browser |
| `app/android`, `app/ios` | the apps for phones and how they are built |
| `packaging/licences` | the texts that go into `Licences.txt` |
| `packaging/titles` | makes the catalogue of titles, `internal/find/titles.txt`, from anime-offline-database |
| `internal/data` | knows where the page and the catalogue are: in the program, or beside it on the Mac |
| `packaging/test` | the tests on real machines: `windows.ps1`, `linux.sh`, `drive.mjs` that uses the page, and `source`, a made-up source of episodes |

# Worth knowing

- **Room.** The Mac package is the largest, because it holds the program twice, for Apple silicon and for Intel. So the page and the catalogue are not in the program there, but once in `Contents/Resources`, as `page.zip` and `titles.txt`. The program is built with the tag `apart` and knows the size and the sum of both. If one is missing or another one, Serifu says so and doesn't start. The signature covers them. Everywhere else, also after a plain `make`, both are in the program.
- **The catalogue's licence** (ODbL) lets everybody use it who gets Serifu. `Licences.txt` says so, and Serifu gives it out at `/titles.txt`. Keep both when something changes here, and the week in `licences/start.txt` right.
- **A new ani-cli** needs nothing. If the test says that its functions are not where they were, look at `patch` in `packaging/test/source`.
- **A new busybox or AppImage runtime**: change the address and the sum in `parts.txt`, and the version in `licences/start.txt`. busybox also lies in `packaging/kept`, because its site turns away the machines of the workflow. Put the new one there too.
- **WebView2's setup** has no sum, because Microsoft replaces it now and then. The test on Windows checks who signed it.
- **makensis on a Mac** crashes without a UTF-8 locale. The Makefile sets one.
- **The names both sides know**: the window's class `Serifu`, `WM_CLOSE` with `0x5E1F` to close without a question, the AppUserModelID `Serifu.Serifu`, and `Serifu.exe --forget library,downloads` for the uninstaller. They are at the top of `installer.nsi` and in `cmd/serifu-app`.
- **The uninstaller** deletes by name what the setup installed, and nothing in the library or among the films. That is done by `--forget`, which knows what Serifu wrote.
