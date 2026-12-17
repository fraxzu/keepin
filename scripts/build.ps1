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
} finally {
  Pop-Location
}
