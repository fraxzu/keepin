# Startup A/B for a locked or non-interactive desktop: time from launch
# until the link field ("Tempel tautan") is in the UI Automation tree and
# enabled. UI Automation cannot type into a field while the workstation is
# locked, so startup-ab.ps1 (until the field accepts text) is not usable
# then; this is a different, earlier milestone. Alternating pairs, one
# seeded profile (yt-dlp ready), no screen capture, no clipboard.
param([string]$A, [string]$Bexe, [string]$Out, [string]$Seed, [int]$Pairs = 15)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
function Pct($xs, $q) { $s = $xs | Sort-Object; $s[[math]::Ceiling($q * $s.Count) - 1] }
$prof = Join-Path $Out "present-profile"; if (Test-Path $prof) { Remove-Item -Recurse -Force $prof }
New-Item -ItemType Directory -Force $prof | Out-Null
$json = @{ schemaVersion = 1; language = "id"; theme = "system"; quality = "1080"; maxActive = 2 } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $prof "settings.json"), $json, (New-Object Text.UTF8Encoding $false))
Copy-Item -Path (Join-Path $Seed "*") -Destination $prof -Recurse -Force
$env:KEEPIN_DATA_DIR = $prof
$cond = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, "Tempel tautan")
function Once($exe) {
  $sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process -FilePath $exe -PassThru; $ready = $null
  while ($sw.ElapsedMilliseconds -lt 10000 -and -not $ready) {
    $p.Refresh()
    if ($p.MainWindowHandle -ne 0) {
      try { $e = $U::FromHandle($p.MainWindowHandle).FindFirst($Desc, $cond); if ($e -and $e.Current.IsEnabled) { $ready = $sw.Elapsed.TotalMilliseconds } } catch {}
    }
    if (-not $ready) { Start-Sleep -Milliseconds 5 }
  }
  try { $U::FromHandle($p.MainWindowHandle).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}
  if (-not $p.WaitForExit(5000)) { Stop-Process -Id $p.Id -Force }
  Start-Sleep -Milliseconds 300
  $ready
}
Once $A | Out-Null; Once $Bexe | Out-Null # warm-up, not counted
$ra = @(); $rb = @(); $loads = @()
for ($i = 0; $i -lt $Pairs; $i++) { $loads += (Get-CimInstance Win32_Processor).LoadPercentage; $x = Once $A; $y = Once $Bexe; if ($x) { $ra += $x }; if ($y) { $rb += $y } }
"A: n={0} median={1:n0} p95={2:n0} max={3:n0} ms" -f $ra.Count, (Pct $ra 0.5), (Pct $ra 0.95), ($ra | Measure-Object -Maximum).Maximum
"B: n={0} median={1:n0} p95={2:n0} max={3:n0} ms" -f $rb.Count, (Pct $rb 0.5), (Pct $rb 0.95), ($rb | Measure-Object -Maximum).Maximum
"system load before each pair: median={0}% max={1}%" -f (Pct $loads 0.5), ($loads | Measure-Object -Maximum).Maximum
