param([string]$A, [string]$Bexe, [string]$Out, [string]$Seed)
$cpus = [Environment]::ProcessorCount
function Pct($xs, $q) { $s = $xs | Sort-Object; $s[[math]::Ceiling($q * $s.Count) - 1] }
function Idle([string]$exe, [string]$tag, [int]$r) {
  $prof = Join-Path $Out "$tag$r"; if (Test-Path $prof) { Remove-Item -Recurse -Force $prof }
  New-Item -ItemType Directory -Force $prof | Out-Null
  $json = @{ schemaVersion = 1; language = "id"; theme = "system"; quality = "1080"; maxActive = 2 } | ConvertTo-Json
  [IO.File]::WriteAllText((Join-Path $prof "settings.json"), $json, (New-Object Text.UTF8Encoding $false))
  Copy-Item -Path (Join-Path $Seed "*") -Destination $prof -Recurse -Force
  $env:KEEPIN_DATA_DIR = $prof
  $l0 = (Get-CimInstance Win32_Processor).LoadPercentage
  $p = Start-Process $exe -PassThru; while ($p.MainWindowHandle -eq 0) { Start-Sleep -Milliseconds 50; $p.Refresh() }
  Start-Sleep -Seconds 30
  $ws = @(); for ($i = 0; $i -lt 40; $i++) { $ws += [int64](Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate; Start-Sleep 1 }
  "{0} run {1}: wsPrivate p95 {2:N2} MB (load at start {3}%)" -f $tag, $r, ((Pct $ws 0.95)/1e6), $l0
  $p.CloseMainWindow() | Out-Null; if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force }; Start-Sleep 2
}
for ($r = 1; $r -le 3; $r++) { Idle $A "old-68042fa" $r; Idle $Bexe "rc1-298f922" $r }
