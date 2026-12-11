param(
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$projectDir = $PSScriptRoot
$dist = if ($OutputDirectory) {
    $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
} else {
    Join-Path $projectDir 'dist'
}
$exe = Join-Path $dist 'term-player.exe'
$noticesPath = Join-Path $dist 'THIRD_PARTY_NOTICES.txt'
$zip = Join-Path $dist 'term-player-windows-amd64.zip'
$previousOs = $env:GOOS
$previousArch = $env:GOARCH
$previousCgo = $env:CGO_ENABLED

Push-Location -LiteralPath $projectDir
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path $dist | Out-Null

    go build -trimpath -buildvcs=false -o $exe ./cmd/term-player
    if ($LASTEXITCODE -ne 0) { throw "Go build failed ($LASTEXITCODE)" }

    $modules = go list -buildvcs=false -deps -f '{{with .Module}}{{if .Version}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/term-player
    if ($LASTEXITCODE -ne 0) { throw "Could not list compiled Go dependencies ($LASTEXITCODE)" }
    $notices = [System.Text.StringBuilder]::new()
    [void]$notices.AppendLine('Terminal Player third-party notices')
    [void]$notices.AppendLine()
    [void]$notices.AppendLine("The Spotify name and wordmark belong to Spotify and are used for attribution under Spotify's terms.")
    [void]$notices.AppendLine('https://developer.spotify.com/personal/documentation/design')
    [void]$notices.AppendLine()
    $goRoot = go env GOROOT
    if ($LASTEXITCODE -ne 0) { throw "Could not locate the Go runtime license ($LASTEXITCODE)" }
    [void]$notices.AppendLine('----- Go runtime and standard library / LICENSE -----')
    [void]$notices.AppendLine((Get-Content -LiteralPath (Join-Path $goRoot 'LICENSE') -Raw))
    foreach ($module in ($modules | Sort-Object -Unique)) {
        if ($module -notmatch '\|') { continue }
        $name, $version, $directory = $module -split '\|', 3
        if (-not (Test-Path -LiteralPath $directory -PathType Container)) { continue }
        $files = Get-ChildItem -LiteralPath $directory -File | Where-Object Name -match '^(LICEN[CS]E|COPYING|NOTICE)(\..*)?$'
        foreach ($file in $files) {
            [void]$notices.AppendLine()
            [void]$notices.AppendLine("----- $name $version / $($file.Name) -----")
            [void]$notices.AppendLine((Get-Content -LiteralPath $file.FullName -Raw))
        }
    }
    Set-Content -LiteralPath $noticesPath -Value $notices.ToString() -Encoding utf8
    $files = [ordered]@{ 'term-player.exe' = $exe; 'THIRD_PARTY_NOTICES.txt' = $noticesPath }
    foreach ($name in @('LICENSE', 'README.md', 'SETUP.md', 'PRIVACY.md', 'TERMS.txt',
            'docs/screenshots/playlist.png', 'docs/screenshots/playlist-follow.png')) {
        $files[$name] = Join-Path $projectDir $name
    }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $tempZip = Join-Path $dist ("package-" + [guid]::NewGuid().ToString('N') + ".zip")
    try {
        $archive = [IO.Compression.ZipFile]::Open($tempZip, 'Create')
        try {
            foreach ($entry in $files.GetEnumerator()) {
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $entry.Value, $entry.Key)
            }
        } finally {
            $archive.Dispose()
        }
        Move-Item -LiteralPath $tempZip -Destination $zip -Force
    } finally {
        if (Test-Path -LiteralPath $tempZip) { [IO.File]::Delete($tempZip) }
    }
    Get-Item -LiteralPath $zip
} finally {
    Pop-Location
    $env:GOOS = $previousOs
    $env:GOARCH = $previousArch
    $env:CGO_ENABLED = $previousCgo
}
