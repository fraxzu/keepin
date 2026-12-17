# Builds the Phase 1 engine test executable in release mode and prints its
# size and SHA-256. Usage: powershell -File scripts\build.ps1 [-Version 0.1.0-phase1]
param([string]$Version = "0.1.0-phase1")
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
  $env:CGO_ENABLED = "0"
  New-Item -ItemType Directory -Force -Path dist | Out-Null
  go build -trimpath -ldflags "-s -w -X main.version=$Version" -o dist\keepin-engine.exe .\cmd\keepin-engine
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  $f = Get-Item dist\keepin-engine.exe
  $hash = (Get-FileHash $f.FullName -Algorithm SHA256).Hash.ToLower()
  "{0}  {1} bytes  sha256 {2}" -f $f.FullName, $f.Length, $hash
  # Go embeds the Git commit and whether the working tree was modified, so
  # the hash depends on both: a distributed or benchmarked build must come
  # from a clean checkout, and names the commit it was built from.
  $info = go version -m $f.FullName
  $rev = ($info | Select-String 'vcs.revision=(\S+)').Matches.Groups[1].Value
  $mod = ($info | Select-String 'vcs.modified=(\S+)').Matches.Groups[1].Value
  "commit {0}  modified {1}" -f $rev, $mod
  if ($mod -ne "false") {
    Write-Warning "Built from a modified working tree: commit the changes, or build from a clean checkout, before publishing this hash."
  }
} finally {
  Pop-Location
}
