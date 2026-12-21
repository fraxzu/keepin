# First-launch RAM trace for PRD 12.1's temporary exception (Phase 5):
# records Keepin's first launch from a brand-new folder and a second launch,
# with Windows Performance Recorder, and samples its private working set.
#
# Run in an elevated PowerShell (WPR needs Administrator). It changes no
# Windows setting: no heap-tracing registry key, no driver; it records with
# WPR's built-in profiles and stops the trace at the end, even on failure.
#
#   powershell -ExecutionPolicy Bypass -File scripts\wpr-first-launch.ps1 -Exe dist\Keepin.exe
#
# Output, in -Out (default %TEMP%\keepin-wpr-<time>): first.etl (the traced
# first launch) and samples.txt (with the second launch's working set). Keep them for the analysis; they hold process names and
# paths of this computer, so they are not committed or uploaded.
param(
  [Parameter(Mandatory)][string]$Exe,
  [string]$Out = (Join-Path $env:TEMP ("keepin-wpr-" + (Get-Date -Format "yyyyMMdd-HHmmss")))
)
$ErrorActionPreference = "Stop"
$admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) { throw "Run this in an elevated PowerShell (WPR needs Administrator)." }
New-Item -ItemType Directory -Force -Path $Out | Out-Null
$samples = Join-Path $Out "samples.txt"

function Measure-Launch([string]$name) {
  # A brand-new install folder and profile for each run.
  $dir = Join-Path $Out "$name-app"; $prof = Join-Path $Out "$name-profile"
  New-Item -ItemType Directory -Force -Path $dir, $prof | Out-Null
  Copy-Item $Exe (Join-Path $dir "Keepin.exe")
  $env:KEEPIN_DATA_DIR = $prof
  & wpr.exe -start GeneralProfile -start VirtualAllocation -start ReferenceSet -filemode | Out-Null
  try {
    $p = Start-Process (Join-Path $dir "Keepin.exe") -PassThru
    Start-Sleep -Seconds 30
    $ws = @()
    for ($i = 0; $i -lt 30; $i++) {
      $ws += [int64](Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate
      Start-Sleep -Seconds 1
    }
  } finally {
    & wpr.exe -stop (Join-Path $Out "$name.etl") | Out-Null
  }
  $s = $ws | Sort-Object
  "{0}: private working set p50 {1:N2} MB, p95 {2:N2} MB, max {3:N2} MB (decimal)" -f $name, ($s[14] / 1e6), ($s[28] / 1e6), ($s[-1] / 1e6) | Tee-Object -FilePath $samples -Append
  $p.CloseMainWindow() | Out-Null
  if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force }
  Start-Sleep -Seconds 2
  # The second launch runs from the same folder and profile.
  if ($name -eq "first") {
    $p = Start-Process (Join-Path $dir "Keepin.exe") -PassThru
    Start-Sleep -Seconds 30
    $ws2 = [int64](Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate
    "second launch, same folder: private working set {0:N2} MB (decimal)" -f ($ws2 / 1e6) | Tee-Object -FilePath $samples -Append
    $p.CloseMainWindow() | Out-Null
    if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force }
  }
}

Measure-Launch "first"
"Traces and samples: $Out"
