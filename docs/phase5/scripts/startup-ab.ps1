param([string]$A, [string]$Bexe, [string]$Out, [string]$Seed, [int]$Pairs = 20)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
function Pct($xs, $q) { $s = $xs | Sort-Object; $s[[math]::Ceiling($q * $s.Count) - 1] }
$prof = Join-Path $Out "startup-profile"; if (Test-Path $prof) { Remove-Item -Recurse -Force $prof }
New-Item -ItemType Directory -Force $prof | Out-Null
$json = @{ schemaVersion = 1; language = "id"; theme = "system"; quality = "1080"; maxActive = 2 } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $prof "settings.json"), $json, (New-Object Text.UTF8Encoding $false))
Copy-Item -Path (Join-Path $Seed "*") -Destination $prof -Recurse -Force
$env:KEEPIN_DATA_DIR = $prof
$cond = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, "Tempel tautan")
function Once($exe) {
  $sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process -FilePath $exe -PassThru; $ready = $null
  while ($sw.ElapsedMilliseconds -lt 10000) {
    $p.Refresh()
    if ($p.MainWindowHandle -ne 0) {
      try { foreach ($e in $U::FromHandle($p.MainWindowHandle).FindAll($Desc, $cond)) { $o = $null; if ($e.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$o)) { $o.SetValue("k"); if ($o.Current.Value -eq "k") { $ready = $sw.Elapsed.TotalMilliseconds; break } } } } catch {}
      if ($ready) { break }
    }
    Start-Sleep -Milliseconds 5
  }
  try { $U::FromHandle($p.MainWindowHandle).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}
  if (-not $p.WaitForExit(5000)) { Stop-Process -Id $p.Id -Force }
  Start-Sleep -Milliseconds 300
  $ready
}
$ra = @(); $rb = @(); $loads = @()
for ($i = 0; $i -lt $Pairs; $i++) { $loads += (Get-CimInstance Win32_Processor).LoadPercentage; $x = Once $A; $y = Once $Bexe; if ($x) { $ra += $x }; if ($y) { $rb += $y } }
"old 68042fa: n={0} median={1:n0} p95={2:n0} max={3:n0} ms" -f $ra.Count, (Pct $ra 0.5), (Pct $ra 0.95), ($ra | Measure-Object -Maximum).Maximum
"rc1 298f922: n={0} median={1:n0} p95={2:n0} max={3:n0} ms" -f $rb.Count, (Pct $rb 0.5), (Pct $rb 0.95), ($rb | Measure-Object -Maximum).Maximum
"system load before each pair: median={0}% max={1}%" -f (Pct $loads 0.5), ($loads | Measure-Object -Maximum).Maximum
