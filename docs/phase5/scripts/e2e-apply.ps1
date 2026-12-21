# End-to-end check of apply on close, health and rollback with real Keepin
# builds, in a temporary profile. Only Keepin's own windows are touched
# (WM_CLOSE); nothing is captured.
param([string]$Bin, [string]$Work)
$ErrorActionPreference = "Stop"
$v1 = Join-Path $Bin "Keepin-0.5.0-e2e.1.exe"
$v2 = Join-Path $Bin "Keepin-0.5.0-e2e.2.exe"
if (Test-Path -LiteralPath $Work) { throw "Choose a new, unused work directory" }
$appDir = Join-Path $Work "app"; $dataDir = Join-Path $Work "data"; $updDir = Join-Path $dataDir "updates"
New-Item -ItemType Directory -Force $appDir, $updDir | Out-Null
$exePath = Join-Path $appDir "Keepin.exe"
Copy-Item $v1 $exePath
$h1 = (Get-FileHash $v1 -Algorithm SHA256).Hash.ToLower()
$h2 = (Get-FileHash $v2 -Algorithm SHA256).Hash.ToLower()
$size2 = (Get-Item $v2).Length
$readyName = "Keepin-" + $h2.Substring(0, 16) + ".exe"
Copy-Item $v2 (Join-Path $updDir $readyName)
# The signed manifest kept from a check, and update.json as a check and a
# download leave them; checked just now, so nothing is fetched.
Copy-Item (Join-Path $Bin "manifest-beta.json") (Join-Path $updDir "manifest-beta.json")
$serial = ((Get-Content (Join-Path $Bin "manifest-beta.json") -Raw | ConvertFrom-Json).signed.version)
$checked = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$state = @{ schemaVersion = 1; channel = "beta"; floors = @{ beta = @{ version = $serial } }; checkedAt = $checked; available = @{ version = "0.5.0-e2e.2"; url = "https://example.invalid/Keepin.exe"; size = $size2; sha256 = $h2 }; ready = $readyName } | ConvertTo-Json -Depth 5
[IO.File]::WriteAllText((Join-Path $updDir "update.json"), $state)
$env:KEEPIN_DATA_DIR = $dataDir

function Hash-Of([string]$p) { if (Test-Path $p) { (Get-FileHash $p -Algorithm SHA256).Hash.ToLower() } else { "missing" } }
function Read-Apply { $f = Join-Path $updDir "apply.json"; if (Test-Path $f) { Get-Content $f -Raw | ConvertFrom-Json } else { $null } }
function Wait-Window($proc, [int]$secs) {
  $deadline = (Get-Date).AddSeconds($secs)
  while ((Get-Date) -lt $deadline) { $proc.Refresh(); if ($proc.MainWindowHandle -ne 0) { return $true }; Start-Sleep -Milliseconds 200 }
  return $false
}
function Close-Keepin($proc) {
  [void]$proc.CloseMainWindow()
  if (-not $proc.WaitForExit(30000)) { $proc.Kill(); throw "Keepin did not close" }
}
function Find-Keepin { Get-Process -Name Keepin -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exePath } }
$fails = 0
function Check([bool]$ok, [string]$what) { if ($ok) { "PASS  $what" } else { "FAIL  $what"; $script:fails++ } }

"--- 0. a build without the update channel (0.5.0-e2e.0, older than the offer), same profile: closing applies nothing"
Copy-Item (Join-Path $Bin "Keepin-nochannel.exe") $exePath -Force
$p = Start-Process $exePath -PassThru
Check (Wait-Window $p 20) "no-channel window shows"
Start-Sleep -Seconds 2
Close-Keepin $p
Check (-not (Test-Path "$exePath.prev")) "no-channel build swapped nothing"
Check ((Get-FileHash $exePath -Algorithm SHA256).Hash.ToLower() -ne $h2) "Keepin.exe is not v2"
Copy-Item $v1 $exePath -Force

"--- 1. v1 runs with v2 downloaded; closing it applies v2"
$p = Start-Process $exePath -PassThru
Check (Wait-Window $p 20) "v1 window shows"
Start-Sleep -Seconds 2
Close-Keepin $p
Check ((Hash-Of $exePath) -eq $h2) "Keepin.exe is v2 after close"
Check ((Hash-Of "$exePath.prev") -eq $h1) "Keepin.exe.prev is v1"
Check (-not (Test-Path "$exePath.new")) "no Keepin.exe.new left"
$r = Read-Apply
Check ($r.phase -eq "installed" -and $r.from -eq "0.5.0-e2e.1" -and $r.to -eq "0.5.0-e2e.2") "apply.json installed v1 -> v2 ($($r.phase))"

"--- 2. v2 starts, shows its window 12 s, closes: healthy, download removed"
$p = Start-Process $exePath -PassThru
Check (Wait-Window $p 20) "v2 window shows"
Start-Sleep -Seconds 12
$r = Read-Apply
Check ($r.phase -eq "healthy") "healthy after 10 s with the window ($($r.phase))"
Close-Keepin $p
Check (-not (Test-Path (Join-Path $updDir $readyName))) "applied download removed"
Check ((Hash-Of "$exePath.prev") -eq $h1) "last valid copy kept"

"--- 3. v2 as if it failed twice: the third start takes it back"
$r = Read-Apply
$r.phase = "installed"; $r | Add-Member -Force -NotePropertyName starts -NotePropertyValue 2
[IO.File]::WriteAllText((Join-Path $updDir "apply.json"), ($r | ConvertTo-Json -Depth 5))
$p = Start-Process $exePath -PassThru
Check ($p.WaitForExit(20000)) "v2 exits at once"
Start-Sleep -Seconds 2
Check ((Hash-Of $exePath) -eq $h1) "Keepin.exe is v1 again"
$back = $null
$deadline = (Get-Date).AddSeconds(20)
while (-not $back -and (Get-Date) -lt $deadline) { $back = Find-Keepin | Select-Object -First 1; Start-Sleep -Milliseconds 300 }
Check ($null -ne $back) "v1 was started in its place"
if ($back) {
  Check (Wait-Window $back 20) "v1 window shows"
  Start-Sleep -Seconds 2
  $r = Read-Apply
  Check ($r.phase -eq "rolledback" -and -not $r.notice -and ($r.refused -contains $h2)) "apply.json rolled back, told once, v2 refused"
  Check (-not (Test-Path "$exePath.bad")) "Keepin.exe.bad removed by v1"
  Close-Keepin $back
}
Check (-not (Find-Keepin)) "no Keepin left running"
"failures: $fails"
if ($fails) { exit 1 }
