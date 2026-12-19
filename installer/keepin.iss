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
; A running Keepin is asked to close (it saves its queue), never killed.
CloseApplications=yes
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
en.RemoveData=Also remove Keepin's data on this PC?%n%n%1%n%nThis removes settings, history, the queue kept between runs, diagnostics and the optional components (yt-dlp, FFmpeg, Deno) Keepin installed.%n%nYour downloaded videos and music are NOT removed.%n%n(Hapus juga data Keepin di PC ini? Pengaturan, riwayat, antrean, diagnostik dan komponen tambahan dihapus. Video dan musik hasil unduhan TIDAK dihapus.)
en.DesktopIcon=Create a desktop shortcut

[Tasks]
Name: "desktopicon"; Description: "{cm:DesktopIcon}"; Flags: unchecked

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "Keepin.exe"; Flags: ignoreversion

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
// After the app is removed, the data folder is offered for removal too,
// "No" chosen by default and never in a silent uninstall (PRD 10.1: the
// uninstaller explains what can go, and never removes the user's media).
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  DataDir: String;
begin
  if CurUninstallStep <> usPostUninstall then
    Exit;
  DataDir := ExpandConstant('{localappdata}\Keepin');
  if UninstallSilent or not DirExists(DataDir) then
    Exit;
  // Keepin.exe still there means Keepin still runs: its data is in use and
  // is not offered for removal.
  if FileExists(ExpandConstant('{app}\Keepin.exe')) then
    Exit;
  if SuppressibleMsgBox(FmtMessage(CustomMessage('RemoveData'), [DataDir]),
      mbConfirmation, MB_YESNO or MB_DEFBUTTON2, IDNO) = IDYES then
    DelTree(DataDir, True, True, True);
end;
