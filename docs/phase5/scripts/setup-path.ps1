param([string]$Exe, [string]$Out, [int]$Runs = 10)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
function Pct($xs, $q) { $s = $xs | Sort-Object; $s[[math]::Ceiling($q * $s.Count) - 1] }
$cond = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, "Pasang & Lanjutkan")
$rs = @()
for ($i = 1; $i -le $Runs; $i++) {
  $prof = Join-Path $Out "setup$i"; if (Test-Path $prof) { Remove-Item -Recurse -Force $prof }
  New-Item -ItemType Directory -Force $prof | Out-Null
  $env:KEEPIN_DATA_DIR = $prof
  $sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process $Exe -PassThru; $t = $null
  while ($sw.ElapsedMilliseconds -lt 10000 -and -not $t) {
    $p.Refresh()
    if ($p.MainWindowHandle -ne 0) { try { foreach ($e in $U::FromHandle($p.MainWindowHandle).FindAll($Desc, $cond)) { if ($e.Current.IsEnabled) { $t = $sw.Elapsed.TotalMilliseconds } } } catch {} }
    Start-Sleep -Milliseconds 5
  }
  if ($t) { $rs += $t }
  try { $U::FromHandle($p.MainWindowHandle).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}
  if (-not $p.WaitForExit(5000)) { Stop-Process -Id $p.Id -Force }
  Start-Sleep -Milliseconds 300
}
"set-up path (new profile, until Pasang & Lanjutkan is enabled): n={0} median={1:n0} p95={2:n0} max={3:n0} ms" -f $rs.Count, (Pct $rs 0.5), (Pct $rs 0.95), ($rs | Measure-Object -Maximum).Maximum
