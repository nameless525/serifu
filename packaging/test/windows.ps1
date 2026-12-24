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
	Drive home search show play full download
	Step 'the frame of the window' { Write-Host "   $(Order "frame $Shots\frame.png") $(Order "print $Shots\print.png")" }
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

try {
	Start-Source
	switch ($What) {
		'window' {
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
