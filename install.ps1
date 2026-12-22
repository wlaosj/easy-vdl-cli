$ErrorActionPreference = "Stop"

$BaseUrl = if ($env:EVDL_DOWNLOAD_BASE) { $env:EVDL_DOWNLOAD_BASE } else { "https://easy.921217.xyz/downloads/easy_vdl/cli" }
$InstallDir = if ($env:EVDL_INSTALL_DIR) { $env:EVDL_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "evdl" }
$BinName = "evdl-windows-amd64.exe"
$BinUrl = "$BaseUrl/$BinName"
$Dest = Join-Path $InstallDir "evdl.exe"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
Write-Host "Downloading $BinName from $BinUrl..."
Invoke-WebRequest -Uri $BinUrl -OutFile $Dest -UseBasicParsing

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not ($UserPath -split ";" | Where-Object { $_ -eq $InstallDir })) {
  $NewPath = if ([string]::IsNullOrEmpty($UserPath)) { $InstallDir } else { "$UserPath;$InstallDir" }
  [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
  $env:Path = "$env:Path;$InstallDir"
}

Write-Host "Installed evdl to $Dest"
& $Dest version
