param([switch]$EnvironmentOnly, [switch]$LoginOnly, [switch]$FsProbe, [switch]$Published)
$ErrorActionPreference = 'Stop'
$workspace = Split-Path $PSScriptRoot -Parent
$exe = Join-Path $workspace 'build\windows-amd64\AGY Switch.exe'
if ($Published) { $exe = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\agy-switch\agy-switch.exe' }
$outputDir = Join-Path $workspace 'build\diagnostics'
[IO.Directory]::CreateDirectory($outputDir) | Out-Null
if ($LoginOnly -and -not ($EnvironmentOnly -or $FsProbe)) {
    $diagnosticPath = Join-Path $outputDir 'normal-login-diagnostic.json'
    $probe = Start-Process -FilePath $exe -ArgumentList "--diagnose `"$diagnosticPath`"" -WindowStyle Hidden -Wait -PassThru
    if ($probe.ExitCode -ne 0) { throw "Login diagnosis failed ($($probe.ExitCode))" }
    exit
}

$stderr = Join-Path $outputDir 'startup.stderr.log'
$reportPath = Join-Path $outputDir 'startup-result.json'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
$elevated = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$dataDir = Join-Path $env:LOCALAPPDATA 'agy-switch'
$cacheName = if ($elevated) { 'webview-admin' } else { 'webview-user' }
$cacheDir = Join-Path $dataDir $cacheName
$report = @{
    elevated = $elevated
    started_at = [DateTime]::Now.ToString('s')
    user = $identity.Name
    local_app_data = $env:LOCALAPPDATA
    known_local_app_data = [Environment]::GetFolderPath('LocalApplicationData')
    webview_cache = $cacheDir
}
foreach ($dir in @($dataDir, $cacheDir)) {
    $label = Split-Path $dir -Leaf
    $probe = Join-Path $dir ('write-probe-' + [guid]::NewGuid().ToString('N') + '.tmp')
    try {
        if ($FsProbe -and -not $EnvironmentOnly) { [IO.Directory]::CreateDirectory($dir) | Out-Null }
        [IO.File]::WriteAllText($probe, 'write test')
        Remove-Item -LiteralPath $probe
        $report["write_$label"] = 'OK'
    } catch { $report["write_$label"] = $_.Exception.Message }
}
$report | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $outputDir 'startup-environment.json') -Encoding utf8
if ($EnvironmentOnly -or $FsProbe) { exit }
try {
    $appLog = Join-Path $outputDir 'startup-app.log'
    $appProcess = Start-Process -FilePath $exe -ArgumentList "--startup-log `"$appLog`"" -WorkingDirectory $workspace -RedirectStandardError $stderr -PassThru
    $report.pid = $appProcess.Id
    $report.exited = $appProcess.WaitForExit(15000)
    if ($report.exited) { $report.exit_code = $appProcess.ExitCode }
    if ($report.exited) { $report.stderr = [IO.File]::ReadAllText($stderr) }
} catch {
    $report.error = $_.Exception.Message
}
$report | ConvertTo-Json | Set-Content -LiteralPath $reportPath -Encoding utf8
