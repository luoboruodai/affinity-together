param([Parameter(Mandatory=$true)][ValidateSet('runtime','build','smoke')][string]$Stage)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$project = Split-Path $PSScriptRoot -Parent
Set-Location $project
$evidence = Join-Path $project 'build/windows-evidence'
$release = Join-Path $project 'build/windows-release'
New-Item -ItemType Directory -Force $evidence, $release | Out-Null
$nodeVersion = '24.23.0'
$nodeHash = '7f8cb5585b380e593928948c25f94dedea987f5f5a8d51fbbf3b2a1511cc8772'
$runtimeBase = Join-Path $project 'build/windows-runtime'
$runtime = Join-Path $runtimeBase "node-v$nodeVersion-win-x64"
$env:TOGETHER_WINDOWS_NODE_DIST = $runtime
function Check-Exit([string]$Message) { if ($LASTEXITCODE -ne 0) { throw $Message } }
if ($Stage -eq 'runtime') {
  New-Item -ItemType Directory -Force $runtimeBase | Out-Null
  $archive = Join-Path $runtimeBase "node-v$nodeVersion-win-x64.zip"
  Invoke-WebRequest -Uri "https://nodejs.org/dist/v$nodeVersion/node-v$nodeVersion-win-x64.zip" -OutFile $archive
  if ((Get-FileHash $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $nodeHash) { throw 'Official Node archive SHA-256 mismatch' }
  Expand-Archive -LiteralPath $archive -DestinationPath $runtimeBase -Force
  if ($env:GITHUB_PATH) { $runtime | Out-File -FilePath $env:GITHUB_PATH -Encoding utf8 -Append }
  [ordered]@{ version=$nodeVersion; sha256=$nodeHash; source="https://nodejs.org/dist/v$nodeVersion/node-v$nodeVersion-win-x64.zip" } | ConvertTo-Json | Set-Content (Join-Path $evidence 'runtime.json')
  exit 0
}
$env:PATH = "$runtime;$env:PATH"
if ($Stage -eq 'build') {
  node windows/build.mjs entry
  Check-Exit 'Windows build failed'
  $version = (Get-Content package.json -Raw | ConvertFrom-Json).version
  $source = Join-Path $project 'build/Together Windows Entry'
  $inno = Get-Command ISCC.exe -ErrorAction SilentlyContinue
  if (-not $inno) {
    $path = "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe"
    if (-not (Test-Path $path)) { throw 'The Windows runner has no Inno Setup 6 compiler' }
  } else { $path = $inno.Source }
  & $path "/DAppVersion=$version" "/DSourceDir=$source" "/DOutputDir=$release" windows/installer.iss 2>&1 | Tee-Object -FilePath (Join-Path $evidence 'installer-build.txt')
  Check-Exit 'Inno Setup compilation failed'
  Compress-Archive -LiteralPath $source -DestinationPath (Join-Path $release "Affinity-Together-$version-Windows-x64-Portable.zip") -Force
  Get-ChildItem $release -File | Get-FileHash -Algorithm SHA256 | ForEach-Object { "$($_.Hash.ToLowerInvariant())  $(Split-Path $_.Path -Leaf)" } | Set-Content (Join-Path $release 'SHA256SUMS.txt')
  exit 0
}
if ($env:TOGETHER_SMOKE_RELEASE_DIR) { $release = $env:TOGETHER_SMOKE_RELEASE_DIR }
& "$PSScriptRoot/qa/installed-smoke.ps1" -Project $project -Evidence $evidence -Release $release
