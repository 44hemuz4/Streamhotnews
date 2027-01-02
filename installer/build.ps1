param([string]$Tag = "")
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
Set-Location (Split-Path -Parent $PSScriptRoot)
if (-not $Tag) {
  $version = (Get-Content VERSION -Raw).Trim()
  $Tag = "v$version"
} else { $version = $Tag.TrimStart('v') }
if ($version -notmatch '^\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$') { throw "Invalid version: $version" }
$repo = $env:GITHUB_REPOSITORY
if (-not $repo) { $repo = '44hemuz4/Streamhotnews' }
$outName = "StreamSvodka_v${version}_Setup_x64.exe"
$zipName = "StreamSvodka_v${version}.zip"
$stage = Join-Path $PWD 'installer-work'
New-Item -ItemType Directory -Force -Path $stage | Out-Null
$payload = Join-Path $stage 'payload'
New-Item -ItemType Directory -Force -Path $payload | Out-Null
# Reuse the exact published archive for the chosen stable or prerelease version.
$zip = Join-Path $stage $zipName
& gh release download $Tag --repo $repo --pattern $zipName --dir $stage --clobber
if ($LASTEXITCODE -ne 0) { throw 'Release archive download failed' }
# Verify the published SHA-256 sidecar when present.
$assets = & gh release view $Tag --repo $repo --json assets | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw 'Release manifest lookup failed' }
if ($assets.assets.name -contains "$zipName.sha256") {
  & gh release download $Tag --repo $repo --pattern "$zipName.sha256" --dir $stage --clobber
  if ($LASTEXITCODE -ne 0) { throw 'Checksum download failed' }
  $expected = ((Get-Content "$zip.sha256" -Raw).Trim() -split '\s+')[0]
  if ((Get-FileHash $zip -Algorithm SHA256).Hash -ine $expected) { throw 'Archive checksum mismatch' }
}
$unpacked = Join-Path $stage 'unpacked'
Expand-Archive -LiteralPath $zip -DestinationPath $unpacked -Force
$source = Join-Path $unpacked 'StreamSvodka'
$files = @('StreamSvodka.exe','README_RU.txt','CHANGELOG_RU.txt','SETUP_AI.cmd','setup-ai.ps1')
$dirs = @()
foreach ($file in $files) {
  $src = Join-Path $source $file
  if (-not (Test-Path -LiteralPath $src -PathType Leaf)) { throw "Missing release file: $src" }
  $dest = Join-Path $payload $file
  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null
  Copy-Item -LiteralPath $src -Destination $dest -Force
}
foreach ($dir in $dirs) {
  $src = Join-Path $source $dir
  if (-not (Test-Path -LiteralPath $src -PathType Container)) { throw "Missing release directory: $src" }
  $dest = Join-Path $payload $dir
  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null
  Copy-Item -LiteralPath $src -Destination $dest -Recurse -Force
}
$iscc = Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
if (-not (Test-Path $iscc)) {
  & choco install innosetup -y --no-progress
  if ($LASTEXITCODE -ne 0) { throw 'Inno Setup installation failed' }
}
if (-not (Test-Path $iscc)) { throw 'ISCC.exe missing' }
$out = Join-Path $PWD 'out'
New-Item -ItemType Directory -Force -Path $out | Out-Null
& $iscc "/DAppVersion=$version" "/DPayload=$payload" "/O$out" (Join-Path $PSScriptRoot 'setup.iss')
if ($LASTEXITCODE -ne 0) { throw 'Inno Setup compilation failed' }
$installer = Join-Path $out $outName
if (-not (Test-Path -LiteralPath $installer)) { throw "Installer was not built: $installer" }
$sha = (Get-FileHash -LiteralPath $installer -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -LiteralPath "$installer.sha256" -Value "$sha  $outName" -Encoding ascii
# Verify actual installation, upgraded settings, and normal uninstall on Windows; no application/network startup.
$test = Join-Path $stage 'smoke-test'
New-Item -ItemType Directory -Force -Path $test | Out-Null
Set-Content -LiteralPath (Join-Path $test 'user-settings.keep') -Value 'preserve me'
$setupArgs = @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/NOCLOSEAPPLICATIONS','/TASKS=','/LANG=russian',('/DIR="'+$test+'"'))
$proc = Start-Process -FilePath $installer -ArgumentList $setupArgs -PassThru -Wait
if ($proc.ExitCode -ne 0) { throw "Install smoke test failed: $($proc.ExitCode)" }
if (-not (Test-Path -LiteralPath (Join-Path $test 'StreamSvodka.exe'))) { throw 'Installed entry point missing' }
$proc = Start-Process -FilePath $installer -ArgumentList ($setupArgs -replace '/LANG=russian','/LANG=english') -PassThru -Wait
if ($proc.ExitCode -ne 0) { throw 'English upgrade smoke test failed' }
if ((Get-Content (Join-Path $test 'user-settings.keep') -Raw).Trim() -ne 'preserve me') { throw 'User data was changed' }
$uninstaller = Get-ChildItem -LiteralPath $test -Filter 'unins*.exe' | Select-Object -First 1
if (-not $uninstaller) { throw 'Uninstaller is missing' }
$proc = Start-Process -FilePath $uninstaller.FullName -ArgumentList '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART' -PassThru -Wait
if ($proc.ExitCode -ne 0 -or -not (Test-Path (Join-Path $test 'user-settings.keep'))) { throw 'Uninstall smoke test failed' }
if ($env:GITHUB_ACTIONS -eq 'true') {
  $assets = & gh release view $Tag --repo $repo --json assets | ConvertFrom-Json
  if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect release' }
  if ($assets.assets.name -contains $outName) { Write-Host 'Installer already published; keeping existing release asset.'; exit 0 }
  & gh release upload $Tag --repo $repo $installer "$installer.sha256"
  if ($LASTEXITCODE -ne 0) { throw 'Cannot upload setup' }
}
