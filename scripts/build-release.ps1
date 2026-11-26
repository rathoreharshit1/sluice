# Builds release files for every platform into .\dist (for publishing on the project's Releases page).
# Developed by Harshit Singh Rathore. MIT License.
#   powershell -ExecutionPolicy Bypass -File scripts\build-release.ps1
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root 'dist'
if (Test-Path $dist) { Remove-Item -Recurse -Force $dist }
New-Item -ItemType Directory -Path $dist | Out-Null

$targets = @(
    @{ os = 'windows'; arch = 'amd64' }, @{ os = 'windows'; arch = 'arm64' },
    @{ os = 'linux';   arch = 'amd64' }, @{ os = 'linux';   arch = 'arm64' },
    @{ os = 'darwin';  arch = 'amd64' }, @{ os = 'darwin';  arch = 'arm64' }
)
# Windows' own tar (bsdtar); a GNU tar earlier on PATH (Git Bash) mistakes C: for a remote host.
$tar = Join-Path (Join-Path $env:SystemRoot 'System32') 'tar.exe'
if (-not (Test-Path $tar)) { $tar = 'tar' }
Push-Location $root
try {
    foreach ($target in $targets) {
        $name = "sluice_$($target.os)_$($target.arch)"
        $stage = Join-Path $dist $name
        New-Item -ItemType Directory -Path $stage | Out-Null
        $exe = if ($target.os -eq 'windows') { 'sluice.exe' } else { 'sluice' }
        $env:CGO_ENABLED = '0'; $env:GOOS = $target.os; $env:GOARCH = $target.arch
        go build -trimpath -ldflags '-s -w' -o (Join-Path $stage $exe) ./cmd/sluice
        if ($LASTEXITCODE -ne 0) { throw "build failed for $name" }
        foreach ($file in 'LICENSE', 'THIRD_PARTY_NOTICES.md', 'README.md') { Copy-Item (Join-Path $root $file) $stage }
        if ($target.os -eq 'windows') {
            Compress-Archive -Path (Join-Path $stage '*') -DestinationPath (Join-Path $dist "$name.zip")
        } else {
            & $tar -czf (Join-Path $dist "$name.tar.gz") -C $stage .
            if ($LASTEXITCODE -ne 0) { throw "tar failed for $name" }
        }
        Remove-Item -Recurse -Force $stage
        Write-Host "built $name"
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}

$lines = Get-ChildItem $dist -File | Where-Object { $_.Name -ne 'checksums.txt' } | ForEach-Object {
    "$((Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower())  $($_.Name)"
}
[System.IO.File]::WriteAllText((Join-Path $dist 'checksums.txt'), (($lines -join "`n") + "`n"))
Write-Host "Done. Upload everything in $dist to a new release."
