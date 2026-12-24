# Tries the finished packages on a real Windows, as the person would who got them in a chat.
#
#   windows.ps1 window    <kit>   the program alone, before there is an installer around it
#   windows.ps1 installer <kit>   the setup, each page of it, and the installed Serifu
#
# <kit> is what the first job of the workflow made: "Serifu for Windows.zip", setup-<dpi>.exe to look at,
# and in rig\ a build of Serifu.exe that takes orders, the made-up source with its film, and an ani-cli
# that asks only that. This uses the real library folder and the real registry: it is for machines that
# are thrown away afterwards.
param($What, $Kit)
. "$PSScriptRoot\screen.ps1"
if (-not $env:GITHUB_ACTIONS) { throw 'This installs, removes and deletes things for real. It only runs on the machines of the workflow.' }
$Kit = (Resolve-Path $Kit).Path
$rig = "$Kit\rig"
$dir = "$env:LOCALAPPDATA\Programs\Serifu"
$library = "$env:LOCALAPPDATA\Serifu"
$films = "$env:USERPROFILE\Videos\Serifu"
$logs = New-Item -ItemType Directory -Force "$Shots\logs"
$env:SCREEN = "pwsh -NoProfile -File `"$PSScriptRoot\shot.ps1`""

function Start-Source {
	$script:source = Start-Process "$rig\source.exe" "serve `"$rig\film`"" -PassThru -WindowStyle Hidden -RedirectStandardError "$logs\source-$(Get-Date -f HHmmss).log"
	[void](Until 'the made-up source' 10 { try { Invoke-WebRequest http://127.0.0.1:47190/episodes -TimeoutSec 1 } catch {} })
}
function Stop-Source { Stop-Process -Id $source.Id -Force; $source.WaitForExit() }

# Starts a build for tests. Orders go to port 4700, the page can be driven through 9333.
function Start-Rig($exe) {
	$env:SERIFU_RIG = '4700'; $env:SERIFU_RIG_PORT = '9333'
	$script:serifu = Start-Process $exe -PassThru
	Remove-Item env:SERIFU_RIG, env:SERIFU_RIG_PORT
}
function Order($line) {
	$c = New-Object System.Net.Sockets.TcpClient '127.0.0.1', 4700
	try {
		$c.ReceiveTimeout = 20000
		$s = $c.GetStream()
		$b = [Text.Encoding]::UTF8.GetBytes("$line`n"); $s.Write($b, 0, $b.Length)
		(New-Object IO.StreamReader $s).ReadLine()
	} finally { $c.Close() }
}
function Drive { node "$PSScriptRoot\drive.mjs" 9333 @args; if ($LASTEXITCODE) { Keep-Logs; exit 1 } }
function Keep-Logs {
	Copy-Item "$library\serifu.log" "$logs\serifu.log" -ErrorAction SilentlyContinue
	if (Test-Path "$library\serifu.log") { Write-Host '--- serifu.log'; Get-Content "$library\serifu.log" -Tail 60; Write-Host '---' }
}
# What runs of Serifu, and of what it starts.
function Alive { Get-Process Serifu, busybox, ffmpeg -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne $PID } }

# What stands in the window until the page does. $slow makes the start take so many milliseconds longer.
function See-Mark($exe, $name, $slow, $times, $size) {
	$env:SERIFU_RIG_SLOW = $slow
	$clock = [Diagnostics.Stopwatch]::StartNew()
	Start-Rig $exe
	Remove-Item env:SERIFU_RIG_SLOW
	$words = @()
	foreach ($t in $times) {
		if ($size -and $clock.ElapsedMilliseconds -lt 5000 -and $t -gt 5000) {
			Start-Sleep -Milliseconds ([Math]::Max(0, 5000 - $clock.ElapsedMilliseconds))
			Write-Host "   size: $(Order "size $size")"
		}
		Start-Sleep -Milliseconds ([Math]::Max(0, $t - $clock.ElapsedMilliseconds))
		$at = $clock.ElapsedMilliseconds
		Shot "$name-$t"
		$mark = try { (Order 'state' | ConvertFrom-Json).mark } catch { "no answer: $($_.Exception.Message)" }
		Write-Host "   picture at $at ms, mark '$mark'"
	}
	[void](Until 'the first paint' 40 { (Get-Content "$library\serifu.log" -Raw -ErrorAction SilentlyContinue) -match 'first paint' })
	Shot "$name-painted"
	[void](Until 'the mark to go' 20 { (Order 'state' | ConvertFrom-Json).mark -eq '' })
	Must (-not (Select-String -Quiet 'no word of a first paint' "$library\serifu.log")) 'the log has "no word of a first paint"'
}
function Start-Afresh { Close-Serifu 0x5E1F; Keep-Logs; Move-Item "$library\serifu.log" "$logs\$($args[0]).log" -Force }

# The window, with everything a person does in it. $exe is a build for tests, its tools beside it.
function Use-Serifu($exe) {
	Step 'the window opens' {
		Start-Rig $exe
		$w = Until 'the window' 20 { Window 'Serifu' }
		Shot 'window-at-once'
		Start-Sleep -Milliseconds 250; Shot 'window-soon'
		Start-Sleep -Milliseconds 700; Shot 'window-later'
		foreach ($o in 'state', 'bar', 'windows', 'front') { Write-Host "   $o`: $(Order $o)" }
	}
	Drive welcome home search show play
	Step 'the title bar of the player' {
		Start-Sleep -Milliseconds 600
		Write-Host "   $(Order "frame $Shots\player-frame.png") $(Order 'bar')"
	}
	Drive full download
	Step 'without AniList' {
		$script:names = "$env:windir\System32\drivers\etc\hosts"
		Copy-Item $names "$env:TEMP\hosts-before"
		Add-Content $names "`r`n127.0.0.1 graphql.anilist.co"
		ipconfig /flushdns | Out-Null
	}
	Drive typos
	Step 'AniList is back' { Copy-Item "$env:TEMP\hosts-before" $names -Force; ipconfig /flushdns | Out-Null }
	Step 'the frame of the window' {
		Write-Host "   $(Order 'bar')"
		Write-Host "   $(Order "frame $Shots\frame.png") $(Order "print $Shots\print.png")"
	}
	Step 'the source is gone' { Stop-Source }
	Drive offline
	Start-Source
	Drive slow
	Step 'closing asks first, because something is downloading' {
		$w = Window 'Serifu'
		[void][Win]::PostMessage($w, 0x10, [IntPtr]::Zero, [IntPtr]::Zero)
		$q = Until 'the question' 10 { $s = Order 'sheet'; if ($s -match 'Keep downloading') { $s } }
		Write-Host "   $q"
		Start-Sleep -Milliseconds 400
		Shot 'question'
		Write-Host "   $(Order 'answer Keep downloading')"
		Start-Sleep -Milliseconds 800
		Must (Window 'Serifu') 'the window is gone although it should keep downloading'
	}
	Step 'a second start brings the first forward' {
		$n = Start-Process notepad -PassThru
		Start-Sleep 1
		$second = Start-Process $exe -PassThru
		Must ($second.WaitForExit(8000)) 'the second one stays'
		Start-Sleep -Milliseconds 500
		Write-Host "   $(Order 'front')"
		Shot 'second-start'
		Must (@([Win]::Tops() | Where-Object { [Win]::Class($_) -eq 'Serifu' }).Count -eq 1) 'there are two windows'
		Stop-Process -Id $n.Id -Force -ErrorAction SilentlyContinue
	}
}
function Close-Serifu($wparam) {
	Must (Test-Path "$library\window\EBWebView\lockfile") 'the browser part has no lockfile while Serifu runs'
	[void][Win]::PostMessage((Window 'Serifu'), 0x10, [IntPtr]$wparam, [IntPtr]::Zero)
	$began = Get-Date
	[void](Until 'Serifu to end' 12 { $serifu.HasExited })
	Write-Host ("   gone after {0:n1} s" -f ((Get-Date) - $began).TotalSeconds)
	[void](Until 'the lockfile to go' 10 { -not (Test-Path "$library\window\EBWebView\lockfile") })
	Write-Host ("   browser part gone after {0:n1} s" -f ((Get-Date) - $began).TotalSeconds)
	[void](Until 'everything that Serifu started to end' 10 { -not (Alive) })
}

# ---- the setup

$listing = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Serifu'
$start = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Serifu.lnk"
$desktop = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Serifu.lnk'

function Open-Setup($file, $name) {
	Start-Process $file
	$script:w = Until 'the window of the setup' 20 { Window '#32770' 'Serifu' }
	Start-Sleep -Milliseconds 700
	Shot $name
	Write-Host "   $(Words $w)"
}
function Until-Page($words, $seconds = 60) {
	[void](Until "the page with '$words'" $seconds { (Words $w) -match $words })
	Start-Sleep -Milliseconds 350
	Write-Host "   $(Words $w)"
}
function Setup-Closed { [void](Until 'the setup to close' 15 { -not (Window '#32770' 'Serifu') }) }
# With the X, unless the window is so large here that its top is out of sight.
function Close-Setup {
	$r = New-Object Win+Rect
	[void][Win]::GetWindowRect($w, [ref]$r)
	if ($r.T -ge 0) { Click ($r.R - 24) ($r.T + 14) } else { [void][Win]::PostMessage($w, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) }
	Setup-Closed
}
function Install-Silently {
	$p = Start-Process $setup '/S' -PassThru -Wait
	Must ($p.ExitCode -eq 0) "exit code $($p.ExitCode)"
}
function Check-Installed {
	foreach ($f in 'Serifu.exe', 'Uninstall.exe', 'Licences.txt', 'tools\ani-cli', 'tools\busybox.exe', 'tools\ffmpeg.exe') { Must (Test-Path "$dir\$f") "$f is not there" }
	Must ((Get-ItemProperty $listing).DisplayVersion -eq (Get-Item "$dir\Serifu.exe").VersionInfo.ProductVersion) 'the version in Settings > Apps is not that of the program'
	Must (Test-Path $start) 'no entry in the Start menu'
	$folder = (New-Object -ComObject Shell.Application).NameSpace((Split-Path $start))
	$id = $folder.ParseName('Serifu.lnk').ExtendedProperty('System.AppUserModel.ID')
	Must ($id -eq 'Serifu.Serifu') "the shortcut calls itself '$id'"
}
function Check-Removed {
	try { [void](Until 'the program to be removed' 30 { -not (Test-Path $dir) }) } catch {
		foreach ($f in @(Get-ChildItem -Recurse -Force $dir) + (Get-Item $dir)) {
			$why = try { Remove-Item $f.FullName -Force -ErrorAction Stop; 'can be deleted now' } catch { $_.Exception.Message }
			Write-Host "   left: $($f.FullName), $why"
		}
		throw
	}
	Must (-not (Test-Path $listing)) 'still in Settings > Apps'
	Must (-not (Test-Path $start)) 'still in the Start menu'
	Must (-not (Test-Path $desktop)) 'still on the desktop'
}
function Remove-Silently { Start-Process "$dir\Uninstall.exe" '/S' -Wait; Check-Removed }
function Make-Rig {
	Copy-Item "$rig\Serifu.exe" "$dir\Serifu.exe" -Force
	Copy-Item "$rig\tools\ani-cli" "$dir\tools\ani-cli" -Force
}

function Try-Setup {
	Step 'the zip opens' {
		Expand-Archive "$Kit\Serifu for Windows.zip" "$Kit\chat" -Force
		Get-ChildItem "$Kit\chat" | ForEach-Object { Write-Host "   $($_.Name) $($_.Length)" }
		$script:setup = "$Kit\chat\Serifu Setup.exe"
		$v = (Get-Item $setup).VersionInfo
		Write-Host "   $($v.FileDescription) $($v.ProductVersion)"
	}
	Step "WebView2's setup is from Microsoft" {
		$s = Get-AuthenticodeSignature "$Kit\webview2.exe"
		Must ($s.Status -eq 'Valid' -and $s.SignerCertificate.Subject -match 'O=Microsoft Corporation') "its signature: $($s.Status)"
	}
	Step 'installing without a window' { Install-Silently; Check-Installed; Must (Test-Path $desktop) 'nothing on the desktop' }
	Step 'removing without a window' { Remove-Silently }
	Step 'removing while another program reads one of the files' {
		Install-Silently
		$held = [IO.File]::Open("$dir\tools\ffmpeg.exe", 'Open', 'Read', 'Read')
		Start-Process "$dir\Uninstall.exe" '/S'
		Start-Sleep 3
		Must (Test-Path "$dir\tools\ffmpeg.exe") 'it was not held, so this shows nothing'
		$held.Close()
		Check-Removed
	}

	foreach ($dpi in 144, 192) {
		Step "the pages at $($dpi / 0.96) percent" {
			Open-Setup "$Kit\setup-$dpi.exe" "setup-at-$dpi"
			Press $w 'Install'
			Until-Page 'Open Serifu'
			Shot "setup-at-$dpi-done"
			Close-Setup
		}
		Step "removing at $($dpi / 0.96) percent, closed with the X" {
			Open-Setup "$dir\Uninstall.exe" "remove-at-$dpi"
			Press $w 'Remove'
			Until-Page 'Serifu is gone'
			Shot "remove-at-$dpi-done"
			Close-Setup
			Check-Removed
		}
	}

	Step 'installing by hand' {
		Open-Setup $setup 'setup'
		$r = New-Object Win+Rect
		[void][Win]::GetWindowRect($w, [ref]$r); [void][Win]::SetCursorPos($r.L + 190, $r.T + 250)
		Start-Sleep -Milliseconds 300
		Shot 'setup-pointed-at'
		Press $w 'Install'
		1..5 | ForEach-Object { Start-Sleep -Milliseconds 120; Shot 'setup-progress' }
		Until-Page 'Open Serifu'
		Shot 'setup-done'
		Check-Installed
	}
	Step 'Open Serifu opens it, and that is the real program' {
		Press $w 'Open Serifu'
		[void](Until 'the window of Serifu' 20 { Window 'Serifu' })
		Setup-Closed
		Start-Sleep 5
		Shot 'first-start'
		Must (-not (Get-NetTCPConnection -LocalPort 4700, 9333 -State Listen -ErrorAction SilentlyContinue)) 'it opened a port for tests'
	}
	Step 'installing over it while it runs' {
		$script:serifu = Get-Process Serifu
		Open-Setup $setup 'setup-again'
		Press $w 'Install again'
		Until-Page 'Open Serifu'
		Must $serifu.HasExited 'the old one still runs'
		Close-Setup
		Must (Test-Path "$library\lock") 'the library is gone'
	}

	Step 'the installed one becomes a build for tests' { Make-Rig }
	Use-Serifu "$dir\Serifu.exe"
	Step 'an update while something is downloading' {
		Install-Silently
		Must $serifu.HasExited 'the old one still runs'
		[void](Until 'all that it started to end' 10 { -not (Alive) })
		Make-Rig
		Start-Rig "$dir\Serifu.exe"
		[void](Until 'the window' 20 { Window 'Serifu' })
	}
	Drive again
	Step 'closing it' { Close-Serifu 0x5E1F }

	Step 'removing it by hand, keeping what is mine' {
		Set-Content "$dir\mine.txt" 'a file of somebody else'
		Open-Setup "$dir\Uninstall.exe" 'remove'
		$ticks = [Win]::Inside($w) | Where-Object { [Win]::Text($_) -match '^ +Also' } | ForEach-Object { [int][Win]::SendMessage($_, 0xF0, [IntPtr]::Zero, [IntPtr]::Zero) }
		Must (($ticks -join ' ') -eq '0 0') "the boxes should start empty: $ticks"
		Press $w 'Also delete my library'; Start-Sleep -Milliseconds 300
		Shot 'remove-ticked'
		Press $w 'Also delete my library'; Start-Sleep -Milliseconds 300
		Press $w 'Remove'
		Until-Page 'Serifu is gone'
		Shot 'removed'
		Press $w 'Close'
		Setup-Closed
		$left = @(Get-ChildItem -Recurse $dir).Name -join ', '
		Must ($left -eq 'mine.txt') "left: $left"
		Remove-Item -Recurse $dir
		Must (-not (Test-Path $listing)) 'still in Settings > Apps'
		Must (Test-Path "$library\library.json") 'the library is gone'
		Must (Get-ChildItem -Recurse $films -Filter *.mp4) 'the downloads are gone'
	}
	Step 'removing it with everything' {
		Install-Silently
		Keep-Logs
		Open-Setup "$dir\Uninstall.exe" 'remove-all'
		Press $w 'Also delete my library'
		Press $w 'Also delete downloaded episodes'; Start-Sleep -Milliseconds 300
		Shot 'remove-all-ticked'
		Press $w 'Remove'
		Until-Page 'Serifu is gone'
		Shot 'removed-all'
		Press $w 'Close'
		Setup-Closed
		Check-Removed
		$left = Get-ChildItem -Recurse $films, $library -ErrorAction SilentlyContinue
		Must (-not $left) "left: $($left.FullName -join ', ')"
	}

	# Closing the whole network would also cut this machine off from the workflow, so only the address
	# that Microsoft's setup asks first is led astray.
	$hosts = "$env:windir\System32\drivers\etc\hosts"
	Step 'WebView2 is missing, and there is no internet' {
		$webview = 'Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
		foreach ($k in "HKLM:\SOFTWARE\WOW6432Node\$webview", "HKCU:\Software\$webview") {
			if (Test-Path $k) { Write-Host "   was $((Get-ItemProperty $k).pv)"; Remove-ItemProperty $k pv }
		}
		Copy-Item $hosts "$env:TEMP\hosts"
		Add-Content $hosts "`r`n127.0.0.1 msedge.api.cdp.microsoft.com"
		ipconfig /flushdns | Out-Null
		Open-Setup $setup 'no-webview'
		Press $w 'Install'
		Start-Sleep 2
		Shot 'no-webview-progress'
		Until-Page 'Try again|Open Serifu' 240
		Shot 'no-webview-no-internet'
		Must ((Words $w) -match 'Try again') 'it does not say that a part is missing'
	}
	Step 'with the internet back, Try again gets it' {
		Copy-Item "$env:TEMP\hosts" $hosts -Force
		ipconfig /flushdns | Out-Null
		Press $w 'Try again'
		Until-Page 'Open Serifu' 300
		Shot 'webview-is-here'
		Close-Setup
	}
}

try {
	Start-Source
	switch ($What) {
		'installer' { Try-Setup }
		'window' {
			# First of all, because nothing on this machine has used WebView2 before.
			Step 'the very first start' { See-Mark "$rig\Serifu.exe" 'cold' 0 (200, 1000, 4000); Start-Afresh cold }
			Step 'a slow start' { See-Mark "$rig\Serifu.exe" 'slow' 8000 (1000, 3500, 6000, 8000); Start-Afresh slow }
			Step 'a slow start, made smaller meanwhile' { See-Mark "$rig\Serifu.exe" 'slow-sized' 8000 (4000, 6000, 8000) '700 500'; [void](Order 'size 1008 681'); Start-Afresh slow-sized }
			Use-Serifu "$rig\Serifu.exe"
			Step 'the installer closes it without a question' { Close-Serifu 0x5E1F }
			Step 'deleting the library and the downloads' {
				Get-ChildItem -Recurse $films, $library -Depth 1 | ForEach-Object { Write-Host "   $($_.FullName)" }
				Keep-Logs
				$p = Start-Process "$rig\Serifu.exe" '--forget library,downloads' -PassThru -Wait
				Write-Host "   exit code $($p.ExitCode)"
				$left = Get-ChildItem -Recurse $films, $library -ErrorAction SilentlyContinue
				Must (-not $left) "left: $($left.FullName -join ', ')"
				Must ($p.ExitCode -eq 0) 'it says that something was left'
			}
		}
	}
} finally { Keep-Logs; if ($source -and -not $source.HasExited) { Stop-Process -Id $source.Id -Force } }
