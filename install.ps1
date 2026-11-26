# Installs Sluice for the current Windows user (no administrator rights needed).
# Developed by Harshit Singh Rathore. MIT License.
#   powershell -ExecutionPolicy Bypass -File install.ps1
# Inside a source checkout with Go installed it builds Sluice; otherwise it downloads the
# latest release and checks its SHA-256 checksum first.
param(
    [string]$InstallDir = (Join-Path $env:USERPROFILE '.sluice\bin'),
    [string]$Repo = 'https://github.com/rathoreharshit1/sluice',   # sample address: replace with the real repository
    [switch]$NoPath
)
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$target = Join-Path $InstallDir 'sluice.exe'
$source = Join-Path $PSScriptRoot 'cmd\sluice'

if ((Test-Path $source) -and (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host 'Building Sluice from source...'
    Push-Location $PSScriptRoot
    try {
        go build -trimpath -ldflags '-s -w' -o $target ./cmd/sluice
        if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    } finally { Pop-Location }
} else {
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
    $asset = "sluice_windows_$arch.zip"
    $base = "$Repo/releases/latest/download"
    $work = Join-Path ([IO.Path]::GetTempPath()) ('sluice-install-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        Write-Host "Downloading $asset ..."
        Invoke-WebRequest -UseBasicParsing "$base/$asset" -OutFile (Join-Path $work $asset)
        Invoke-WebRequest -UseBasicParsing "$base/checksums.txt" -OutFile (Join-Path $work 'checksums.txt')
        $entry = Get-Content (Join-Path $work 'checksums.txt') | Where-Object { $_ -match ('  ' + [regex]::Escape($asset) + '$') } | Select-Object -First 1
        $expected = if ($entry) { ($entry -split '\s+')[0] } else { '' }
        $actual = (Get-FileHash (Join-Path $work $asset) -Algorithm SHA256).Hash.ToLower()
        if (-not $expected -or $expected.ToLower() -ne $actual) { throw "Checksum mismatch for $asset; nothing was installed." }
        Expand-Archive -Path (Join-Path $work $asset) -DestinationPath $work -Force
        Copy-Item (Join-Path $work 'sluice.exe') $target -Force
    } finally {
        Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
    }
}

if (-not $NoPath) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $parts = @($userPath -split ';' | Where-Object { $_ })
    if ($parts -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable('Path', (($parts + $InstallDir) -join ';'), 'User')
        Write-Host "Added $InstallDir to your PATH."
    }
    $env:Path = "$env:Path;$InstallDir"
}

Write-Host ''
& $target version
Write-Host ''
Write-Host 'Installed. Next steps:'
Write-Host '  1. Fully close and reopen VS Code and your terminals (so they see the new PATH).'
Write-Host '  2. Open a terminal in your project folder and run:  sluice init'
Write-Host '  3. Prefer clicking?  Run:  sluice ui'
