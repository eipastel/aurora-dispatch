# Installs or updates aurora-dispatch on Windows.
#
#   irm https://thyagopastel.com/mcp/aurora-dispatch/install.ps1 | iex
#
# It downloads the latest release for this machine, verifies its checksum,
# puts the binary in %LOCALAPPDATA%\aurora-dispatch\bin, adds that folder to
# your user PATH and, when Claude Code is installed, registers the MCP server.
# It also installs opencode, the worker harness, when it is missing.
# Run it again to update. Settings in ~\.aurora-dispatch are never touched.
#
# Optional environment variables:
#   AURORA_INSTALL_DIR   install somewhere else
#   AURORA_SKIP_SETUP=1  only install the binary (no PATH change, no MCP registration, no opencode)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$repo = 'eipastel/aurora-dispatch'
$dir = if ($env:AURORA_INSTALL_DIR) { $env:AURORA_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'aurora-dispatch\bin' }

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } elseif ([Environment]::Is64BitOperatingSystem) { 'amd64' } else { throw 'aurora-dispatch needs a 64-bit Windows.' }

Write-Host 'Looking up the latest release...'
$release = Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest" -Headers @{ 'User-Agent' = 'aurora-dispatch-installer' }
$version = $release.tag_name.TrimStart('v')
$asset = "aurora-dispatch_${version}_windows_${arch}.zip"
$base = "https://github.com/$repo/releases/download/$($release.tag_name)"

$work = Join-Path ([IO.Path]::GetTempPath()) ("aurora-dispatch-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
    Write-Host "Downloading $asset..."
    Invoke-WebRequest "$base/$asset" -OutFile (Join-Path $work $asset)
    Invoke-WebRequest "$base/checksums.txt" -OutFile (Join-Path $work 'checksums.txt')

    $line = Get-Content (Join-Path $work 'checksums.txt') | Where-Object { $_ -match [regex]::Escape($asset) } | Select-Object -First 1
    if (-not $line) { throw "No checksum listed for $asset." }
    $expected = ($line -split '\s+')[0]
    $actual = (Get-FileHash (Join-Path $work $asset) -Algorithm SHA256).Hash
    if ($expected -ne $actual) { throw "Checksum mismatch for $asset; not installing." }

    Expand-Archive (Join-Path $work $asset) -DestinationPath (Join-Path $work 'out')
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $target = Join-Path $dir 'aurora-dispatch.exe'
    if (Test-Path $target) {
        # A running copy cannot be overwritten but can be renamed away. The name is
        # new each time: sessions may still run the copies of earlier updates.
        try { Remove-Item $target -Force } catch { Move-Item $target "$target.$([Guid]::NewGuid().ToString('N')).old" }
    }
    Copy-Item (Join-Path $work 'out\aurora-dispatch.exe') $target
    # Removes the old copies that no session runs any more.
    Get-ChildItem $dir -Filter 'aurora-dispatch.exe*.old' | Remove-Item -Force -ErrorAction SilentlyContinue
} finally {
    Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "Installed aurora-dispatch $version in $dir"

if ($env:AURORA_SKIP_SETUP -eq '1') { return }

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dir", 'User')
    Write-Host 'Added the install folder to your PATH (open a new terminal to use it).'
}

if (Get-Command claude -ErrorAction SilentlyContinue) {
    & claude mcp remove aurora-dispatch -s user *> $null
    & claude mcp add aurora-dispatch -s user -- $target
    Write-Host 'Registered the MCP server with Claude Code. Open a new Claude Code session to use it.'
} else {
    Write-Host "Claude Code was not found. Register it in your MCP client with the command: $target"
}

if (-not (Get-Command opencode -ErrorAction SilentlyContinue)) {
    # A failure here only warns: aurora-dispatch itself is already installed.
    # The npm package is @opencode/cli; opencode-ai is the old 1.x, which lacks
    # the options the worker needs.
    $installed = $false
    if (Get-Command npm.cmd -ErrorAction SilentlyContinue) {
        Write-Host 'Installing opencode (the worker harness) with npm...'
        & npm.cmd install -g '@opencode/cli'
        $installed = $LASTEXITCODE -eq 0
    } elseif (Get-Command winget -ErrorAction SilentlyContinue) {
        Write-Host 'Installing opencode (the worker harness) with winget...'
        & winget install --id Anomaly.OpenCode --exact --source winget --silent --accept-source-agreements --accept-package-agreements
        $installed = $LASTEXITCODE -eq 0
    }
    if ($installed) {
        Write-Host 'Installed opencode. Open a new terminal to use it.'
    } else {
        Write-Host 'Could not install opencode. Install it from https://opencode.ai to run tasks on models other than Claude accounts.'
    }
}
Write-Host 'Next: log in to your model providers (opencode auth login), then ask your agent to connect your models.'
