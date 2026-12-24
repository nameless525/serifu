# Photographs the whole screen into a file. drive.mjs calls it.
param($File)
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type '[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern bool SetProcessDPIAware();' -Name Dpi -Namespace Shot
[void][Shot.Dpi]::SetProcessDPIAware()
$b = [System.Windows.Forms.SystemInformation]::VirtualScreen
$m = New-Object System.Drawing.Bitmap $b.Width, $b.Height
[System.Drawing.Graphics]::FromImage($m).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
$m.Save($File)
