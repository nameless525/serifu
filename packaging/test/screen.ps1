# What the tests on Windows share: looking at the screen, pressing buttons, and saying which step failed.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @'
using System; using System.Text; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class Win {
	public delegate bool Each(IntPtr w, IntPtr l);
	[DllImport("user32.dll")] public static extern bool EnumWindows(Each f, IntPtr l);
	[DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr w, Each f, IntPtr l);
	[DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr w, StringBuilder s, int n);
	[DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr w, StringBuilder s, int n);
	[DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr w);
	[DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr w, out uint pid);
	[DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
	[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w, uint m, IntPtr a, IntPtr b);
	[DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr w, uint m, IntPtr a, IntPtr b);
	[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr w, out Rect r);
	[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
	[DllImport("user32.dll")] public static extern void mouse_event(uint f, uint x, uint y, uint d, IntPtr e);
	[DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
	public struct Rect { public int L, T, R, B; }
	public static string Text(IntPtr w) { var s = new StringBuilder(600); GetWindowText(w, s, 600); return s.ToString(); }
	public static string Class(IntPtr w) { var s = new StringBuilder(200); GetClassName(w, s, 200); return s.ToString(); }
	public static List<IntPtr> Tops() { var l = new List<IntPtr>(); EnumWindows((w, _) => { if (IsWindowVisible(w)) l.Add(w); return true; }, IntPtr.Zero); return l; }
	public static List<IntPtr> Inside(IntPtr p) { var l = new List<IntPtr>(); EnumChildWindows(p, (w, _) => { if (IsWindowVisible(w)) l.Add(w); return true; }, IntPtr.Zero); return l; }
}
'@
[void][Win]::SetProcessDPIAware()

$Shots = if ($env:SHOTS) { $env:SHOTS } else { Join-Path $PWD 'shots' }
New-Item -ItemType Directory -Force $Shots | Out-Null

# Everything that takes pictures counts the ones that are there, so they sort by time.
function Shot($name) {
	$n = @(Get-ChildItem $Shots -Filter *.png).Count + 1
	$b = [System.Windows.Forms.SystemInformation]::VirtualScreen
	$m = New-Object System.Drawing.Bitmap $b.Width, $b.Height
	$g = [System.Drawing.Graphics]::FromImage($m)
	$g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
	$m.Save((Join-Path $Shots ('{0:d2}-{1}.png' -f $n, $name)))
	$g.Dispose(); $m.Dispose()
}

function Step($name, $what) {
	Write-Host "== $name"
	$began = Get-Date
	try { & $what } catch {
		try { Shot ('FAILED-' + ($name -replace '[^A-Za-z0-9]+', '-')) } catch {}
		Write-Host "::error::FAILED: $name. $($_.Exception.Message)"
		Write-Host $_.ScriptStackTrace
		exit 1
	}
	Write-Host ("   ok, {0:n1} s" -f ((Get-Date) - $began).TotalSeconds)
}

function Must($ok, $why) { if (-not $ok) { throw $why } }

function Until($why, $seconds, $test) {
	$end = (Get-Date).AddSeconds($seconds)
	while ((Get-Date) -lt $end) { $x = & $test; if ($x) { return $x }; Start-Sleep -Milliseconds 100 }
	throw "waited $seconds s: $why"
}

function Window($class, $title) {
	foreach ($w in [Win]::Tops()) {
		if ((-not $class -or [Win]::Class($w) -eq $class) -and (-not $title -or [Win]::Text($w) -eq $title)) { return $w }
	}
}

# The words that can be read in a window, whoever draws them.
function Words($w) { ([Win]::Inside($w) | ForEach-Object { [Win]::Text($_) } | Where-Object { $_ }) -join ' | ' }

function Click($x, $y) {
	[void][Win]::SetCursorPos([int]$x, [int]$y)
	Start-Sleep -Milliseconds 250
	[Win]::mouse_event(2, 0, 0, 0, [IntPtr]::Zero); Start-Sleep -Milliseconds 40; [Win]::mouse_event(4, 0, 0, 0, [IntPtr]::Zero)
}

# Presses with the mouse, as a person does.
function Press($w, $text) {
	$c = [Win]::Inside($w) | Where-Object { [Win]::Text($_) -eq $text -and [Win]::Class($_) -eq 'Static' } | Select-Object -First 1
	if (-not $c) { throw "no '$text' to press, only: $(Words $w)" }
	$r = New-Object Win+Rect
	[void][Win]::GetWindowRect($c, [ref]$r)
	[void][Win]::SetForegroundWindow($w)
	Click (($r.L + $r.R) / 2) (($r.T + $r.B) / 2)
}
