; Keepin Desktop per-user installer (PRD 9.4, 10.1), for Inno Setup 6.3 or
; later (x64compatible).
; https://jrsoftware.org/isinfo.php - free, no paid service needed.
;
; Build (after scripts\build.ps1):
;   ISCC.exe /DAppVersion=0.5.0 /DFileVersion=0.5.0.0 installer\keepin.iss
; Optional code signing, off by default: define SignTool and pass the
; command Inno runs on the installer and uninstaller, e.g. SignPath's or
; signtool's:
;   ISCC.exe /DAppVersion=0.5.0 /DSignTool=keepin "/Skeepin=signtool sign /fd sha256 /tr http://timestamp.example /td sha256 $f" installer\keepin.iss
;
; It installs for the current user only, without administrator rights,
; into %LOCALAPPDATA%\Programs\Keepin. Keepin keeps its data apart, in
; %LOCALAPPDATA%\Keepin, and updates itself beside Keepin.exe
; (Keepin.exe.prev is the last valid copy), so the folder stays the user's.

#ifndef AppVersion
  #error Pass /DAppVersion=<the version build.ps1 stamped>
#endif
; Windows' numeric file version, e.g. 0.5.0.0 for 0.5.0-phase5.
#ifndef FileVersion
  #define FileVersion "0.0.0.0"
#endif
#ifndef SourceExe
  #define SourceExe "..\dist\Keepin.exe"
#endif

[Setup]
; One AppId for every release: a newer installer upgrades in place.
AppId={{7BCC1DB0-8317-4DBE-A0E9-C9F8867F100D}
AppName=Keepin
AppVersion={#AppVersion}
AppVerName=Keepin {#AppVersion}
AppPublisher=Keepin
VersionInfoVersion={#FileVersion}
VersionInfoProductTextVersion={#AppVersion}
PrivilegesRequired=lowest
DefaultDirName={userpf}\Keepin
DisableDirPage=yes
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputDir=..\dist
OutputBaseFilename=Keepin-Setup-{#AppVersion}
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\Keepin.exe
UninstallDisplayName=Keepin
; A running Keepin is asked to close by [Code] (it saves its queue), never
; killed; MyGo apps do not answer the Restart Manager, so it is not used.
CloseApplications=no
RestartApplications=no
; Never restart Windows (PRD 9.4).
RestartIfNeededByRun=no
#ifdef SignTool
SignTool={#SignTool}
SignedUninstaller=yes
#endif

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"

[CustomMessages]
en.RemoveData=Also remove Keepin's data on this PC?%n%n%1%n%nOnly the files Keepin manages there are removed: settings, history, the queue kept between runs, diagnostics, update downloads and the components it installed (yt-dlp, FFmpeg, Deno). Any other file stays, videos and music included, even inside that folder.%n%n(Hapus juga data Keepin di PC ini? Hanya berkas yang dikelola Keepin yang dihapus. Berkas lain, termasuk video dan musik, tetap ada.)
en.CloseKeepin=Keepin is still open. Close it, then choose Retry.%n%n(Keepin masih terbuka. Tutup Keepin, lalu pilih Retry.)
en.DesktopIcon=Create a desktop shortcut

[Tasks]
Name: "desktopicon"; Description: "{cm:DesktopIcon}"; Flags: unchecked

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "Keepin.exe"; Flags: ignoreversion
; The licenses and notices (Inno Setup's among them) travel with the app.
Source: "..\LICENSE-MIT"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE-GPL"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\THIRD_PARTY_NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Keepin"; Filename: "{app}\Keepin.exe"
Name: "{autodesktop}\Keepin"; Filename: "{app}\Keepin.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\Keepin.exe"; Description: "{cm:LaunchProgram,Keepin}"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; What Keepin's own updater left beside Keepin.exe.
Type: files; Name: "{app}\Keepin.exe.prev"
Type: files; Name: "{app}\Keepin.exe.new"
Type: files; Name: "{app}\Keepin.exe.bad"
Type: dirifempty; Name: "{app}"

[Code]
// The data folder: {localappdata}\Keepin, or /KeepinData=<folder> (tests
// on an isolated profile).
function DataDir: String;
begin
  Result := ExpandConstant('{param:KeepinData|}');
  if Result = '' then
    Result := ExpandConstant('{localappdata}\Keepin');
end;

// KeepinRuns reports a Keepin.exe of this installation still running,
// window or not (it may still be saving its queue or putting an update in
// place), found by its path through WMI.
function KeepinRuns: Boolean;
var
  Locator, Service, Items: Variant;
  Path: String;
begin
  Result := False;
  Path := ExpandConstant('{app}\Keepin.exe');
  StringChangeEx(Path, '\', '\\', True);
  StringChangeEx(Path, '''', '\''', True);
  try
    Locator := CreateOleObject('WbemScripting.SWbemLocator');
    Service := Locator.ConnectServer('.', 'root\CIMV2');
    Items := Service.ExecQuery('SELECT ProcessId FROM Win32_Process WHERE ExecutablePath = ''' + Path + '''');
    Result := Items.Count > 0;
  except
    Result := FindWindowByWindowName('Keepin') <> 0;
  end;
end;

// WaitClosed waits up to Seconds for Keepin to end.
function WaitClosed(Seconds: Integer): Boolean;
var
  I: Integer;
begin
  for I := 1 to Seconds * 5 do
  begin
    if not KeepinRuns then
    begin
      Result := True;
      Exit;
    end;
    Sleep(200);
  end;
  Result := not KeepinRuns;
end;

// Before files are replaced, a running Keepin is closed the way the user
// closes it (WM_CLOSE): it saves its queue. One that asks first, as with
// downloads running, or does not end, stops the setup with a message.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  W: HWND;
begin
  Result := '';
  if not KeepinRuns then
    Exit;
  W := FindWindowByWindowName('Keepin');
  if W <> 0 then
    PostMessage(W, $0010, 0, 0);
  if not WaitClosed(60) then
    Result := CustomMessage('CloseKeepin');
end;

// The uninstaller asks to close a running Keepin; a silent one stops.
function InitializeUninstall: Boolean;
begin
  Result := True;
  while Result and KeepinRuns do
  begin
    if UninstallSilent then
      Result := False
    else
      Result := SuppressibleMsgBox(CustomMessage('CloseKeepin'), mbError, MB_RETRYCANCEL, IDCANCEL) = IDRETRY;
  end;
end;

// Before Keepin.exe goes, its data stays unless the user asks otherwise:
// "No" is the default, and a silent uninstall keeps it unless
// /KeepinRemoveData=yes is given. Keepin itself then removes only the
// files it manages; the user's files stay, media included, wherever they
// are in the folder (PRD 9.4, U18).
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Dir: String;
  Remove: Boolean;
  Code: Integer;
begin
  if CurUninstallStep <> usUninstall then
    Exit;
  Dir := DataDir;
  if not DirExists(Dir) then
    Exit;
  if UninstallSilent then
    Remove := CompareText(ExpandConstant('{param:KeepinRemoveData|no}'), 'yes') = 0
  else
    Remove := SuppressibleMsgBox(FmtMessage(CustomMessage('RemoveData'), [Dir]),
      mbConfirmation, MB_YESNO or MB_DEFBUTTON2, IDNO) = IDYES;
  if Remove then
    Exec(ExpandConstant('{app}\Keepin.exe'), '-keepin-remove-data "' + Dir + '"', '',
      SW_HIDE, ewWaitUntilTerminated, Code);
end;
