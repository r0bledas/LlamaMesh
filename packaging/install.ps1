# One-line Windows Per-User Installer for LlamaMesh (No Administrator UAC required)
$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$repo = "r0bledas/LlamaMesh"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$destDir = Join-Path $env:LOCALAPPDATA "Programs\LlamaMesh"
New-Item -ItemType Directory -Path "$destDir\models", "$destDir\llama.cpp" -Force | Out-Null

$url = "https://github.com/$repo/releases/latest/download/llamamesh-windows-$arch.exe"
$exe = Join-Path $destDir "llamamesh.exe"
Write-Host "Downloading LlamaMesh ($arch) to $exe ..."
Invoke-WebRequest -Uri $url -OutFile $exe

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$destDir*") {
  [Environment]::SetEnvironmentVariable("Path", "$userPath;$destDir", "User")
}
if ($env:Path -notlike "*$destDir*") {
  $env:Path = "$env:Path;$destDir"
}
Write-Host "Installed LlamaMesh to $destDir (available immediately in this terminal). Run 'llamamesh' or 'llamamesh gui' to start!"
