param([Parameter(Mandatory=$true)][string]$Project,[Parameter(Mandatory=$true)][string]$Evidence,[Parameter(Mandatory=$true)][string]$Release)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
Set-Location $Project
$version=(Get-Content package.json -Raw | ConvertFrom-Json).version
$installer=Join-Path $Release "Affinity-Together-$version-Windows-x64-Setup.exe"
$target=Join-Path $env:LOCALAPPDATA 'Programs/Affinity Together'
function Run-Installer {
  $result=Start-Process -FilePath $installer -ArgumentList @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',"/LOG=`"$(Join-Path $Evidence 'install.log')`"") -Wait -PassThru
  if ($result.ExitCode -ne 0) {throw "Installer failed $($result.ExitCode)"}
}
Run-Installer
$exe=Join-Path $target 'Together.exe'
if (-not (Test-Path $exe)) {throw 'Per-user application was not installed'}
$registry=Get-ChildItem HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall | Get-ItemProperty | Where-Object {$_.PSObject.Properties.Name -contains 'DisplayName' -and $_.DisplayName -eq 'Affinity Together'}
if (-not $registry -or $registry.DisplayVersion -ne $version) {throw 'Per-user uninstall registration/version is missing'}
$bundled=Join-Path $target 'runtime/node.exe'
if ((Get-FileHash $bundled).Hash -ne (Get-FileHash (Join-Path $Project 'build/Together Windows Entry/runtime/node.exe')).Hash) {throw 'Bundled runtime differs after installation'}
& $bundled --version | Set-Content (Join-Path $Evidence 'installed-runtime.txt')
if ($LASTEXITCODE -ne 0) {throw 'Installed bundled runtime could not launch'}
go build -o (Join-Path $Evidence 'gui-driver.exe') windows/qa/gui_driver_windows.go
if ($LASTEXITCODE -ne 0) {throw 'Native GUI probe build failed'}
# The test uses absolute bundled Node paths and removes development tool paths.
$oldPath=$env:PATH
try {
  $env:PATH="$env:WINDIR\System32;$env:WINDIR"
  & $bundled windows/qa/gui-smoke.mjs $target $Evidence
  if ($LASTEXITCODE -ne 0) {throw 'Installed native GUI checks failed'}
} finally {$env:PATH=$oldPath}
if ($env:TOGETHER_RUN_INTEROP -eq '1') {
  $env:TOGETHER_INSTALLED_RESOURCES = Join-Path $target 'resources'
  & $bundled tests/live-mac-windows.mjs win32 2>&1 | Tee-Object -FilePath (Join-Path $Evidence 'mac-windows-interop.txt')
  if ($LASTEXITCODE -ne 0) {throw 'Cross-system room interoperability check failed'}
}
# Repeat the exact installer as an in-place upgrade while all test rooms are closed.
Run-Installer
$upgrade=Start-Process -FilePath $exe -ArgumentList '--version' -RedirectStandardOutput (Join-Path $Evidence 'installed-version.txt') -Wait -PassThru
if ($upgrade.ExitCode -ne 0 -or (Get-Content (Join-Path $Evidence 'installed-version.txt') -Raw) -notmatch "Affinity Together $([regex]::Escape($version)) \(entry\)") {throw 'Installed version/default profile verification failed'}
$uninstaller=Get-ChildItem -LiteralPath $target -Filter 'unins*.exe' | Select-Object -First 1
if (-not $uninstaller) {throw 'No per-user uninstaller'}
$result=Start-Process -FilePath $uninstaller.FullName -ArgumentList @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',"/LOG=`"$(Join-Path $Evidence 'uninstall.log')`"") -Wait -PassThru
if ($result.ExitCode -ne 0) {throw 'Uninstaller failed'}
$until=(Get-Date).AddSeconds(15)
while ((Test-Path $exe) -and (Get-Date) -lt $until) {Start-Sleep -Milliseconds 200}
if (Test-Path $exe) {throw 'Installed application remains after uninstall'}
$remaining=Get-ChildItem HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall | Get-ItemProperty | Where-Object {$_.PSObject.Properties.Name -contains 'DisplayName' -and $_.DisplayName -eq 'Affinity Together'}
if ($remaining) {throw 'Uninstall registration remains'}
$shortcut=Join-Path $env:APPDATA 'Microsoft/Windows/Start Menu/Programs/Affinity Together.lnk'
if (Test-Path $shortcut) {throw 'Start Menu shortcut remains after uninstall'}
[ordered]@{passed=$true;version=$version;profile='entry';installDirectory=$target;perUser=$true;bundledRuntime=$true;upgrade=$true;uninstalled=$true;realAffinityInstalled=$false;scope='Native Windows runner; installed application GUI and synthetic loopback Affinity MCP fixture'} | ConvertTo-Json | Set-Content (Join-Path $Evidence 'installer-smoke.json')
