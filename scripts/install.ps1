param(
    [string]$Repository = "__GITHUB_REPOSITORY__",
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "Programs\Media Sanitizer")
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Repository) -or $Repository -eq "__GITHUB_REPOSITORY__") {
    throw "Set -Repository to the GitHub owner/repository for this project."
}

$releaseApi = "https://api.github.com/repos/$Repository/releases/latest"
$headers = @{
    "Accept" = "application/vnd.github+json"
    "User-Agent" = "media-sanitizer-installer"
}
$release = Invoke-RestMethod -Uri $releaseApi -Headers $headers
$architecture = $env:PROCESSOR_ARCHITEW6432
if ([string]::IsNullOrWhiteSpace($architecture)) {
    $architecture = $env:PROCESSOR_ARCHITECTURE
}
if ($architecture -eq "ARM64") {
    $packageArchitecture = "arm64"
}
elseif ($architecture -eq "AMD64") {
    $packageArchitecture = "amd64"
}
else {
    throw "Unsupported Windows architecture: $architecture"
}

$assetName = "media-sanitizer-windows-$packageArchitecture.zip"
$asset = $release.assets | Where-Object { $_.name -eq $assetName } | Select-Object -First 1
if (-not $asset) {
    throw "Release $($release.tag_name) does not contain $assetName."
}

$workDir = Join-Path ([System.IO.Path]::GetTempPath()) ("media-sanitizer-install-" + [guid]::NewGuid().ToString("N"))
$archive = Join-Path $workDir $assetName
$extractDir = Join-Path $workDir "package"
try {
    New-Item -ItemType Directory -Path $extractDir -Force | Out-Null
    Invoke-WebRequest -Uri $asset.browser_download_url -Headers @{ "User-Agent" = "media-sanitizer-installer" } -OutFile $archive -UseBasicParsing
    Expand-Archive -LiteralPath $archive -DestinationPath $extractDir -Force

    $requiredFiles = @("media-sanitizer.exe", "media-sanitizer-api.exe")
    foreach ($file in $requiredFiles) {
        if (-not (Test-Path -LiteralPath (Join-Path $extractDir $file) -PathType Leaf)) {
            throw "Downloaded package is missing $file."
        }
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    foreach ($file in $requiredFiles) {
        Copy-Item -LiteralPath (Join-Path $extractDir $file) -Destination (Join-Path $InstallDir $file) -Force
    }
    Copy-Item -LiteralPath (Join-Path $extractDir "README.txt") -Destination (Join-Path $InstallDir "README.txt") -Force
    Write-Output "Media Sanitizer $($release.tag_name) ($packageArchitecture) installed to $InstallDir"
    Write-Output "UI:  $(Join-Path $InstallDir 'media-sanitizer.exe')"
    Write-Output "API: $(Join-Path $InstallDir 'media-sanitizer-api.exe')"
}
finally {
    if (Test-Path -LiteralPath $workDir) {
        Remove-Item -LiteralPath $workDir -Recurse -Force
    }
}
