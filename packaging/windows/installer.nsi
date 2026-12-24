; Serifu Setup.exe: one window, one button. For this person only, so Windows asks for no password.
;
;   makensis -DVERSION=0.4.0 -DSTAGE=<what gets installed> -DART=<from packaging/draw> -DWEBVIEW=<Microsoft's setup> -DOUT=<file>
;
; All of it is drawn here: the two brackets of the mark hold the page, as they hold a line of speech.
; Numbers are pixels at 100 percent. ${Px} makes them right for the screen.

Unicode true
ManifestDPIAware true
ManifestSupportedOS Win10
RequestExecutionLevel user
SetCompressor /SOLID lzma
SetCompressorDictSize 32
XPStyle on

!include LogicLib.nsh
!include nsDialogs.nsh
!include WinMessages.nsh
!include WinVer.nsh
!include x64.nsh
!include Win\COM.nsh
!include Win\Propkey.nsh

!define ID "Serifu.Serifu" ; Serifu.exe calls itself this too, so the taskbar keeps them together
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\Serifu"
!define WEBVIEW_ID "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define CLOSE_NOW 0x5E1F ; with WM_CLOSE: close without asking, downloads go on next time

!define ROOM 0x111110 ; the resting colour of the page
!define VOICE 0xFFE14D
!define BRIGHT 0xFFEA85
!define INK 0xF5F5F3
!define INK2 0xC2C2BE
!define INK3 0x96968F

!define WIDE 560
!define HIGH 372
!define LEFT 92    ; where words begin
!define TOP 150    ; where the page begins, below the name
!define PAGEW 408
!define PAGEH 164
!define BUTTONW 184 ; packaging/draw has the same
!define BUTTONH 46

Name "Serifu"
Caption "Serifu"
UninstallCaption "Serifu"
SubCaption 3 " " ; no "Serifu: Completed" in the title
SubCaption 4 " "
UninstallSubCaption 1 " "
UninstallSubCaption 2 " "
BrandingText " "
OutFile "${OUT}"
Icon "${ART}/Serifu.ico"
UninstallIcon "${ART}/Serifu.ico"
InstallDir "$LOCALAPPDATA\Programs\Serifu"
InstallDirRegKey HKCU "${UNINSTALL}" "InstallLocation"
AutoCloseWindow true
ShowInstDetails hide
ShowUninstDetails hide
AllowSkipFiles off

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Serifu"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Serifu Setup"
VIAddVersionKey "CompanyName" "Serifu"
VIAddVersionKey "LegalCopyright" "See Licences.txt"

Var Dpi
Var Scale      ; of the picture of the button, in percent
Var Page
Var Face       ; the button: its picture, and the word on it
Var Word
Var Plain
Var Over
Var Lit
Var Text
Var Small
Var Bold
Var Big
Var Old        ; the version that is here already
Var Missing    ; WebView2 could not be fetched
Var WantLibrary
Var WantFilms
Var BoxLibrary
Var BoxFilms
Var Left       ; something could not be deleted

!macro Px OUT N
	IntOp ${OUT} ${N} * $Dpi
	IntOp ${OUT} ${OUT} / 96
!macroend
!define Px "!insertmacro Px"

; Leaves the new control on the stack.
!macro Put CLASS STYLE X Y W H TEXT
	${Px} $R1 ${X}
	${Px} $R2 ${Y}
	${Px} $R3 ${W}
	${Px} $R4 ${H}
	nsDialogs::CreateControl ${CLASS} "${WS_CHILD}|${WS_VISIBLE}|${WS_CLIPSIBLINGS}|${STYLE}" 0 $R1 $R2 $R3 $R4 "${TEXT}"
!macroend
!define Put "!insertmacro Put"

!macro Say Y H FONT COLOR TEXT
	${Put} STATIC ${SS_NOPREFIX} 0 ${Y} ${PAGEW} ${H} "${TEXT}"
	Pop $R0
	SendMessage $R0 ${WM_SETFONT} ${FONT} 0
	SetCtlColors $R0 ${COLOR} ${ROOM}
!macroend
!define Say "!insertmacro Say"

!macro Move WINDOW X Y W H
	${Px} $R1 ${X}
	${Px} $R2 ${Y}
	${Px} $R3 ${W}
	${Px} $R4 ${H}
	System::Call 'user32::SetWindowPos(p ${WINDOW}, p 0, i R1, i R2, i R3, i R4, i 0x14)'
!macroend
!define Move "!insertmacro Move"

!macro Font OUT NAME POINTS WEIGHT
	IntOp $R1 ${POINTS} * $Dpi
	IntOp $R1 $R1 / -72 ; below zero: the height of the letters, without the space above
	System::Call 'gdi32::CreateFont(i R1, i 0, i 0, i 0, i ${WEIGHT}, i 0, i 0, i 0, i 1, i 0, i 0, i 5, i 0, t "${NAME}")p.R2'
	StrCpy ${OUT} $R2
!macroend
!define Font "!insertmacro Font"

; A piece of a bracket: a bare rectangle on the window itself, so it stays when the page changes.
!macro Bar X Y W H
	${Px} $R1 ${X}
	${Px} $R2 ${Y}
	${Px} $R3 ${W}
	${Px} $R4 ${H}
	System::Call 'user32::CreateWindowEx(i 0, t "STATIC", t "", i ${WS_CHILD}|${WS_VISIBLE}, i R1, i R2, i R3, i R4, p $HWNDPARENT, p 0, p 0, p 0)p.R0'
	SetCtlColors $R0 "" ${VOICE}
!macroend
!define Bar "!insertmacro Bar"

!macro Scale N
	${If} $1 <= ${N}
		StrCpy $Scale ${N}
	${EndIf}
!macroend

!macro Pictures N
	${If} $Scale = ${N}
		File "/oname=button.bmp" "${ART}/button-${N}.bmp"
		File "/oname=over.bmp" "${ART}/button-${N}-over.bmp"
	${EndIf}
!macroend

; Tells the desktop and the Start menu what became of a shortcut: 2 it is new, 4 it is gone. They find out
; by themselves, but late.
!macro Tell WHAT PATH
	System::Call 'shell32::SHChangeNotify(i ${WHAT}, i 0x1005, w "${PATH}", p 0)'
!macroend
!define Tell "!insertmacro Tell"

; What both the installer and the uninstaller do.
!macro Shared UN

Function ${UN}Frame
	System::Call 'user32::GetDpiForWindow(p $HWNDPARENT)i.r0'
	${If} $0 < 96
		StrCpy $0 96
	${EndIf}
	StrCpy $Dpi $0
!ifdef DPI ; to look at it on a screen that has another scale
	StrCpy $Dpi ${DPI}
!endif

	; Title bar and edge in the colour of the room. Older ones than Windows 11 only know dark.
	System::Call 'dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 20, *i 1, i 4)'
	System::Call 'dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 35, *i 0x101111, i 4)'
	System::Call 'dwmapi::DwmSetWindowAttribute(p $HWNDPARENT, i 34, *i 0x2D2E2E, i 4)'
	SetCtlColors $HWNDPARENT ${INK} ${ROOM}

	; The size counts from inside the title bar and the edges. Then to the middle of the screen.
	System::Call '*(i 0, i 0, i 0, i 0)p.r9'
	System::Call 'user32::GetWindowRect(p $HWNDPARENT, p r9)'
	System::Call '*$9(i.r1, i.r2, i.r3, i.r4)'
	IntOp $5 $3 - $1
	IntOp $6 $4 - $2
	System::Call 'user32::GetClientRect(p $HWNDPARENT, p r9)'
	System::Call '*$9(i, i, i.r3, i.r4)'
	IntOp $5 $5 - $3
	IntOp $6 $6 - $4
	${Px} $1 ${WIDE}
	${Px} $2 ${HIGH}
	IntOp $5 $5 + $1
	IntOp $6 $6 + $2
	System::Call 'user32::SystemParametersInfo(i 48, i 0, p r9, i 0)'
	System::Call '*$9(i.r1, i.r2, i.r3, i.r4)'
	System::Free $9
	IntOp $1 $1 + $3
	IntOp $1 $1 - $5
	IntOp $1 $1 / 2
	IntOp $2 $2 + $4
	IntOp $2 $2 - $6
	IntOp $2 $2 / 2
	System::Call 'user32::SetWindowPos(p $HWNDPARENT, p 0, i r1, i r2, i r5, i r6, i 0x14)'

	; NSIS has lines and words of its own in the window, not all of them with a number to call them by.
	System::Call 'user32::GetWindow(p $HWNDPARENT, i 5)p.r0'
	${DoWhile} $0 P<> 0
		ShowWindow $0 ${SW_HIDE}
		System::Call 'user32::GetWindow(p r0, i 2)p.r0'
	${Loop}
	; The usual buttons go out of sight. They still answer to Enter and Escape.
	GetDlgItem $0 $HWNDPARENT 1
	${Move} $0 0 2000 ${BUTTONW} ${BUTTONH}
	ShowWindow $0 ${SW_SHOWNA}
	GetDlgItem $0 $HWNDPARENT 2
	${Move} $0 200 2000 ${BUTTONW} ${BUTTONH}
	ShowWindow $0 ${SW_SHOWNA}
	GetDlgItem $0 $HWNDPARENT 3
	${Move} $0 400 2000 ${BUTTONW} ${BUTTONH}
	; Pages are laid over this one.
	GetDlgItem $0 $HWNDPARENT 1018
	${Move} $0 ${LEFT} ${TOP} ${PAGEW} ${PAGEH}

	${Bar} 40 40 72 16
	${Bar} 40 40 16 104
	${Bar} 448 316 72 16
	${Bar} 504 228 16 104

	${Font} $Text "Segoe UI" 11 400
	${Font} $Small "Segoe UI" 9 400
	${Font} $Bold "Segoe UI Semibold" 11 600
	${Font} $Big "Segoe UI Semibold" 30 600

	${Px} $R1 ${LEFT}
	${Px} $R2 78
	${Px} $R3 360
	${Px} $R4 60
	System::Call 'user32::CreateWindowEx(i 0, t "STATIC", t "Serifu", i ${WS_CHILD}|${WS_VISIBLE}, i R1, i R2, i R3, i R4, p $HWNDPARENT, p 0, p 0, p 0)p.R0'
	SendMessage $R0 ${WM_SETFONT} $Big 0
	SetCtlColors $R0 ${INK} ${ROOM}

	; The picture made for this screen, or the next larger one, made smaller.
	IntOp $1 $Dpi * 100
	IntOp $1 $1 / 96
	StrCpy $Scale 300
	!insertmacro Scale 250
	!insertmacro Scale 200
	!insertmacro Scale 175
	!insertmacro Scale 150
	!insertmacro Scale 125
	!insertmacro Scale 100
	InitPluginsDir
	SetOutPath $PLUGINSDIR
	!insertmacro Pictures 100
	!insertmacro Pictures 125
	!insertmacro Pictures 150
	!insertmacro Pictures 175
	!insertmacro Pictures 200
	!insertmacro Pictures 250
	!insertmacro Pictures 300
	SetOutPath $TEMP ; so that the folder can be removed at the end
	${Px} $1 ${BUTTONW}
	${Px} $2 ${BUTTONH}
	System::Call 'user32::LoadImage(p 0, t "$PLUGINSDIR\button.bmp", i 0, i r1, i r2, i 0x10)p.r0'
	StrCpy $Plain $0
	System::Call 'user32::LoadImage(p 0, t "$PLUGINSDIR\over.bmp", i 0, i r1, i r2, i 0x10)p.r0'
	StrCpy $Over $0
FunctionEnd

; Begins a page of our own. $Page is it.
Function ${UN}Blank
	nsDialogs::Create 1018
	Pop $Page
	SetCtlColors $Page ${INK} ${ROOM}
FunctionEnd

; The one button, with the word on the stack. $R9 is how far down it stands.
Function ${UN}Button
	Exch $0
	GetDlgItem $1 $HWNDPARENT 1
	SendMessage $1 ${WM_SETTEXT} 0 "STR:$0" ; for those who hear the window instead of seeing it
	EnableWindow $1 1
	IntOp $R8 $R9 + 11
	${Put} STATIC "${SS_NOTIFY}|${SS_CENTER}|${SS_NOPREFIX}" 12 $R8 160 24 "$0"
	Pop $Word
	SendMessage $Word ${WM_SETFONT} $Bold 0
	SetCtlColors $Word ${ROOM} ${VOICE}
	${Put} STATIC "${SS_NOTIFY}|${SS_BITMAP}" 0 $R9 ${BUTTONW} ${BUTTONH} ""
	Pop $Face
	SendMessage $Face ${STM_SETIMAGE} 0 $Plain
	StrCpy $Lit 0
	; A hand over what can be pressed. Words that can't be pressed let the pointer through.
	System::Call 'user32::LoadCursor(p 0, p 32649)p.r1'
	System::Call 'user32::SetClassLong(p $Face, i -12, p r1)'
	${NSD_OnClick} $Word ${UN}Press
	${NSD_OnClick} $Face ${UN}Press
	${NSD_CreateTimer} ${UN}Glow 40
	Pop $0
FunctionEnd

Function ${UN}Press
	Pop $0
	SendMessage $HWNDPARENT ${WM_COMMAND} 1 0
FunctionEnd

; The button is brighter while the pointer is on it.
Function ${UN}Glow
	System::Call '*(i 0, i 0)p.r3'
	System::Call 'user32::GetCursorPos(p r3)'
	System::Call '*$3(i.r1, i.r2)'
	System::Free $3
	System::Call 'user32::WindowFromPoint(i r1, i r2)p.r0'
	StrCpy $1 0
	${If} $0 = $Face
	${OrIf} $0 = $Word
		StrCpy $1 1
	${EndIf}
	${If} $1 = $Lit
		Return
	${EndIf}
	StrCpy $Lit $1
	${If} $Lit = 1
		SendMessage $Face ${STM_SETIMAGE} 0 $Over
		SetCtlColors $Word ${ROOM} ${BRIGHT}
	${Else}
		SendMessage $Face ${STM_SETIMAGE} 0 $Plain
		SetCtlColors $Word ${ROOM} ${VOICE}
	${EndIf}
	System::Call 'user32::InvalidateRect(p $Word, p 0, i 1)'
FunctionEnd

; Closing the window is fine again once everything is done: Escape, and the X, which NSIS keeps grey.
Function ${UN}LetClose
	GetDlgItem $0 $HWNDPARENT 2
	EnableWindow $0 1
	System::Call 'user32::GetSystemMenu(p $HWNDPARENT, i 0)p.r0'
	System::Call 'user32::EnableMenuItem(p r0, i 0xF060, i 0)'
FunctionEnd

; The page with the progress: a thin bar in our colours, and one line that says what happens.
Function ${UN}Progress
	FindWindow $Page "#32770" "" $HWNDPARENT
	SetCtlColors $Page ${INK} ${ROOM}
	${Move} $Page ${LEFT} ${TOP} ${PAGEW} ${PAGEH} ; it comes larger, and would lie on the lower bracket
	; Only the bar and the line of words stay: no icon, no list, no button for details.
	System::Call 'user32::GetWindow(p $Page, i 5)p.r0'
	${DoWhile} $0 P<> 0
		System::Call 'user32::GetDlgCtrlID(p r0)i.r1'
		${If} $1 <> 1004
		${AndIf} $1 <> 1006
			ShowWindow $0 ${SW_HIDE}
		${EndIf}
		System::Call 'user32::GetWindow(p r0, i 2)p.r0'
	${Loop}
	GetDlgItem $0 $Page 1004
	System::Call 'uxtheme::SetWindowTheme(p r0, w " ", w " ")' ; Windows' own look has its own colours
	System::Call 'user32::SetWindowLong(p r0, i -20, i 0)'
	System::Call 'user32::SetWindowLong(p r0, i -16, i ${WS_CHILD}|${WS_VISIBLE}|1)'
	SendMessage $0 ${PBM_SETBARCOLOR} 0 0x4DE1FF ; blue first here
	SendMessage $0 ${PBM_SETBKCOLOR} 0 0x2D2E2E
	${Move} $0 0 24 376 6
	GetDlgItem $0 $Page 1006
	${Move} $0 0 42 ${PAGEW} 24
	SendMessage $0 ${WM_SETFONT} $Small 0
	SetCtlColors $0 ${INK2} ${ROOM}
FunctionEnd

; Closes a Serifu that runs, politely. What it was downloading goes on next time. A program that runs
; can't be written to, so that tells when it is really gone.
Function ${UN}CloseSerifu
	${Do}
		FindWindow $0 "Serifu"
		${If} $0 <> 0
			DetailPrint "Closing Serifu"
			System::Call 'user32::PostMessage(p r0, i ${WM_CLOSE}, p ${CLOSE_NOW}, p 0)'
		${EndIf}
		StrCpy $1 0
		${DoWhile} $1 < 60 ; 12 seconds
			${IfNot} ${FileExists} "$INSTDIR\Serifu.exe"
				Return
			${EndIf}
			ClearErrors
			FileOpen $2 "$INSTDIR\Serifu.exe" a
			${IfNot} ${Errors}
				FileClose $2
				Return
			${EndIf}
			Sleep 200
			IntOp $1 $1 + 1
		${Loop}
		MessageBox MB_RETRYCANCEL|MB_ICONINFORMATION "Serifu is still open. Close it, then press Retry." /SD IDCANCEL IDRETRY again
		SetErrorLevel 3
		Quit
		again:
	${Loop}
FunctionEnd

!macroend

!insertmacro Shared ""
!insertmacro Shared "un."

; ---- Installing

Page custom Welcome
Page instfiles "" Progress
Page custom Done Open

Function .onInit
	SetShellVarContext current
	${IfNot} ${AtLeastWin10}
	${OrIfNot} ${RunningX64}
		MessageBox MB_OK|MB_ICONSTOP "Serifu needs Windows 10 or 11, the 64-bit kind." /SD IDOK
		SetErrorLevel 4
		Quit
	${EndIf}
	; Two setups at once would write over each other.
	System::Call 'kernel32::CreateMutex(p 0, i 0, t "SerifuSetup")p.r1 ?e'
	Pop $0
	${If} $0 = 183
		FindWindow $0 "#32770" "Serifu"
		${If} $0 P= 0
			FindWindow $0 "#32770" "Serifu " ; while it installs
		${EndIf}
		System::Call 'user32::SetForegroundWindow(p r0)'
		SetErrorLevel 5
		Quit
	${EndIf}
	ReadRegStr $Old HKCU "${UNINSTALL}" "DisplayVersion"
	${IfNot} ${FileExists} "$INSTDIR\Serifu.exe"
		StrCpy $Old ""
	${EndIf}
	StrCpy $Missing 0
FunctionEnd

Function .onGUIInit
	Call Frame
FunctionEnd

Function Welcome
	Call Blank
	${If} $Old == ""
		${Say} 0 24 $Text ${INK2} "Watch anime, and find any line you have heard."
		StrCpy $R9 44
		Push "Install"
		Call Button
		${Say} 106 20 $Small ${INK3} "Everything it needs is inside. No account, no password."
	${Else}
		${If} $Old == "${VERSION}"
			${Say} 0 24 $Text ${INK2} "Version ${VERSION} is here already."
			Push "Install again"
		${Else}
			${Say} 0 24 $Text ${INK2} "From version $Old to ${VERSION}."
			Push "Update"
		${EndIf}
		StrCpy $R9 44
		Call Button
		${Say} 106 20 $Small ${INK3} "Your library and downloads stay as they are."
	${EndIf}
	nsDialogs::Show
FunctionEnd

; Sets $Missing to 1 when WebView2 isn't here. Microsoft says to look in these two places.
Function LookForWebView
	StrCpy $Missing 0
	ReadRegStr $0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\${WEBVIEW_ID}" "pv"
	${If} $0 == ""
	${OrIf} $0 == "0.0.0.0"
		ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\${WEBVIEW_ID}" "pv"
		${If} $0 == ""
		${OrIf} $0 == "0.0.0.0"
			StrCpy $Missing 1
		${EndIf}
	${EndIf}
FunctionEnd

; Gives the shortcut $0 the name that Serifu.exe has, so a pinned Serifu and an open one are one.
Function NameShortcut
	!insertmacro ComHlpr_CreateInProcInstance ${CLSID_ShellLink} ${IID_IShellLink} r1 ""
	${If} $1 P<> 0
		${IUnknown::QueryInterface} $1 '("${IID_IPersistFile}",.r2)'
		${If} $2 P<> 0
			${IPersistFile::Load} $2 '("$0",${STGM_READWRITE})'
			${IUnknown::QueryInterface} $1 '("${IID_IPropertyStore}",.r3)'
			${If} $3 P<> 0
				System::Call 'Oleaut32::SysAllocString(w "${ID}")p.r4'
				System::Call '*${SYSSTRUCT_PROPERTYKEY}(${PKEY_AppUserModel_ID})p.r5'
				System::Call '*${SYSSTRUCT_PROPVARIANT}(${VT_BSTR},,&i4 $4)p.r6'
				${IPropertyStore::SetValue} $3 '($5,$6)'
				System::Call 'Oleaut32::SysFreeString(p r4)'
				System::Free $5
				System::Free $6
				${IPropertyStore::Commit} $3 ""
				${IUnknown::Release} $3 ""
				${IPersistFile::Save} $2 '("$0",1)'
			${EndIf}
			${IUnknown::Release} $2 ""
		${EndIf}
		${IUnknown::Release} $1 ""
	${EndIf}
FunctionEnd

Section
	SetDetailsPrint textonly
	Call CloseSerifu
	DetailPrint "Putting Serifu in its place"
	SetDetailsPrint none
	SetOutPath "$INSTDIR"
	File "${STAGE}/Serifu.exe"
	File "${STAGE}/Licences.txt"
	SetOutPath "$INSTDIR\tools"
	File "${STAGE}/tools/ani-cli"
	File "${STAGE}/tools/busybox.exe"
	File "${STAGE}/tools/ffmpeg.exe"
	SetOutPath "$INSTDIR"
	WriteUninstaller "$INSTDIR\Uninstall.exe"

	CreateShortcut "$SMPROGRAMS\Serifu.lnk" "$INSTDIR\Serifu.exe" "" "" "" SW_SHOWNORMAL "" "Watch anime"
	StrCpy $0 "$SMPROGRAMS\Serifu.lnk"
	Call NameShortcut
	${Tell} 2 "$SMPROGRAMS\Serifu.lnk"
	; Whoever threw away the one on the desktop doesn't want it back with every version.
	${If} $Old == ""
	${OrIf} ${FileExists} "$DESKTOP\Serifu.lnk"
		CreateShortcut "$DESKTOP\Serifu.lnk" "$INSTDIR\Serifu.exe" "" "" "" SW_SHOWNORMAL "" "Watch anime"
		StrCpy $0 "$DESKTOP\Serifu.lnk"
		Call NameShortcut
		${Tell} 2 "$DESKTOP\Serifu.lnk"
	${EndIf}

	SectionGetSize 0 $0
	WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "Serifu"
	WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${VERSION}"
	WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\Serifu.exe"
	WriteRegStr HKCU "${UNINSTALL}" "Publisher" "Serifu"
	WriteRegStr HKCU "${UNINSTALL}" "InstallLocation" "$INSTDIR"
	WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
	WriteRegStr HKCU "${UNINSTALL}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
	WriteRegDWORD HKCU "${UNINSTALL}" "EstimatedSize" $0
	WriteRegDWORD HKCU "${UNINSTALL}" "NoModify" 1
	WriteRegDWORD HKCU "${UNINSTALL}" "NoRepair" 1

	Call LookForWebView
	${If} $Missing = 1
		SetDetailsPrint textonly
		DetailPrint "Getting one more part from Microsoft. This takes a minute or two."
		SetDetailsPrint none
		SetOutPath $PLUGINSDIR
		File "/oname=webview2.exe" "${WEBVIEW}"
		SetOutPath "$INSTDIR"
		ExecWait '"$PLUGINSDIR\webview2.exe" /silent /install'
		Call LookForWebView
	${EndIf}
	SetDetailsPrint textonly
	DetailPrint "Done"
SectionEnd

Function Done
	Call LetClose
	Call Blank
	${If} $Missing = 1
		${Say} 0 66 $Text ${INK2} "One part is missing: Microsoft's WebView2, which shows the window. It comes from the internet, and that didn't work just now."
		StrCpy $R9 76
		Push "Try again"
		Call Button
		${Say} 134 20 $Small ${INK3} "Check your connection first. The rest is installed."
	${Else}
		${Say} 0 24 $Text ${INK2} "Ready when you are."
		StrCpy $R9 44
		Push "Open Serifu"
		Call Button
		${Say} 106 20 $Small ${INK3} "You will find it in the Start menu, too."
	${EndIf}
	nsDialogs::Show
FunctionEnd

Function Open
	${If} $Missing = 1
		SendMessage $HWNDPARENT 0x408 -1 0 ; back to the page that installs
		Abort
	${EndIf}
	HideWindow
	System::Call 'user32::AllowSetForegroundWindow(i -1)'
	SetOutPath "$INSTDIR"
	Exec '"$INSTDIR\Serifu.exe"'
FunctionEnd

; ---- Removing

UninstPage custom un.Welcome un.Chosen
UninstPage instfiles "" un.Progress
UninstPage custom un.Done

Function un.onInit
	SetShellVarContext current
	StrCpy $WantLibrary 0
	StrCpy $WantFilms 0
	StrCpy $Left 0
FunctionEnd

Function un.onGUIInit
	Call un.Frame
FunctionEnd

; A box to tick. Windows draws the dark one but not dark words beside it, so those are ours. The box has
; them too, for those who hear the window: the spaces keep them out of the part that is seen.
!macro Box Y OUT TEXT CLICK
	${Put} BUTTON "${BS_AUTOCHECKBOX}|${WS_TABSTOP}" 0 ${Y} 18 20 "          ${TEXT}"
	Pop ${OUT}
	SetCtlColors ${OUT} ${INK} ${ROOM}
	System::Call 'uxtheme::SetWindowTheme(p ${OUT}, w "DarkMode_Explorer", p 0)'
	${Put} STATIC "${SS_NOTIFY}|${SS_NOPREFIX}" 26 ${Y} 360 20 "${TEXT}"
	Pop $R0
	SendMessage $R0 ${WM_SETFONT} $Small 0
	SetCtlColors $R0 ${INK2} ${ROOM}
	${NSD_OnClick} $R0 ${CLICK}
!macroend

Function un.Welcome
	Call un.Blank
	${Say} 0 24 $Text ${INK2} "Remove Serifu from this computer?"
	!insertmacro Box 34 $BoxLibrary "Also delete my library" un.TickLibrary
	!insertmacro Box 60 $BoxFilms "Also delete downloaded episodes" un.TickFilms
	StrCpy $R9 98
	Push "Remove"
	Call un.Button
	nsDialogs::Show
FunctionEnd

Function un.TickLibrary
	Pop $0
	SendMessage $BoxLibrary ${BM_CLICK} 0 0
FunctionEnd

Function un.TickFilms
	Pop $0
	SendMessage $BoxFilms ${BM_CLICK} 0 0
FunctionEnd

Function un.Chosen
	${NSD_GetState} $BoxLibrary $WantLibrary
	${NSD_GetState} $BoxFilms $WantFilms
FunctionEnd

; Another program can have a file open for a moment, a virus scanner for one. So this tries again, for 15
; seconds in all, which $1 counts.
!macro Remove HOW PATH
	${Do}
		ClearErrors
		${HOW} "${PATH}"
		${IfNot} ${Errors}
			${ExitDo}
		${EndIf}
		${If} $1 >= 75
			StrCpy $Left 1
			${ExitDo}
		${EndIf}
		IntOp $1 $1 + 1
		Sleep 200
	${Loop}
!macroend
!define Remove "!insertmacro Remove"

Section Uninstall
	SetAutoClose true ; AutoCloseWindow is only for the installer
	SetDetailsPrint textonly
	Call un.CloseSerifu

	; Serifu knows which files are its own. Nothing here deletes in the library or among the films.
	StrCpy $0 ""
	${If} $WantLibrary = 1
	${AndIf} $WantFilms = 1
		StrCpy $0 "library,downloads"
	${ElseIf} $WantLibrary = 1
		StrCpy $0 "library"
	${ElseIf} $WantFilms = 1
		StrCpy $0 "downloads"
	${EndIf}
	${If} $0 != ""
		DetailPrint "Deleting what you chose"
		ClearErrors
		StrCpy $1 1
		ExecWait '"$INSTDIR\Serifu.exe" --forget $0' $1
		${If} ${Errors}
		${OrIf} $1 <> 0
			StrCpy $Left 1
		${EndIf}
	${EndIf}

	DetailPrint "Removing Serifu"
	SetDetailsPrint none
	SetOutPath $TEMP
	Delete "$SMPROGRAMS\Serifu.lnk"
	${Tell} 4 "$SMPROGRAMS\Serifu.lnk"
	Delete "$DESKTOP\Serifu.lnk"
	${Tell} 4 "$DESKTOP\Serifu.lnk"
	StrCpy $1 0
	${Remove} Delete "$INSTDIR\tools\ani-cli"
	${Remove} Delete "$INSTDIR\tools\busybox.exe"
	${Remove} Delete "$INSTDIR\tools\ffmpeg.exe"
	${Remove} Delete "$INSTDIR\Serifu.exe"
	${Remove} Delete "$INSTDIR\Licences.txt"
	${Remove} Delete "$INSTDIR\Uninstall.exe"
	; Only when nothing else is in them, so that a file of somebody else stays. That is no fault to speak of.
	StrCpy $2 $Left
	StrCpy $1 65
	${Remove} RMDir "$INSTDIR\tools"
	StrCpy $1 65
	${Remove} RMDir "$INSTDIR"
	StrCpy $Left $2
	DeleteRegKey HKCU "${UNINSTALL}"
	SetDetailsPrint textonly
	DetailPrint "Done"
SectionEnd

Function un.Done
	Call un.LetClose
	Call un.Blank
	${If} $Left = 1
		${Say} 0 66 $Text ${INK2} "Serifu is gone, but some of the files are still there. Another program may have them open."
		StrCpy $R9 76
	${Else}
		${Say} 0 24 $Text ${INK2} "Serifu is gone."
		StrCpy $R9 44
		${If} $WantLibrary <> 1
		${AndIf} $WantFilms <> 1
			${Say} 106 20 $Small ${INK3} "Your library and downloads are still here."
		${ElseIf} $WantLibrary <> 1
			${Say} 106 20 $Small ${INK3} "Your library is still here."
		${ElseIf} $WantFilms <> 1
			${Say} 106 20 $Small ${INK3} "Your downloads are still here."
		${EndIf}
	${EndIf}
	Push "Close"
	Call un.Button
	nsDialogs::Show
FunctionEnd
