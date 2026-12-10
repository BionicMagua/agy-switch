# 打包给别人用的 zip：dist\AGY-Switch-<版本>-win-x64.zip，内含 agy-switch.exe 与 使用说明.txt。
# 用 MyGo 构建（mygo build 自带 go build -trimpath，exe 里不留源码目录与用户名），打包前再扫描一遍确认。
# 注意：mygo build 会先跑 buildCommand（vite build），它会清空 dist\ 再写入前端产物，所以 zip 在构建之后生成。
param([switch]$SkipBuild)
$ErrorActionPreference = 'Stop'
$ws = Split-Path $PSScriptRoot -Parent

$config = Get-Content -LiteralPath (Join-Path $ws 'mygo.config.ts') -Raw
$found = [regex]::Matches($config, '(?m)^\s*version\s*:\s*["'']([^"'']+)["'']')
if ($found.Count -ne 1) { throw 'mygo.config.ts 中找不到唯一的 version' }
$ver = $found[0].Groups[1].Value

if (-not $SkipBuild) {
    # MyGo 不需要 cgo；显式关闭，避免本机 C 工具链把路径带进 exe。
    $oldCgo = $env:CGO_ENABLED
    $env:CGO_ENABLED = '0'
    Push-Location $ws
    try {
        bun run mygo build -platform windows/amd64 -skip-installer
        if ($LASTEXITCODE -ne 0) { throw "mygo build 失败 ($LASTEXITCODE)" }
    } finally {
        Pop-Location
        if ($null -eq $oldCgo) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCgo }
    }
}
$exe = Join-Path $ws 'build\windows-amd64\AGY Switch.exe'
if (-not (Test-Path -LiteralPath $exe)) { throw "找不到构建产物 $exe" }

# 发出去之前确认 exe 里没有本机用户目录
$bytes = [IO.File]::ReadAllBytes($exe)
$comparison = [StringComparison]::OrdinalIgnoreCase
$userPath = $env:USERPROFILE
$ascii = [Text.Encoding]::ASCII.GetString($bytes)
$utf16Even = [Text.Encoding]::Unicode.GetString($bytes)
$utf16Odd = [Text.Encoding]::Unicode.GetString($bytes, 1, $bytes.Length - 1)
if ($ascii.IndexOf($userPath, $comparison) -ge 0 -or
    $utf16Even.IndexOf($userPath, $comparison) -ge 0 -or
    $utf16Odd.IndexOf($userPath, $comparison) -ge 0) {
    throw 'exe 中仍含本机用户目录，已中止打包'
}

$name = "AGY-Switch-$ver-win-x64"
$dist = Join-Path $ws 'dist'
$stage = Join-Path $dist $name
if (-not ([IO.Path]::GetFullPath($stage).StartsWith([IO.Path]::GetFullPath($dist) + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase))) {
    throw '打包目录超出了 dist 范围'
}
if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
[IO.Directory]::CreateDirectory($stage) | Out-Null
. (Join-Path $PSScriptRoot 'write-release-exe.ps1')
Write-ReleaseExecutable -Source $exe -Destination (Join-Path $stage 'agy-switch.exe')
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'share-readme.txt') -Destination (Join-Path $stage '使用说明.txt')
$zip = Join-Path $dist "$name.zip"
if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
$hash = (Get-FileHash -LiteralPath (Join-Path $stage 'agy-switch.exe') -Algorithm SHA256).Hash
Write-Output $zip
Write-Output "agy-switch.exe SHA256 $hash"
