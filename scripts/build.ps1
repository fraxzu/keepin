# Builds Keepin Desktop in release mode: Keepin.exe, the MyGo app (a
# Windows GUI program), and keepin-engine.exe, the Phase 1 engine test tool.
# Prints each size and SHA-256 with the commit they were built from.
# Usage: powershell -File scripts\build.ps1 [-Version 0.4.0-phase4]
param([string]$Version = "0.4.0-phase4")
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
  $env:CGO_ENABLED = "0"
  New-Item -ItemType Directory -Force -Path dist | Out-Null
  go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$Version" -o dist\Keepin.exe .\cmd\keepin
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  go build -trimpath -ldflags "-s -w -X main.version=$Version" -o dist\keepin-engine.exe .\cmd\keepin-engine
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  foreach ($name in @("Keepin.exe", "keepin-engine.exe")) {
    $f = Get-Item (Join-Path dist $name)
    $hash = (Get-FileHash $f.FullName -Algorithm SHA256).Hash.ToLower()
    "{0}  {1} bytes  sha256 {2}" -f $f.FullName, $f.Length, $hash
  }
  # Go embeds the Git commit and whether the working tree was modified, so
  # the hashes depend on both: a distributed or benchmarked build must come
  # from a clean checkout, and names the commit it was built from.
  $info = go version -m (Join-Path dist "Keepin.exe")
  $rev = ($info | Select-String 'vcs.revision=(\S+)').Matches.Groups[1].Value
  $mod = ($info | Select-String 'vcs.modified=(\S+)').Matches.Groups[1].Value
  "commit {0}  modified {1}" -f $rev, $mod
  if ($mod -ne "false") {
    Write-Warning "Built from a modified working tree: commit the changes, or build from a clean checkout, before publishing these hashes."
  }
} finally {
  Pop-Location
}
