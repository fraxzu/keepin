param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$Out, [Parameter(Mandatory)][string]$Seed, [int]$Starts = 20, [int]$IdleRuns = 4)
# Phase 5 benchmark on one build: startup to an interactive link field
# (UI Automation, Codex's method) and idle private RAM/CPU, each in a
# profile where yt-dlp is installed (the state after onboarding), plus the
# first launch of a new profile until the set-up's button answers.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$U = [System.Windows.Automation.AutomationElement]; $Desc = [System.Windows.Automation.TreeScope]::Descendants
$cpus = [Environment]::ProcessorCount
function Pct($xs, $q) { $s = $xs | Sort-Object; $s[[math]::Ceiling($q * $s.Count) - 1] }
function Close-K($p) { try { $U::FromHandle($p.MainWindowHandle).GetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern).Close() } catch {}; if (-not $p.WaitForExit(10000)) { Stop-Process -Id $p.Id -Force } }
function New-Profile([string]$name, [bool]$seeded) {
  $prof = Join-Path $Out $name
  if (Test-Path $prof) { Remove-Item -Recurse -Force $prof }
  New-Item -ItemType Directory -Force -Path $prof | Out-Null
  $json = @{ schemaVersion = 1; language = "id"; theme = "system"; quality = "1080"; maxActive = 2 } | ConvertTo-Json
  [IO.File]::WriteAllText((Join-Path $prof "settings.json"), $json, (New-Object Text.UTF8Encoding $false))
  if ($seeded) { Copy-Item -Path (Join-Path $Seed "*") -Destination $prof -Recurse -Force }
  $env:KEEPIN_DATA_DIR = $prof
}
New-Item -ItemType Directory -Force -Path $Out | Out-Null
function Until-Interactive($p, [string]$name, $sw) {
  $cond = New-Object System.Windows.Automation.PropertyCondition($U::NameProperty, $name)
  while ($sw.ElapsedMilliseconds -lt 15000) {
    $p.Refresh()
    if ($p.MainWindowHandle -ne 0) {
      try {
        $e = $U::FromHandle($p.MainWindowHandle).FindFirst($Desc, $cond)
        if ($e) {
          if ($name -eq "Tempel tautan") {
            $v = $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
            $v.SetValue("k"); if ($v.Current.Value -eq "k") { return $sw.Elapsed.TotalMilliseconds }
          } elseif ($e.Current.IsEnabled) { return $sw.Elapsed.TotalMilliseconds }
        }
      } catch {}
    }
    Start-Sleep -Milliseconds 5
  }
  return $null
}
# 1. First launch of a new profile: the set-up's Pasang yt-dlp answers.
New-Profile "first" $false
$sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process -FilePath $Exe -PassThru
$t = Until-Interactive $p "Pasang & Lanjutkan" $sw
"first-launch onboarding interactive_ms={0:n0}" -f $t
Start-Sleep -Seconds 1; Close-K $p; Start-Sleep -Milliseconds 500
# 2. Startup series, yt-dlp installed: the link field takes text.
New-Profile "startup" $true
$rs = @(); $loads = @()
for ($i = 0; $i -lt $Starts; $i++) {
  $loads += (Get-CimInstance Win32_Processor).LoadPercentage
  $sw = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process -FilePath $Exe -PassThru
  $t = Until-Interactive $p "Tempel tautan" $sw
  if ($t) { $rs += $t }
  "start {0}: {1:n0} ms" -f ($i + 1), $t
  Close-K $p; Start-Sleep -Milliseconds 300
}
"startup n={0} median={1:n0} p95={2:n0} max={3:n0} ms; system load before each: median={4}% max={5}%" -f $rs.Count, (Pct $rs 0.5), (Pct $rs 0.95), ($rs | Measure-Object -Maximum).Maximum, (Pct $loads 0.5), ($loads | Measure-Object -Maximum).Maximum
# 3. Idle, yt-dlp installed: 30 s settle, then 60 one-second samples.
for ($r = 1; $r -le $IdleRuns; $r++) {
  New-Profile "idle$r" $true
  $l0 = (Get-CimInstance Win32_Processor).LoadPercentage
  $p = Start-Process -FilePath $Exe -PassThru
  while ($p.MainWindowHandle -eq 0) { Start-Sleep -Milliseconds 50; $p.Refresh() }
  Start-Sleep -Seconds 30
  $p.Refresh(); $cpu0 = $p.TotalProcessorTime.TotalMilliseconds; $sw = [Diagnostics.Stopwatch]::StartNew(); $wsp = @()
  for ($i = 0; $i -lt 60; $i++) {
    $wsp += [int64](Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate
    Start-Sleep -Milliseconds 1000
  }
  $p.Refresh(); $cpu1 = $p.TotalProcessorTime.TotalMilliseconds; $el = $sw.Elapsed.TotalMilliseconds
  "idle run={0} wsPrivate_p95={1:N2} MB (decimal) cpu_pct={2:N4} system_load_at_start={3}%" -f $r, ((Pct $wsp 0.95)/1e6), (100*($cpu1-$cpu0)/($el*$cpus)), $l0
  Close-K $p; Start-Sleep -Seconds 1
}
