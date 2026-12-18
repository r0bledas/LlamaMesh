package binaries

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type DepotFile struct {
	Category string  `json:"category"` // "llamamesh" or "llama.cpp"
	Name     string  `json:"name"`
	SizeMb   float64 `json:"sizeMb"`
	Size     int64   `json:"size"`
}

type DepotStatus struct {
	DepotDir       string      `json:"depotDir"`
	LlamaMeshFiles []DepotFile `json:"llamameshFiles"`
	LlamaCppFiles  []DepotFile `json:"llamaCppFiles"`
	TotalFiles     int         `json:"totalFiles"`
	TotalSizeMb    float64     `json:"totalSizeMb"`
	ReadyForLan    bool        `json:"readyForLan"`
}

func InspectDepot(depotDir string) DepotStatus {
	st := DepotStatus{
		DepotDir:       depotDir,
		LlamaMeshFiles: []DepotFile{},
		LlamaCppFiles:  []DepotFile{},
	}
	var totalBytes int64
	for _, cat := range []string{"llamamesh", "llama.cpp"} {
		sub := filepath.Join(depotDir, cat)
		entries, err := os.ReadDir(sub)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasSuffix(e.Name(), ".part") {
				continue
			}
			info, err := e.Info()
			if err != nil || info.Size() < 1024 {
				continue
			}
			df := DepotFile{
				Category: cat,
				Name:     e.Name(),
				Size:     info.Size(),
				SizeMb:   math.Round((float64(info.Size())/(1024*1024))*10) / 10,
			}
			totalBytes += info.Size()
			if cat == "llamamesh" {
				st.LlamaMeshFiles = append(st.LlamaMeshFiles, df)
			} else {
				st.LlamaCppFiles = append(st.LlamaCppFiles, df)
			}
		}
	}
	sort.Slice(st.LlamaMeshFiles, func(i, j int) bool { return st.LlamaMeshFiles[i].Name < st.LlamaMeshFiles[j].Name })
	sort.Slice(st.LlamaCppFiles, func(i, j int) bool { return st.LlamaCppFiles[i].Name < st.LlamaCppFiles[j].Name })
	st.TotalFiles = len(st.LlamaMeshFiles) + len(st.LlamaCppFiles)
	st.TotalSizeMb = math.Round((float64(totalBytes)/(1024*1024))*10) / 10
	st.ReadyForLan = st.TotalFiles > 0
	return st
}

type depotTargetSpec struct {
	goos    string
	goarch  string
	backend string
	hasVk   bool
}

// PreloadAllPlatforms downloads and caches cross-OS LlamaMesh binaries + official llama.cpp archives
// into depotDir so this node can onboard and provision Windows, macOS, and Linux peers offline over LAN.
func PreloadAllPlatforms(depotDir string, includeMeshBins bool, includeLlamaCpp bool, onProgress func(stage string, pct int)) (*DepotStatus, error) {
	meshDir := filepath.Join(depotDir, "llamamesh")
	llamaDir := filepath.Join(depotDir, "llama.cpp")
	_ = os.MkdirAll(meshDir, 0755)
	_ = os.MkdirAll(llamaDir, 0755)

	// Always seed the currently running LlamaMesh executable into the depot immediately
	if exe, err := os.Executable(); err == nil {
		localName := fmt.Sprintf("llamamesh-%s-%s", normalizeOsLabel(runtime.GOOS), runtime.GOARCH)
		if runtime.GOOS == "windows" {
			localName += ".exe"
		}
		dst := filepath.Join(meshDir, localName)
		if _, stErr := os.Stat(dst); stErr != nil {
			_ = copyFileSimple(exe, dst)
		}
	}

	type dlJob struct {
		url  string
		dest string
		name string
		size int64
	}
	var jobs []dlJob
	seenDest := map[string]bool{}

	client := &http.Client{Timeout: 20 * time.Second}

	if includeMeshBins {
		if onProgress != nil {
			onProgress("Querying r0bledas/LlamaMesh cross-OS release binaries...", 3)
		}
		req, _ := http.NewRequest("GET", "https://api.github.com/repos/r0bledas/LlamaMesh/releases/latest", nil)
		req.Header.Set("User-Agent", "LlamaMesh/1.0")
		if resp, err := client.Do(req); err == nil {
			var rel GithubReleaseInfo
			if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&rel) == nil {
				for _, a := range rel.Assets {
					low := strings.ToLower(a.Name)
					if strings.HasPrefix(low, "llamamesh-") && (!strings.HasSuffix(low, ".zip") || strings.Contains(low, "macos-")) {
						dst := filepath.Join(meshDir, a.Name)
						if !seenDest[dst] {
							seenDest[dst] = true
							jobs = append(jobs, dlJob{url: a.BrowserDownloadURL, dest: dst, name: a.Name, size: a.Size})
						}
					}
				}
			}
			_ = resp.Body.Close()
		}
	}

	if includeLlamaCpp {
		if onProgress != nil {
			onProgress("Querying ggml-org/llama.cpp cross-OS engine archives...", 6)
		}
		req, _ := http.NewRequest("GET", "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=10", nil)
		req.Header.Set("User-Agent", "LlamaMesh/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("could not query llama.cpp releases: %w", err)
		}
		var rels []GithubReleaseInfo
		_ = json.NewDecoder(resp.Body).Decode(&rels)
		_ = resp.Body.Close()

		var chosenRel *GithubReleaseInfo
		for i := range rels {
			if SelectBestAssetWithCaps(rels[i].Assets, "windows", "amd64", "", false) != nil {
				chosenRel = &rels[i]
				break
			}
		}
		if chosenRel == nil {
			return nil, fmt.Errorf("no official llama.cpp release with cross-platform binary assets found")
		}

		for i := range chosenRel.Assets {
			asset := &chosenRel.Assets[i]
			if !IsPreloadableLlamaCppAsset(asset.Name) {
				continue
			}
			dst := filepath.Join(llamaDir, asset.Name)
			if !seenDest[dst] {
				seenDest[dst] = true
				jobs = append(jobs, dlJob{url: asset.BrowserDownloadURL, dest: dst, name: asset.Name, size: asset.Size})
			}
		}
	}

	if len(jobs) == 0 {
		res := InspectDepot(depotDir)
		return &res, nil
	}

	dlClient := &http.Client{Timeout: 25 * time.Minute}
	for idx, j := range jobs {
		basePct := 8 + int((idx*90)/len(jobs))
		if st, err := os.Stat(j.dest); err == nil && st.Size() > 1024*100 && (j.size <= 0 || st.Size() == j.size) {
			if onProgress != nil {
				onProgress(fmt.Sprintf("Cached [%d/%d]: %s", idx+1, len(jobs), j.name), basePct)
			}
			continue
		}
		if onProgress != nil {
			onProgress(fmt.Sprintf("Preloading [%d/%d]: %s...", idx+1, len(jobs), j.name), basePct)
		}
		if err := downloadFileAtomic(dlClient, j.url, j.dest); err != nil {
			return nil, fmt.Errorf("failed preloading %s: %w", j.name, err)
		}
	}

	if onProgress != nil {
		onProgress("All cross-platform sharing binaries preloaded in local depot", 100)
	}
	res := InspectDepot(depotDir)
	return &res, nil
}

// DownloadFromPeerDepot pulls and extracts the matching llama.cpp archive directly from a LAN peer's preloaded depot.
func DownloadFromPeerDepot(peerBaseUrl string, binDir string, onProgress func(stage string, pct int)) (*ResolvedBinaries, error) {
	peerBaseUrl = strings.TrimRight(strings.TrimSpace(peerBaseUrl), "/")
	if !strings.HasPrefix(peerBaseUrl, "http://") && !strings.HasPrefix(peerBaseUrl, "https://") {
		if !strings.Contains(peerBaseUrl, ":") {
			peerBaseUrl += ":50050"
		}
		peerBaseUrl = "http://" + peerBaseUrl
	}
	hasVk := "0"
	if HasLocalVulkanRuntime() {
		hasVk = "1"
	}
	queryUrl := fmt.Sprintf("%s/api/depot/best-llama?os=%s&arch=%s&vulkan=%s", peerBaseUrl, runtime.GOOS, runtime.GOARCH, hasVk)
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(queryUrl)
	if err != nil {
		return nil, fmt.Errorf("could not reach peer depot %s: %w", peerBaseUrl, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("peer depot %s returned HTTP %d: %s", peerBaseUrl, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var info struct {
		Name        string `json:"name"`
		DownloadURL string `json:"downloadUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || info.Name == "" {
		return nil, fmt.Errorf("invalid peer depot response")
	}

	dlUrl := info.DownloadURL
	if strings.HasPrefix(dlUrl, "/") {
		dlUrl = peerBaseUrl + dlUrl
	}
	if onProgress != nil {
		onProgress("Pulling "+info.Name+" over LAN from "+peerBaseUrl+"...", 20)
	}
	_ = os.MkdirAll(binDir, 0755)
	archPath := filepath.Join(binDir, info.Name)
	if err := downloadFileAtomic(client, dlUrl, archPath); err != nil {
		return nil, err
	}
	if onProgress != nil {
		onProgress("Extracting LAN archive "+info.Name+"...", 85)
	}
	if err := ImportArchive(archPath, binDir); err != nil {
		return nil, err
	}
	_ = os.Remove(archPath)
	_ = os.WriteFile(filepath.Join(binDir, ".llamamesh_version"), []byte("lan-depot ("+info.Name+")\n"), 0644)
	resolved := Inspect(binDir)
	if onProgress != nil {
		onProgress("Installed from LAN peer depot", 100)
	}
	return &resolved, nil
}

// RegisterDepotRoutes mounts the HTTP LAN Binary Sharing Protocol endpoints on mux (/depot, /depot/install.ps1, /depot/install.sh, /depot/files/*, /api/depot/*).
func RegisterDepotRoutes(mux *http.ServeMux, depotDir string) {
	mux.HandleFunc("/api/depot/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(InspectDepot(depotDir))
	})

	mux.HandleFunc("/api/depot/best-llama", func(w http.ResponseWriter, r *http.Request) {
		goos := r.URL.Query().Get("os")
		goarch := r.URL.Query().Get("arch")
		hasVk := r.URL.Query().Get("vulkan") == "1"
		prefer := r.URL.Query().Get("backend")
		st := InspectDepot(depotDir)
		var fakeAssets []GithubReleaseAsset
		for _, f := range st.LlamaCppFiles {
			fakeAssets = append(fakeAssets, GithubReleaseAsset{Name: f.Name, Size: f.Size})
		}
		best := SelectBestAssetWithCaps(fakeAssets, goos, goarch, prefer, hasVk)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if best == nil {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": fmt.Sprintf("no preloaded llama.cpp archive in depot for %s/%s (run 'llamamesh preload-binaries' on host)", goos, goarch)})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"name":        best.Name,
			"downloadUrl": "/depot/files/llama.cpp/" + best.Name,
		})
	})

	mux.HandleFunc("/depot/files/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/depot/files/")
		parts := strings.SplitN(rel, "/", 2)
		if len(parts) != 2 || (parts[0] != "llamamesh" && parts[0] != "llama.cpp") || strings.Contains(parts[1], "..") || strings.ContainsAny(parts[1], `/\`) {
			http.NotFound(w, r)
			return
		}
		fp := filepath.Join(depotDir, parts[0], parts[1])
		if _, err := os.Stat(fp); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, parts[1]))
		http.ServeFile(w, r, fp)
	})

	mux.HandleFunc("/depot/install.ps1", func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		script := fmt.Sprintf(`$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$dir = Join-Path $env:LOCALAPPDATA "Programs\LlamaMesh"
New-Item -ItemType Directory -Path $dir -Force | Out-Null
$exe = Join-Path $dir "llamamesh.exe"
Write-Host "Pulling llamamesh-windows-$arch.exe from LAN peer http://%s ..."
Invoke-WebRequest -Uri "http://%s/depot/files/llamamesh/llamamesh-windows-$arch.exe" -OutFile $exe
if ($env:Path -notlike "*$dir*") { $env:Path = "$dir;$env:Path" }
$uPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($uPath -notlike "*$dir*") { [Environment]::SetEnvironmentVariable("Path", "$uPath;$dir", "User") }
& $exe install-llama --from-peer "http://%s"
Write-Host "Ready! Run: llamamesh join"
`, host, host, host)
		_, _ = w.Write([]byte(script))
	})

	mux.HandleFunc("/depot/install.sh", func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		script := fmt.Sprintf(`#!/usr/bin/env sh
set -eu
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in x86_64|amd64) P_ARCH="amd64" ;; arm64|aarch64) P_ARCH="arm64" ;; *) echo "Unsupported arch $ARCH"; exit 1 ;; esac
DEST="$HOME/.local/bin"
mkdir -p "$DEST"
case "$OS" in
  darwin*)
    TMP_ZIP="$(mktemp -t llamamesh.XXXXXX).zip"
    echo "Pulling LlamaMesh-macos-$P_ARCH.zip from LAN peer http://%s ..."
    curl -fsSL "http://%s/depot/files/llamamesh/LlamaMesh-macos-$P_ARCH.zip" -o "$TMP_ZIP"
    APP_DIR="/Applications"
    [ -w "$APP_DIR" ] || { APP_DIR="$HOME/Applications"; mkdir -p "$APP_DIR"; }
    rm -rf "$APP_DIR/LlamaMesh.app"
    ditto -x -k "$TMP_ZIP" "$APP_DIR"
    rm -f "$TMP_ZIP"
    chmod 755 "$APP_DIR/LlamaMesh.app/Contents/MacOS/llamamesh"
    xattr -dr com.apple.quarantine "$APP_DIR/LlamaMesh.app" 2>/dev/null || true
    ln -sf "$APP_DIR/LlamaMesh.app/Contents/MacOS/llamamesh" "$DEST/llamamesh"
    ;;
  linux*)
    echo "Pulling llamamesh-linux-$P_ARCH from LAN peer http://%s ..."
    curl -fsSL "http://%s/depot/files/llamamesh/llamamesh-linux-$P_ARCH" -o "$DEST/llamamesh"
    chmod +x "$DEST/llamamesh"
    ;;
  *)
    echo "Unsupported OS $OS"
    exit 1
    ;;
esac
"$DEST/llamamesh" install-llama --from-peer "http://%s"
echo "Ready! Run: $DEST/llamamesh join"
`, host, host, host, host, host)
		_, _ = w.Write([]byte(script))
	})

	mux.HandleFunc("/depot", func(w http.ResponseWriter, r *http.Request) {
		st := InspectDepot(depotDir)
		host := r.Host
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var rows strings.Builder
		for _, f := range st.LlamaMeshFiles {
			rows.WriteString(fmt.Sprintf(`<div><a href="/depot/files/llamamesh/%s" style="color:#fff;">%s</a> <span style="color:#888;">(%.1f MB)</span></div>`, f.Name, f.Name, f.SizeMb))
		}
		for _, f := range st.LlamaCppFiles {
			rows.WriteString(fmt.Sprintf(`<div><a href="/depot/files/llama.cpp/%s" style="color:#fff;">%s</a> <span style="color:#888;">(%.1f MB)</span></div>`, f.Name, f.Name, f.SizeMb))
		}
		if rows.Len() == 0 {
			rows.WriteString(`<div style="color:#888;">No binaries preloaded yet. Run "llamamesh preload-binaries" or click PRELOAD ALL OS BINARIES in Web Studio.</div>`)
		}
		html := fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>LlamaMesh LAN Sharing Depot</title>
<style>body{background:#050505;color:#fff;font-family:Consolas,monospace;padding:24px;max-width:920px;margin:0 auto}
.box{border:1px solid #333;background:#0d0d0d;padding:14px;margin-bottom:16px}code{background:#000;border:1px solid #444;padding:6px 10px;display:block;margin-top:6px}</style></head>
<body><h2>LLAMAMESH // ZERO-INTERNET LAN BINARY SHARING DEPOT</h2>
<div class="box"><strong>1-LINE WINDOWS LAN ONBOARDING (POWERSHELL):</strong><code>irm http://%s/depot/install.ps1 | iex</code></div>
<div class="box"><strong>1-LINE MACOS / LINUX LAN ONBOARDING (TERMINAL):</strong><code>curl -fsSL http://%s/depot/install.sh | sh</code></div>
<div class="box"><strong>PRELOADED CROSS-PLATFORM BINARIES (%d FILES // %.1f MB):</strong><div style="margin-top:10px;line-height:1.8">%s</div></div>
</body></html>`, host, host, st.TotalFiles, st.TotalSizeMb, rows.String())
		_, _ = w.Write([]byte(html))
	})
}

// IsPreloadableLlamaCppAsset returns true for every official llama.cpp binary and CUDA runtime archive
// (Windows/macOS/Linux/Android across CPU, Vulkan, Metal, CUDA, ROCm/HIP, SYCL, OpenVINO, OpenCL, etc.).
func IsPreloadableLlamaCppAsset(name string) bool {
	low := strings.ToLower(name)
	if !(strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz")) {
		return false
	}
	if strings.Contains(low, "sha256") || strings.Contains(low, "xcframework") || strings.HasSuffix(low, "-ui.tar.gz") {
		return false
	}
	return strings.HasPrefix(low, "llama-") || strings.HasPrefix(low, "cudart-llama-")
}

func normalizeOsLabel(goos string) string {
	if goos == "darwin" {
		return "macos"
	}
	return goos
}

func copyFileSimple(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func downloadFileAtomic(client *http.Client, urlStr string, dest string) error {
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, urlStr)
	}
	part := dest + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		return err
	}
	_ = out.Close()
	_ = os.Remove(dest)
	return os.Rename(part, dest)
}
