# Builds Keepin Desktop in release mode: Keepin.exe, the MyGo app (a
# Windows GUI program), keepin-engine.exe, the Phase 1 engine test tool,
# and keepin-release.exe, the owner's release tool (never shipped).
# Prints each size and SHA-256 with the commit they were built from.
#
# Usage: powershell -File scripts\build.ps1 [-Version 0.5.0-phase5]
#          [-UpdateKeys <base64>[,...] [-UpdateThreshold 1] [-UpdateURL https://.../{channel}.json]]
#          [-SignCommand 'signtool sign ... "{file}"']
#
# Update channel (PRD 9.4): without -UpdateKeys the build checks nothing
# and fetches nothing. With them it reads the signed manifests of Keepin's
# repository (raw.githubusercontent.com/fraxzu/keepin/main/updates/), or
# -UpdateURL, in which {channel} stands for stable or beta. They default to
# the environment variables KEEPIN_UPDATE_KEYS, KEEPIN_UPDATE_THRESHOLD and
# KEEPIN_UPDATE_URL. Only public keys go here; docs\RELEASING.md tells
# where they come from.
#
# Code signing is optional and off by default: -SignCommand (or
# KEEPIN_SIGN_COMMAND) is run on Keepin.exe after the build, with {file}
# replaced by its path, e.g. a SignPath or signtool step. The hashes are
# taken after it, so the update manifest names the signed bytes.
param(
  [string]$Version = "0.5.0-phase5",
  [string]$UpdateURL = $env:KEEPIN_UPDATE_URL,
  [string]$UpdateKeys = $env:KEEPIN_UPDATE_KEYS,
  [string]$UpdateThreshold = $env:KEEPIN_UPDATE_THRESHOLD,
  [string]$SignCommand = $env:KEEPIN_SIGN_COMMAND
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
  $env:CGO_ENABLED = "0"
  New-Item -ItemType Directory -Force -Path dist | Out-Null
  # The release tool first: it checks the update keys as a build reads them.
  go build -trimpath -ldflags "-s -w" -o dist\keepin-release.exe .\cmd\keepin-release
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  $appFlags = "-s -w -H windowsgui -X main.version=$Version"
  if ($UpdateURL -or $UpdateKeys) {
    if (-not $UpdateKeys) { throw "-UpdateURL needs -UpdateKeys" }
    if ($UpdateURL -and -not $UpdateURL.StartsWith("https://")) { throw "-UpdateURL must be HTTPS" }
    if ($UpdateKeys -match '\s') { throw "-UpdateKeys: base64 keys separated by commas, no spaces" }
    # A key or threshold the build would not read would ship a Keepin that
    # never updates: the build stops instead.
    $keyArgs = @("keys", "-keys", $UpdateKeys)
    if ($UpdateThreshold) { $keyArgs += @("-threshold", $UpdateThreshold) }
    & dist\keepin-release.exe @keyArgs
    if ($LASTEXITCODE -ne 0) { throw "-UpdateKeys / -UpdateThreshold do not read" }
    $appFlags += " -X main.updateKeys=$UpdateKeys"
    if ($UpdateThreshold) { $appFlags += " -X main.updateThreshold=$UpdateThreshold" }
    if ($UpdateURL) {
      $appFlags += " -X main.updateURL=$UpdateURL"
      "update channel: $UpdateURL"
    } else {
      "update channel: the signed manifests in github.com/fraxzu/keepin (updates/{channel}.json)"
    }
  } else {
    "update channel: none (this build never checks for updates)"
  }
  go build -trimpath -ldflags $appFlags -o dist\Keepin.exe .\cmd\keepin
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  go build -trimpath -ldflags "-s -w -X main.version=$Version" -o dist\keepin-engine.exe .\cmd\keepin-engine
  if ($LASTEXITCODE -ne 0) { throw "go build failed" }
  if ($SignCommand) {
    $target = (Get-Item dist\Keepin.exe).FullName
    $line = $SignCommand.Replace("{file}", $target)
    "Signing Keepin.exe"
    & cmd.exe /d /c $line
    if ($LASTEXITCODE -ne 0) { throw "signing failed" }
  }
  foreach ($name in @("Keepin.exe", "keepin-engine.exe", "keepin-release.exe")) {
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
