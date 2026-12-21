# Installer tests (PRD U18), isolated: the app goes to a scratch folder
# (/DIR), Keepin's data to a scratch profile (KEEPIN_DATA_DIR and the
# uninstaller's /KeepinData). Per-user: an HKCU uninstall entry and a
# Start-menu shortcut, both checked and removed. No screen capture.
param([Parameter(Mandatory)][string]$Bin, [Parameter(Mandatory)][string]$Work, [Parameter(Mandatory)][string]$Seed)
# $Seed: a profile holding a real, verified yt-dlp (bin\yt-dlp\<version>\
# and components.json), to test the start-up sweep and Hapus on it.
$ErrorActionPreference = "Stop"
trap { "ERROR at line $($_.InvocationInfo.ScriptLineNumber): $($_.InvocationInfo.Line.Trim()) :: $_"; break }
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
$appId = "{7BCC1DB0-8317-4DBE-A0E9-C9F8867F100D}_is1"
$uninstKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$appId"
$shortcut = Join-Path ([Environment]::GetFolderPath("Programs")) "Keepin.lnk"
if ((Test-Path $uninstKey) -or (Test-Path $shortcut) -or (Test-Path (Join-Path $env:LOCALAPPDATA "Programs\Keepin"))) { throw "a real Keepin install exists: not touching it" }
if (Test-Path -LiteralPath $Work) { throw "Choose a new, unused work directory" }
$app = Join-Path $Work "app"; $data = Join-Path $Work "data"; $outside = Join-Path $Work "outside"
New-Item -ItemType Directory -Force -Path $data, $outside | Out-Null
$env:KEEPIN_DATA_DIR = $data
$exe = Join-Path $app "Keepin.exe"
$old = Join-Path $Bin "Keepin-Setup-0.4.9-test.exe"; $new = Join-Path $Bin "Keepin-Setup-0.5.0-rc.1-test.exe"
$script:fails = 0
function Check([bool]$ok, [string]$what) { if ($ok) { "PASS  $what" } else { "FAIL  $what"; $script:fails++ } }
function Run-Setup([string]$setup, [string[]]$extra) { $p = Start-Process $setup -ArgumentList (@("/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/DIR=`"$app`"") + $extra) -PassThru -Wait; $p.ExitCode }
function Uninstaller { (Get-ItemProperty $uninstKey -ErrorAction SilentlyContinue).UninstallString -replace '"', '' }
function Run-Uninstall([string[]]$extra) { $u = Uninstaller; $p = Start-Process $u -ArgumentList (@("/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/KeepinData=`"$data`"") + $extra) -PassThru -Wait; Start-Sleep -Seconds 2; $p.ExitCode }
function Probe { if (Test-Path $exe) { (& $exe -keepin-probe | Out-String).Trim() } else { "" } }
function Start-K { $p = Start-Process $exe -PassThru; $d = (Get-Date).AddSeconds(20); while ($p.MainWindowHandle -eq 0 -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100; $p.Refresh() }; $p }
function Close-K($p) { try { $U::FromHandle($p.MainWindowHandle).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}; if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force }; Start-Sleep -Milliseconds 500 }
function KeepinProcs { @(Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith($Work, [StringComparison]::OrdinalIgnoreCase) }) }
function Hash([string]$p) { (Get-FileHash $p -Algorithm SHA256).Hash }

"--- clean install (0.4.9-test)"
Check ((Run-Setup $old @()) -eq 0) "setup exits 0"
Check ((Probe) -eq "0.4.9-test") "Keepin.exe answers 0.4.9-test"
Check (Test-Path $uninstKey) "per-user uninstall entry (HKCU)"
Check (Test-Path $shortcut) "Start-menu shortcut"
$lnk = (New-Object -ComObject WScript.Shell).CreateShortcut($shortcut)
Check ($lnk.TargetPath -eq $exe) "the shortcut opens the installed Keepin.exe"
Check (-not (Test-Path (Join-Path ([Environment]::GetFolderPath("Desktop")) "Keepin.lnk"))) "no desktop shortcut unless asked"

"--- upgrade to 0.5.0-rc.1-test"
Check ((Run-Setup $new @()) -eq 0) "upgrade exits 0"
Check ((Probe) -eq "0.5.0-rc.1-test") "Keepin.exe answers 0.5.0-rc.1-test"
Check ((Get-ItemProperty $uninstKey).DisplayVersion -eq "0.5.0-rc.1-test") "one entry, new version"
Check (@(Get-ChildItem "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall" | Where-Object { $_.PSChildName -like "*7BCC1DB0*" }).Count -eq 1) "a single uninstall entry"

"--- install again (same version)"
Check ((Run-Setup $new @()) -eq 0) "reinstall exits 0"
Check ((Probe) -eq "0.5.0-rc.1-test") "still 0.5.0-rc.1-test"

"--- setup while Keepin runs"
$p = Start-K
Check ($p.MainWindowHandle -ne 0) "Keepin runs from the installed folder"
Check ((Run-Setup $new @("/CLOSEAPPLICATIONS")) -eq 0) "setup closes Keepin and exits 0"
Check ($p.HasExited) "Keepin was closed, not left running"
Check ((Probe) -eq "0.5.0-rc.1-test") "files in place"

"--- update and rollback in the installed folder"
$upd = Join-Path $data "updates"; New-Item -ItemType Directory -Force -Path $upd | Out-Null
$v2 = Join-Path $Bin "v2\Keepin.exe"; $h2 = (Hash $v2).ToLower(); $ready = "Keepin-" + $h2.Substring(0, 16) + ".exe"
Copy-Item $v2 (Join-Path $upd $ready); Copy-Item (Join-Path $Bin "manifest-beta.json") (Join-Path $upd "manifest-beta.json")
$serial = (Get-Content (Join-Path $Bin "manifest-beta.json") -Raw | ConvertFrom-Json).signed.version
$state = @{ schemaVersion = 1; channel = "beta"; floors = @{ beta = @{ version = $serial } }; checkedAt = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ"); available = @{ version = "0.5.0-rc.2-test"; url = "https://example.invalid/Keepin.exe"; size = (Get-Item $v2).Length; sha256 = $h2 }; ready = $ready } | ConvertTo-Json -Depth 5
[IO.File]::WriteAllText((Join-Path $upd "update.json"), $state)
# The set-up would show on this profile; the update applies on close all the same.
$p = Start-K; Start-Sleep -Seconds 2; Close-K $p
Check ((Probe) -eq "0.5.0-rc.2-test") "the update was put in place on close"
Check (Test-Path "$exe.prev") "Keepin.exe.prev kept"
$r = Get-Content (Join-Path $upd "apply.json") -Raw | ConvertFrom-Json
$r.phase = "installed"; $r | Add-Member -Force -NotePropertyName starts -NotePropertyValue 2
[IO.File]::WriteAllText((Join-Path $upd "apply.json"), ($r | ConvertTo-Json -Depth 5))
$p = Start-Process $exe -PassThru; $p.WaitForExit(20000) | Out-Null; Start-Sleep -Seconds 3
Check ((Probe) -eq "0.5.0-rc.1-test") "a version that does not come up is taken back"
foreach ($k in KeepinProcs) { Close-K $k }
Start-Sleep -Seconds 1

"--- the user's files in every folder Keepin uses, a real yt-dlp, the start-up sweep and Hapus"
Copy-Item -Path (Join-Path $Seed "*") -Destination $data -Recurse -Force
$ver = (Get-ChildItem (Join-Path $data "bin\yt-dlp") -Directory | Select-Object -First 1).Name
$ytexe = Join-Path $data "bin\yt-dlp\$ver\yt-dlp.exe"
$mine = @((Join-Path $data "Video saya.mp4"), (Join-Path $data "logs\rekaman.mp4"), (Join-Path $data "bin\catatan.txt"),
  (Join-Path $data "staging\film.mp4"), (Join-Path $data "staging\project\pribadi.mp3"),
  (Join-Path $data "bin\yt-dlp\old\klip.mp4"), (Join-Path $data "bin\ffmpeg\music\lokal.m4a"),
  (Join-Path $data "bin\yt-dlp\$ver\catatan-di-folder-komponen.txt"),
  (Join-Path $data "cache\yt-dlp\my-videos\footage.m4v"), (Join-Path $data "cache\deno\budget.xlsx"),
  (Join-Path $data "updates\Keepin-fedcba9876543210.exe"),
  (Join-Path $outside "di-luar.mp4"), (Join-Path $app "catatan-saya.txt"),
  # Codex review RC3-02: named like an atomic write's copy, and RC3-01: a
  # file put at a partial download's path while Keepin was stopped.
  (Join-Path $data ".settings-personal.json"), (Join-Path $data ".history.json-family.mp4"),
  (Join-Path $data ".history.json.damaged-photo.jpg"), (Join-Path $data "updates\.manifest.json-notes.txt"),
  (Join-Path $data "logs\.keepin.log-photo.jpg"), (Join-Path $data "staging\deno-9.9.9.part"))
$sums = @{}
$i = 0
foreach ($f in $mine) {
  New-Item -ItemType Directory -Force -Path (Split-Path $f) | Out-Null
  [IO.File]::WriteAllBytes($f, [Text.Encoding]::UTF8.GetBytes("milik pengguna $i " + [guid]::NewGuid()))
  $sums[$f] = Hash $f; $i++
}
# The ledger holds deno-9.9.9.part open since a few seconds ago, as a stop
# during a download leaves it; the file there now is the user's (RC3-01).
$ledgerPath = Join-Path $data "owned.json"
$ledger = if (Test-Path $ledgerPath) { Get-Content $ledgerPath -Raw | ConvertFrom-Json } else { [pscustomobject]@{ schemaVersion = 1; files = [pscustomobject]@{} } }
if (-not $ledger.files) { $ledger | Add-Member -Force -NotePropertyName files -NotePropertyValue ([pscustomobject]@{}) }
$ledger.files | Add-Member -Force -NotePropertyName "staging/deno-9.9.9.part" -NotePropertyValue ([pscustomobject]@{ open = $true; since = (Get-Date).ToUniversalTime().AddSeconds(-4).ToString("o") })
[IO.File]::WriteAllText($ledgerPath, ($ledger | ConvertTo-Json -Depth 6))
# A copy of history.json an atomic write left at a stop: its name carries
# its content's SHA-256, so it goes at the next start (RC3-02).
$histBody = [Text.Encoding]::UTF8.GetBytes("{`"schemaVersion`":1}`n")
$histSum = -join ([Security.Cryptography.SHA256]::Create().ComputeHash($histBody) | ForEach-Object { $_.ToString("x2") })
$ownCopy = Join-Path $data ".history.json-0123456789abcdef-$histSum.tmp"
[IO.File]::WriteAllBytes($ownCopy, $histBody)
function Check-Mine([string]$when) {
  $bad = @($mine | Where-Object { -not (Test-Path $_) -or (Hash $_) -ne $sums[$_] })
  Check ($bad.Count -eq 0) "every user file byte-identical $when ($($mine.Count) files$(if ($bad.Count) { '; changed: ' + ($bad -join ', ') }))"
}
function Find-With($p, [string]$name, $pattern) {
  $c = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, $name)
  try { foreach ($e in $U::FromHandle($p.MainWindowHandle).FindAll($Desc, $c)) { $o = $null; if ($e.Current.IsEnabled -and $e.TryGetCurrentPattern($pattern, [ref]$o)) { return $o } } } catch {}
  $null
}
function Invoke-Name($p, [string]$name) {
  $d = (Get-Date).AddSeconds(10)
  while ((Get-Date) -lt $d) { $p.Refresh(); $o = Find-With $p $name ([System.Windows.Automation.InvokePattern]::Pattern); if ($o) { $o.Invoke(); return $true }; Start-Sleep -Milliseconds 200 }
  $false
}
$p = Start-K
Start-Sleep -Seconds 3
Check (Test-Path $ytexe) "the start-up sweep keeps the installed yt-dlp"
Check (-not (Test-Path $ownCopy)) "the start removes the copy an atomic write left (proven by its content)"
Check-Mine "after the start-up sweep"
Check (Invoke-Name $p "Pengaturan") "Settings opened"
Check (Invoke-Name $p "Hapus yt-dlp") "Hapus yt-dlp"
$d = (Get-Date).AddSeconds(15); while ((Test-Path $ytexe) -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 300 }
Check (-not (Test-Path $ytexe)) "Hapus removed Keepin's yt-dlp.exe"
Check-Mine "after Hapus yt-dlp"
Check ((Run-Uninstall @()) -ne 0) "a silent uninstall while Keepin runs stops"
Check (Test-Path $exe) "and Keepin stays installed"
Close-K $p
$p = Start-K; Start-Sleep -Seconds 2; Close-K $p
Check-Mine "after another start (sweep)"

"--- silent uninstall, data kept"
$before = @(Get-ChildItem $data -Recurse -File | ForEach-Object { $_.FullName })
Check ((Run-Uninstall @()) -eq 0) "uninstall exits 0"
Check (-not (Test-Path $exe)) "Keepin.exe removed"
Check (-not (Test-Path "$exe.prev") -and -not (Test-Path "$exe.bad") -and -not (Test-Path "$exe.new")) "the updater's copies removed"
Check (-not (Test-Path $uninstKey)) "uninstall entry removed"
Check (-not (Test-Path $shortcut)) "shortcut removed"
$after = @(Get-ChildItem $data -Recurse -File | ForEach-Object { $_.FullName })
Check ($before.Count -eq $after.Count -and $before.Count -gt 3) "every data file kept ($($after.Count))"
Check-Mine "after a silent uninstall keeping data"
Check (@(Get-ChildItem $app -Force | Where-Object { $_.Name -like "unins*" }).Count -eq 0) "no uninstaller left in the app folder"

"--- reinstall, then silent uninstall removing Keepin's data"
Check ((Run-Setup $new @()) -eq 0) "reinstall exits 0"
$p = Start-K; Start-Sleep -Seconds 2; Close-K $p
Check ((Run-Uninstall @("/KeepinRemoveData=yes")) -eq 0) "uninstall with data removal exits 0"
foreach ($f in @("settings.json", "components.json", "owned.json", "updates\update.json", "updates\manifest.json", "updates\manifest-beta.json", "updates\apply.json")) { Check (-not (Test-Path (Join-Path $data $f))) "removed: $f" }
Check-Mine "after an uninstall removing Keepin's data"

"--- interactive uninstall: Yes, then Yes to the data question"
Check ((Run-Setup $new @()) -eq 0) "install exits 0"
$p = Start-K; Start-Sleep -Seconds 2; Close-K $p
Set-Content -Path (Join-Path $data "logs\keepin.log") -Value "x"
$unProc = Start-Process (Uninstaller) -ArgumentList @("/KeepinData=`"$data`"") -PassThru
Add-Type -Namespace W -Name U -MemberDefinition '[DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, IntPtr l);'
function Click-In([string]$titleLike, [string]$button, [int]$secs) {
  # Inno draws its own dialog buttons: a click is BM_CLICK to the button's
  # window, found in the uninstaller's own dialog only.
  $d = (Get-Date).AddSeconds($secs)
  while ((Get-Date) -lt $d) {
    foreach ($w in $U::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children, [System.Windows.Automation.Condition]::TrueCondition)) {
      if ($w.Current.Name -like $titleLike) {
        foreach ($b in $w.FindAll($Desc, [System.Windows.Automation.Condition]::TrueCondition)) {
          if ($b.Current.Name -eq $button -and $b.Current.NativeWindowHandle -ne 0) {
            [W.U]::SendMessage([IntPtr]$b.Current.NativeWindowHandle, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
            Start-Sleep -Milliseconds 500
            return $true
          }
        }
      }
    }
    Start-Sleep -Milliseconds 200
  }
  $false
}
Check (Click-In "*Keepin*Uninstall*" "Yes" 30) "confirm the uninstall"
Check (Click-In "*Keepin*Uninstall*" "Yes" 30) "Yes to removing Keepin's data"
Check (Click-In "*Keepin*Uninstall*" "OK" 60) "finished"
Start-Sleep -Seconds 3
Check (-not (Test-Path (Join-Path $data "logs\keepin.log"))) "Keepin's log removed"
Check-Mine "after the interactive uninstall with data removal"

"--- leftovers"
Check ((KeepinProcs).Count -eq 0) "no process left"
Check (-not (Test-Path $uninstKey) -and -not (Test-Path $shortcut)) "no entry, no shortcut"
$left = @(Get-ChildItem $app -Recurse -Force -ErrorAction SilentlyContinue | ForEach-Object { $_.Name })
Check (($left -join ",") -eq "catatan-saya.txt") "the app folder holds only the user's file ($($left -join ','))"
Check (-not (Test-Path (Join-Path $env:LOCALAPPDATA "Keepin"))) "the real profile folder was never created"
"failures: $script:fails"
