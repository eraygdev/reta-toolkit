$ErrorActionPreference = "Stop"

$Repo = "eraygdev/reta-toolkit"
$Arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq "Arm64") { "arm64" } else { "amd64" }
$Asset = "reta-windows-$Arch.exe"
$Url = "https://github.com/$Repo/releases/latest/download/$Asset"
$ChecksumUrl = "https://github.com/$Repo/releases/latest/download/checksums.txt"

$InstallDir = Join-Path $env:LOCALAPPDATA "reta\bin"
$BinPath = Join-Path $InstallDir "reta.exe"
$TempBin = "$BinPath.tmp"
$ChecksumPath = Join-Path $InstallDir "checksums.txt"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
Write-Host "Downloading $Asset..."
try {
    Invoke-WebRequest -Uri $Url -OutFile $TempBin -UseBasicParsing
    Invoke-WebRequest -Uri $ChecksumUrl -OutFile $ChecksumPath -UseBasicParsing

    $ExpectedHash = $null
    foreach ($Line in Get-Content $ChecksumPath) {
        $Parts = ($Line.Trim() -split "\s+")
        if ($Parts.Count -ge 2 -and $Parts[1].TrimStart("*") -eq $Asset) {
            $ExpectedHash = $Parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $ExpectedHash) {
        throw "Checksum entry not found for $Asset."
    }
    $ActualHash = (Get-FileHash -Path $TempBin -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($ActualHash -ne $ExpectedHash) {
        throw "Checksum mismatch for $Asset (expected $ExpectedHash, got $ActualHash)."
    }
    if (Test-Path $BinPath) {
        & $BinPath apply --watch-stop 2>$null | Out-Null
        $OldBin = "$BinPath.old"
        Remove-Item -Force $OldBin -ErrorAction SilentlyContinue
        try {
            Move-Item -Force -Path $BinPath -Destination $OldBin -ErrorAction Stop
        } catch {
            # Ignore rename failure; overwrite directly.
        }
    }
    Move-Item -Force -Path $TempBin -Destination $BinPath
} finally {
    Remove-Item -Force $TempBin, $ChecksumPath -ErrorAction SilentlyContinue
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not ($UserPath -split ";" | Where-Object { $_ -eq $InstallDir })) {
    $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    $env:Path = "$env:Path;$InstallDir"
    Write-Host "Added $InstallDir to User PATH"
}

& $BinPath --version | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Installed binary failed '--version' check." }
& $BinPath port --help | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Installed binary failed 'port' integration check." }
& $BinPath clean --help | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Installed binary failed 'clean' integration check." }
$OrigInternal = $env:RETA_INTERNAL
try {
    $env:RETA_INTERNAL = "1"
    & $BinPath export --help | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Installed binary failed 'export' integration check." }
} finally {
    if ($null -eq $OrigInternal) {
        Remove-Item Env:RETA_INTERNAL -ErrorAction SilentlyContinue
    } else {
        $env:RETA_INTERNAL = $OrigInternal
    }
}

& $BinPath doctor --fix | Out-Null
$global:LASTEXITCODE = 0
$BaseMK = Join-Path $env:USERPROFILE ".reta\lib\base.mk"
if (-not (Test-Path $BaseMK)) {
    Write-Host "Warning: $BaseMK was not created; run 'reta doctor --fix'." -ForegroundColor Yellow
}

$ProfileDir = Split-Path -Parent $PROFILE
if ($ProfileDir -and -not (Test-Path $ProfileDir)) {
    New-Item -ItemType Directory -Force -Path $ProfileDir | Out-Null
}
if (-not (Test-Path $PROFILE)) {
    New-Item -ItemType File -Force -Path $PROFILE | Out-Null
}
$ProfileContent = Get-Content $PROFILE -Raw -ErrorAction SilentlyContinue
if (-not ($ProfileContent -match "RETA\*")) {
    Add-Content -Path $PROFILE -Value "`n# ===RETA*===`nif (Get-Command reta -ErrorAction SilentlyContinue) { Invoke-Expression (& reta shell-init powershell | Out-String) }`n# ==========="
    Write-Host "Added rcd integration to $PROFILE"
}

$CurrentPolicy = Get-ExecutionPolicy -ErrorAction SilentlyContinue
if ($CurrentPolicy -eq "Restricted") {
    Write-Host "Warning: PowerShell ExecutionPolicy is 'Restricted'. To allow rcd to load in new terminals, run:" -ForegroundColor Yellow
    Write-Host "         Set-ExecutionPolicy -Scope CurrentUser RemoteSigned" -ForegroundColor Cyan
}

Write-Host "Installed reta to $BinPath"
Write-Host "Run 'reta doctor' in a new PowerShell window to verify."