# U24-U26 on the real Keepin.exe, isolated profile, UI Automation only
# (no screen capture, clipboard untouched). Network: yt-dlp from its
# official release, and YouTube lookups of Big Buck Bunny (Blender Foundation, CC BY).
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$Work)
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
if (Test-Path $Work) { Remove-Item -Recurse -Force $Work }
$prof = (New-Item -ItemType Directory -Force -Path (Join-Path $Work "profile")).FullName
$json = @{ schemaVersion = 1; language = "id"; theme = "light"; quality = "1080"; maxActive = 2 } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $prof "settings.json"), $json, (New-Object Text.UTF8Encoding $false))
$env:KEEPIN_DATA_DIR = $prof
$sample = "https://www.youtube.com/watch?v=aqz-KE-bpKQ"
$script:fails = 0
function Check([bool]$ok, [string]$what) { if ($ok) { "PASS  $what" } else { "FAIL  $what"; $script:fails++ } }
function Start-K { Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Exe } | Stop-Process -Force; $p = Start-Process -FilePath $Exe -PassThru; $sw = [Diagnostics.Stopwatch]::StartNew(); while ($p.MainWindowHandle -eq 0 -and $sw.ElapsedMilliseconds -lt 20000) { Start-Sleep -Milliseconds 50; $p.Refresh() }; $p }
function Root($p) { $p.Refresh(); $U::FromHandle($p.MainWindowHandle) }
function Find-Name($p, [string]$name) {
  $c = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, $name)
  try { (Root $p).FindFirst($Desc, $c) } catch { $null }
}
function Has-Text($p, [string]$sub) {
  try {
    foreach ($e in (Root $p).FindAll($Desc, [System.Windows.Automation.Condition]::TrueCondition)) { if ($e.Current.Name -like "*$sub*") { return $true } }
  } catch {}
  $false
}
function Wait-For($p, [scriptblock]$cond, [int]$secs) { $d = (Get-Date).AddSeconds($secs); while ((Get-Date) -lt $d) { if (& $cond) { return $true }; Start-Sleep -Milliseconds 200 }; $false }
function Find-With($p, [string]$name, $pattern) {
  $c = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, $name)
  try { foreach ($e in (Root $p).FindAll($Desc, $c)) { $o = $null; if ($e.TryGetCurrentPattern($pattern, [ref]$o)) { return $o } } } catch {}
  $null
}
function Invoke-Name($p, [string]$name) {
  $d = (Get-Date).AddSeconds(5)
  while ((Get-Date) -lt $d) {
    $c = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, $name)
    try {
      foreach ($e in (Root $p).FindAll($Desc, $c)) {
        $o = $null
        if ($e.Current.IsEnabled -and $e.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$o)) { $o.Invoke(); return }
      }
    } catch {}
    Start-Sleep -Milliseconds 150
  }
  throw "no enabled, invokable '$name'"
}
function Set-Field($p, [string]$text) {
  $d = (Get-Date).AddSeconds(5); $o = $null
  while (-not $o -and (Get-Date) -lt $d) { $o = Find-With $p "Tempel tautan" ([System.Windows.Automation.ValuePattern]::Pattern); if (-not $o) { Start-Sleep -Milliseconds 150 } }
  if (-not $o) { Dump $p "no-field"; throw "no link field" }
  $o.SetValue($text)
}
function Dump($p, [string]$tag) {
  $names = @(); try { foreach ($e in (Root $p).FindAll($Desc, [System.Windows.Automation.Condition]::TrueCondition)) { if ($e.Current.Name) { $names += $e.Current.Name } } } catch {}
  "  [$tag] screen: " + (($names | Select-Object -Unique) -join " | ")
}
function Close-K($p) { try { (Root $p).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}; if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force } ; Start-Sleep -Milliseconds 500 }
function Children($p) { @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($p.Id)") }
function Conns($p) { @(Get-NetTCPConnection -OwningProcess $p.Id -ErrorAction SilentlyContinue | Where-Object { $_.State -eq "Established" -and $_.RemoteAddress -notin @("127.0.0.1", "::1") }) }
function YtDlpRunning { @(Get-Process -Name "yt-dlp" -ErrorAction SilentlyContinue | Where-Object { $_.Path -like "$prof*" }).Count -gt 0 }

"--- U24: new profile, Nanti, reopen, a YouTube link"
$sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-K
$ok = Wait-For $p { $e = Find-Name $p "Pasang & Lanjutkan"; $e -and $e.Current.IsEnabled } 20
"set-up interactive after {0:n0} ms (single observation)" -f $sw.Elapsed.TotalMilliseconds
Check $ok "the set-up shows Pasang & Lanjutkan"
Check (Has-Text $p "Siapkan Keepin untuk mengunduh") "its title"
Check ((Find-Name $p "Nanti") -ne $null) "Nanti offered"
Check (-not (Test-Path (Join-Path $prof "bin\yt-dlp"))) "nothing downloaded before consent"
Invoke-Name $p "Nanti"
Check (Wait-For $p { (Find-Name $p "Tempel tautan") -ne $null } 10) "Nanti opens Keepin"
Close-K $p
$p = Start-K
Check (Wait-For $p { (Find-Name $p "Tempel tautan") -ne $null } 15) "reopened on the screens"
Check (-not (Has-Text $p "Siapkan Keepin untuk mengunduh")) "the set-up is not asked again"
Check (Has-Text $p "Pencarian dan unduhan menunggu yt-dlp") "the banner says search waits"
Set-Field $p $sample; Invoke-Name $p "Cari"
Check (Wait-For $p { Has-Text $p "Komponen untuk yt-dlp" } 10) "the link waits with Menunggu yt-dlp"
Start-Sleep -Seconds 3
Check ((Conns $p).Count -eq 0) "no network connection from Keepin"
Check ((Children $p).Count -eq 0 -and -not (YtDlpRunning)) "no child process, no yt-dlp"
Invoke-Name $p "Riwayat"; Check (Wait-For $p { Has-Text $p "Riwayat" } 5) "History opens"
Invoke-Name $p "Pengaturan"; Check (Wait-For $p { Has-Text $p "Komponen" } 5) "Settings open"
Check (Has-Text $p "Wajib") "yt-dlp is labelled Wajib"
Invoke-Name $p "Unduh"

"--- U25: Pasang, Batal, Pasang; the link goes on once; Hapus holds it again"
Check (Wait-For $p { (Find-Name $p "Pasang yt-dlp") -ne $null } 10) "Pasang yt-dlp in the link's request"
Invoke-Name $p "Pasang yt-dlp"
Check (Wait-For $p { (Find-Name $p "Batal") -ne $null } 10) "Batal while installing"
Invoke-Name $p "Batal"
Check (Wait-For $p { (Find-Name $p "Pasang yt-dlp") -ne $null -or (Find-Name $p "Coba lagi") -ne $null } 15) "Batal stops and keeps the link's request"
Check (-not (Test-Path (Join-Path $prof "bin\yt-dlp"))) "nothing installed after Batal"
if ((Find-Name $p "Pasang yt-dlp")) { Invoke-Name $p "Pasang yt-dlp" } else { Invoke-Name $p "Coba lagi" }
$found = Wait-For $p { Has-Text $p "Big Buck Bunny" } 180
Check $found "verified install, then the same lookup goes on (title shown)"
if (-not $found) { Dump $p "after-install" }
Check ((Children $p).Count -eq 0) "no child process left after the lookup"
Invoke-Name $p "Pengaturan"
Check (Wait-For $p { (Find-Name $p "Hapus yt-dlp") -ne $null } 10) "Hapus yt-dlp offered"
Invoke-Name $p "Hapus yt-dlp"
Check (Wait-For $p { Has-Text $p "Pencarian dan unduhan menunggu yt-dlp" } 10) "Hapus holds search again"
Check (-not (Test-Path (Join-Path $prof "bin\yt-dlp\*\yt-dlp.exe"))) "yt-dlp files removed"
Invoke-Name $p "Unduh"
Set-Field $p "https://youtu.be/aqz-KE-bpKQ"; Invoke-Name $p "Cari"
Check (Wait-For $p { Has-Text $p "Komponen untuk yt-dlp" } 10) "a search after Hapus waits again"
Start-Sleep -Seconds 3
Check (-not (Test-Path (Join-Path $prof "bin\yt-dlp\*\yt-dlp.exe"))) "nothing reinstalled by itself"
$s = Get-Content (Join-Path $prof "settings.json") -Raw | ConvertFrom-Json
Check (-not $s.components.'yt-dlp') "the consent was withdrawn"
Invoke-Name $p "Pasang yt-dlp"
Check (Wait-For $p { Has-Text $p "Big Buck Bunny" } 180) "installed again with a new consent"
Close-K $p

"--- U26: ready profile, idle, no child process; a missing file asks Perbaiki"
$p = Start-K
Check (Wait-For $p { (Find-Name $p "Tempel tautan") -ne $null } 15) "reopened"
Check (Wait-For $p { -not (Has-Text $p "Memeriksa yt-dlp") } 10) "the start check ends"
Check (-not (Has-Text $p "Siapkan Keepin untuk mengunduh")) "no set-up for a ready profile"
Check (-not (Has-Text $p "menunggu yt-dlp")) "search is open"
Start-Sleep -Seconds 60
Check ((Children $p).Count -eq 0 -and -not (YtDlpRunning)) "60 s idle: no child process, no yt-dlp"
Close-K $p
Get-ChildItem (Join-Path $prof "bin\yt-dlp") -Recurse -Filter "yt-dlp.exe" | Remove-Item -Force
$p = Start-K
Check (Wait-For $p { Has-Text $p "yt-dlp perlu diperbaiki" } 15) "a missing file asks for repair"
Check ((Find-Name $p "Perbaiki") -ne $null) "Perbaiki offered"
Set-Field $p $sample; Invoke-Name $p "Cari"
Start-Sleep -Seconds 3
Check (-not (Has-Text $p "Big Buck Bunny") -and (Conns $p).Count -eq 0) "no search before the repair"
Invoke-Name $p "Perbaiki"
Check (Wait-For $p { Has-Text $p "Big Buck Bunny" } 180) "repaired, then the search goes on"
Close-K $p
Check (@(Get-Process -Name Keepin -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Exe }).Count -eq 0) "no Keepin left running"
"failures: $script:fails"
