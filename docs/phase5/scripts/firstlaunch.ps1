param([string]$Exe, [string]$Prof)
New-Item -ItemType Directory -Force -Path $Prof | Out-Null
$env:KEEPIN_DATA_DIR = $Prof
$p = Start-Process $Exe -PassThru
Start-Sleep -Seconds 30
$ws = @(); for ($i = 0; $i -lt 30; $i++) { $ws += [int64](Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate; Start-Sleep 1 }
$s = $ws | Sort-Object
"first launch from a new folder (set-up screen): private WS p50 {0:N2} MB, p95 {1:N2} MB, max {2:N2} MB (decimal)" -f ($s[14]/1e6), ($s[28]/1e6), ($s[-1]/1e6)
$p.CloseMainWindow() | Out-Null; if (-not $p.WaitForExit(15000)) { Stop-Process -Id $p.Id -Force }
