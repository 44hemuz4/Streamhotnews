$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$ProgressPreference = 'SilentlyContinue'
$folder = Join-Path $PSScriptRoot 'whisper'
New-Item -ItemType Directory -Force -Path $folder | Out-Null
if (!(Test-Path (Join-Path $folder 'whisper-cli.exe'))) {
    Write-Host 'Downloading official whisper.cpp CPU x64...'
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('streamsvodka-' + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        $zip = Join-Path $tmp 'whisper.zip'
        Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/ggml-org/whisper.cpp/releases/download/b5907/whisper-bin-x64.zip' -OutFile $zip
        $expected = 'ECCA07B277D943E9B9F4712856A144B857271A6B333104E511E1988E80DB582B'
        if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $expected) { throw 'Whisper archive checksum mismatch. No files installed.' }
        Expand-Archive -LiteralPath $zip -DestinationPath $tmp
        $exe = Get-ChildItem -LiteralPath $tmp -Filter 'whisper-cli.exe' -Recurse | Select-Object -First 1
        if (!$exe) { throw 'whisper-cli.exe not found in downloaded archive' }
        Get-ChildItem -LiteralPath $exe.Directory.FullName -File | Where-Object { $_.Extension -in '.dll','.exe','.txt' } | Copy-Item -Destination $folder -Force
    } finally { Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue }
}
$model = Join-Path $folder 'ggml-base-q5_1.bin'
if (!(Test-Path $model) -or (Get-Item $model).Length -lt 50MB) {
    Write-Host 'Downloading multilingual Whisper base Q5 (~60 MB)...'
    $part = $model + '.part'
    try {
        Invoke-WebRequest -UseBasicParsing -Uri 'https://huggingface.co/ggerganov/whisper.cpp/resolve/0b364b566045a405be7225ee1e415a073e04da77/ggml-base-q5_1.bin' -OutFile $part
        if ((Get-FileHash -LiteralPath $part -Algorithm SHA256).Hash -ne '422F1AE452ADE6F30A004D7E5C6A43195E4433BC370BF23FAC9CC591F01A8898') { throw 'Model checksum mismatch' }
        Move-Item -LiteralPath $part -Destination $model -Force
    } finally { Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue }
}
$ollama = Get-Command ollama.exe -ErrorAction SilentlyContinue
if ($ollama) { $ollamaPath=$ollama.Source } else { $ollamaPath=Join-Path $env:LOCALAPPDATA 'Programs\Ollama\ollama.exe' }
if (!(Test-Path $ollamaPath)) {
    Write-Host 'Install Ollama from https://ollama.com/download/windows, start it, then run SETUP_AI.cmd again.'
    exit 2
}
try { Invoke-RestMethod -Uri 'http://127.0.0.1:11434/api/tags' -TimeoutSec 3 | Out-Null } catch {
    Write-Host 'Start Ollama using the Windows Start menu, then run SETUP_AI.cmd again.'
    exit 3
}
Write-Host 'Downloading local text model Qwen 2.5 1.5B (about 1 GB)...'
& $ollamaPath pull qwen2.5:1.5b
if ($LASTEXITCODE -ne 0) { throw 'Ollama model download failed' }
Write-Host 'AI setup complete. Start StreamSvodka.exe.'
