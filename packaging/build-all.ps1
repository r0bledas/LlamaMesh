# packaging/build-all.ps1 — Builds all 6 cross-platform standalone Go binaries + Native Windows WinForms Desktop + macOS .app bundle + SHA256SUMS
$ErrorActionPreference = "Stop"
$env:PATH = "C:\Users\T450\scoop\shims;" + $env:PATH
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$verMatch = Select-String -Path (Join-Path $root "internal\models\models.go") -Pattern 'const Version = "([^"]+)"'
$ver = if ($verMatch) { "v" + $verMatch.Matches[0].Groups[1].Value } else { "v1.0.2" }

$dist = Join-Path $root "dist"
if (Test-Path $dist) { Remove-Item $dist -Recurse -Force }
New-Item -ItemType Directory -Path $dist -Force | Out-Null

$targets = @(
  @{ GOOS="windows"; GOARCH="amd64"; Out="llamamesh-windows-amd64.exe" },
  @{ GOOS="windows"; GOARCH="arm64"; Out="llamamesh-windows-arm64.exe" },
  @{ GOOS="darwin";  GOARCH="arm64"; Out="llamamesh-macos-arm64" },
  @{ GOOS="darwin";  GOARCH="amd64"; Out="llamamesh-macos-amd64" },
  @{ GOOS="linux";   GOARCH="amd64"; Out="llamamesh-linux-amd64" },
  @{ GOOS="linux";   GOARCH="arm64"; Out="llamamesh-linux-arm64" }
)

$env:CGO_ENABLED = "0"
foreach ($t in $targets) {
  $env:GOOS = $t.GOOS
  $env:GOARCH = $t.GOARCH
  $outFile = Join-Path $dist $t.Out
  Write-Host "Building $($t.Out)..."
  go build -trimpath -ldflags "-s -w" -o $outFile ./cmd/llamamesh
  if ($LASTEXITCODE -ne 0) { throw "Go build failed for $($t.Out)" }
}
Remove-Item Env:GOOS -ErrorAction SilentlyContinue
Remove-Item Env:GOARCH -ErrorAction SilentlyContinue

# Build Native Windows Desktop WinForms Launcher (self-contained single-file) and bundle Portable Windows ZIP
Write-Host "Publishing Native Windows Desktop GUI (LlamaMesh-Desktop.exe)..."
$winStage = Join-Path $dist "LlamaMesh-Portable-win-x64"
New-Item -ItemType Directory -Path "$winStage\models", "$winStage\llama.cpp" -Force | Out-Null
dotnet publish .\desktop-windows\LlamaMesh.Desktop.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:EnableCompressionInSingleFile=true -o $winStage --nologo
Copy-Item (Join-Path $dist "llamamesh-windows-amd64.exe") (Join-Path $winStage "llamamesh.exe") -Force
Copy-Item (Join-Path $root "README.md") (Join-Path $winStage "README.md") -Force -ErrorAction SilentlyContinue
Compress-Archive -Path "$winStage\*" -DestinationPath (Join-Path $dist "LlamaMesh-Portable-$ver-win-x64.zip") -Force
Remove-Item $winStage -Recurse -Force

# Build unified macOS Apple Silicon & Intel .app Bundle ZIPs (no duplicate standalone macOS binaries)
foreach ($macArch in @("arm64", "amd64")) {
  Write-Host "Packaging macOS LlamaMesh.app bundle ($macArch)..."
  $macStage = Join-Path $dist "mac_stage_$macArch\LlamaMesh.app\Contents"
  New-Item -ItemType Directory -Path "$macStage\MacOS", "$macStage\Resources" -Force | Out-Null
  Copy-Item (Join-Path $PSScriptRoot "macos\Info.plist") (Join-Path $macStage "Info.plist") -Force
  $rawBin = Join-Path $dist "llamamesh-macos-$macArch"
  Copy-Item $rawBin (Join-Path $macStage "MacOS\llamamesh") -Force
  Compress-Archive -Path (Join-Path $dist "mac_stage_$macArch\LlamaMesh.app") -DestinationPath (Join-Path $dist "LlamaMesh-macos-$macArch.zip") -Force
  Remove-Item (Join-Path $dist "mac_stage_$macArch") -Recurse -Force
  Remove-Item $rawBin -Force
}

# Generate SHA256SUMS.txt
$sums = Get-ChildItem $dist -File | Sort-Object Name | ForEach-Object {
  $h = (Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower()
  "$h  $($_.Name)"
}
$sums | Out-File (Join-Path $dist "SHA256SUMS.txt") -Encoding utf8
Write-Host "ALL RELEASE ARTIFACTS BUILT IN $dist"
