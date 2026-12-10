param([switch]$Launch)
$ErrorActionPreference = 'Stop'
$workspace = Split-Path $PSScriptRoot -Parent
# Build first with: bun run mygo build -platform windows/amd64 -skip-installer
$source = Join-Path $workspace 'build\windows-amd64\AGY Switch.exe'
if (-not (Test-Path -LiteralPath $source)) { throw "Build output not found: $source (run: bun run mygo build -platform windows/amd64 -skip-installer)" }
$destinationDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\agy-switch'
[IO.Directory]::CreateDirectory($destinationDir) | Out-Null
$destination = Join-Path $destinationDir 'agy-switch.exe'
. (Join-Path $PSScriptRoot 'write-release-exe.ps1')
Write-ReleaseExecutable -Source $source -Destination $destination
Write-Output $destination
if ($Launch) { Start-Process -FilePath $destination }
