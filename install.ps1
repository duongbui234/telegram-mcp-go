$ErrorActionPreference = 'Stop'

$repo = 'duongbui234/telegram-mcp-go'
$architecture = $env:PROCESSOR_ARCHITEW6432
if (!$architecture) { $architecture = $env:PROCESSOR_ARCHITECTURE }
switch ($architecture) {
    'AMD64' { $arch = 'amd64' }
    'ARM64' { $arch = 'arm64' }
    default { throw 'Telegram MCP Go supports x64 and ARM64.' }
}

$release = Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest"
$tag = $release.tag_name
if ($tag -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') { throw 'Could not find the latest stable release.' }

$name = "telegram-mcp-go-windows-$arch"
$bin = Join-Path $env:LOCALAPPDATA 'TelegramMCPGo\bin'
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
$staged = Join-Path $bin ('.telegram-mcp-go-' + [Guid]::NewGuid().ToString() + '.exe')
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    Write-Host "Downloading Telegram MCP Go $tag (Windows $arch)…"
    $base = "https://github.com/$repo/releases/download/$tag"
    $archive = Join-Path $tmp "$name.zip"
    $checksums = Join-Path $tmp 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing "$base/$name.zip" -OutFile $archive
    Invoke-WebRequest -UseBasicParsing "$base/SHA256SUMS" -OutFile $checksums
    $pattern = '^([a-fA-F0-9]{64})\s+\*?' + [Regex]::Escape("$name.zip") + '$'
    $matchesForAsset = @(Select-String -LiteralPath $checksums -Pattern $pattern)
    if ($matchesForAsset.Count -ne 1 -or
        (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $matchesForAsset[0].Matches[0].Groups[1].Value) {
        throw 'The downloaded ZIP did not match SHA256SUMS.'
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    New-Item -ItemType Directory -Force -Path $bin | Out-Null
    $zip = [IO.Compression.ZipFile]::OpenRead($archive)
    try {
        $entry = $zip.GetEntry("$name/telegram-mcp-go.exe")
        if (!$entry) { $entry = $zip.GetEntry('telegram-mcp-go.exe') }
        if (!$entry) { throw 'The archive does not contain telegram-mcp-go.exe.' }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $staged)
    } finally { $zip.Dispose() }

    # Windows PowerShell 5.1 can turn native stderr into a terminating error.
    $previous = $ErrorActionPreference
    try {
        $ErrorActionPreference = 'Continue'
        $helpText = & $staged menu --help 2>&1 | Out-String
        if ($LASTEXITCODE -ne 0 -or !$helpText.Contains('telegram-mcp-go menu [')) {
            throw "Release $tag does not include the interactive menu yet."
        }
    } finally { $ErrorActionPreference = $previous }

    $target = Join-Path $bin 'telegram-mcp-go.exe'
    if ([IO.File]::Exists($target)) {
        [IO.File]::Replace($staged, $target, [NullString]::Value)
    } else {
        [IO.File]::Move($staged, $target)
    }
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $knownPaths = $userPath -split ';' | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_).Trim().TrimEnd('\') }
    if ($bin -notin $knownPaths) {
        [Environment]::SetEnvironmentVariable('Path', (@($userPath, $bin) -join ';').TrimStart(';'), 'User')
    }
    if ($bin -notin ($env:Path -split ';')) { $env:Path = "$bin;$env:Path" }
    Write-Host "`nInstalled $tag in $bin"
    Write-Host 'Run: telegram-mcp-go'
} finally {
    Remove-Item -LiteralPath $staged -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $tmp -Recurse -Force
}
