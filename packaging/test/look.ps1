# Takes pictures of the installer's and the uninstaller's pages.  look.ps1 <setup.exe> <name>
param($Setup, $Name = 'setup')
. "$PSScriptRoot\screen.ps1"
$dir = "$env:LOCALAPPDATA\Programs\Serifu"

Step "$Name opens" {
	Start-Process $Setup
	$script:w = Until 'the window of the setup' 20 { Window '#32770' 'Serifu' }
	Start-Sleep -Milliseconds 600
	Shot "$Name-first"
	Write-Host "   $(Words $w)"
}
Step "$Name installs" {
	Press $w 'Install'
	1..4 | ForEach-Object { Start-Sleep -Milliseconds 350; Shot "$Name-progress" }
	[void](Until 'the last page' 180 { (Words $w) -match 'Open Serifu|Try again' })
	Start-Sleep -Milliseconds 300
	Shot "$Name-done"
	Write-Host "   $(Words $w)"
	[void][Win]::PostMessage($w, 0x10, [IntPtr]::Zero, [IntPtr]::Zero)
	[void](Until 'the setup to close' 10 { -not (Window '#32770' 'Serifu') })
	Get-ChildItem -Recurse $dir | ForEach-Object { Write-Host "   $($_.FullName) $($_.Length)" }
}
Step "$Name removes" {
	Start-Process "$dir\Uninstall.exe"
	$script:w = Until 'the window of the uninstaller' 20 { Window '#32770' 'Serifu' }
	Start-Sleep -Milliseconds 600
	Shot "$Name-remove"
	Write-Host "   $(Words $w)"
	Press $w 'Also delete my library'
	Start-Sleep -Milliseconds 300
	Shot "$Name-remove-ticked"
	Press $w 'Also delete my library'
	Start-Sleep -Milliseconds 300
	Press $w 'Remove'
	[void](Until 'the last page' 60 { (Words $w) -match 'Close' })
	Start-Sleep -Milliseconds 300
	Shot "$Name-removed"
	Press $w 'Close'
	[void](Until 'the uninstaller to close' 10 { -not (Window '#32770' 'Serifu') })
	Must (-not (Test-Path $dir)) "$dir is still there"
}
