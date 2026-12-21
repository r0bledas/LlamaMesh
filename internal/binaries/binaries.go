package binaries

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

type ResolvedBinaries struct {
	BinDir             string `json:"binDir"`
	RpcServerPath      string `json:"rpcServerPath"`
	LlamaServerPath    string `json:"llamaServerPath"`
	LlamaCliPath       string `json:"llamaCliPath"`
	VersionTag         string `json:"versionTag"`
	SupportsRpcFlag    bool   `json:"supportsRpcFlag"`
	RpcSupportsMem     bool   `json:"rpcSupportsMem"`
	RpcSupportsCache   bool   `json:"rpcSupportsCache"`
	RpcSupportsThreads bool   `json:"rpcSupportsThreads"`
}

type GithubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type GithubReleaseInfo struct {
	TagName string               `json:"tag_name"`
	Assets  []GithubReleaseAsset `json:"assets"`
}

var (
	inspectCacheMu sync.Mutex
	inspectCache   = map[string]cachedInspect{}
)

type cachedInspect struct {
	res ResolvedBinaries
	ts  time.Time
}

func InvalidateInspectCache() {
	inspectCacheMu.Lock()
	inspectCache = map[string]cachedInspect{}
	inspectCacheMu.Unlock()
}

func Inspect(binDir string) ResolvedBinaries {
	key := strings.ToLower(filepath.Clean(binDir))
	inspectCacheMu.Lock()
	if c, ok := inspectCache[key]; ok && time.Since(c.ts) < 30*time.Second {
		inspectCacheMu.Unlock()
		return c.res
	}
	inspectCacheMu.Unlock()

	res := inspectUncached(binDir)
	inspectCacheMu.Lock()
	inspectCache[key] = cachedInspect{res: res, ts: time.Now()}
	inspectCacheMu.Unlock()
	return res
}

func inspectUncached(binDir string) ResolvedBinaries {
	res := ResolvedBinaries{BinDir: binDir, VersionTag: "not installed"}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	res.RpcServerPath = findExe(binDir, []string{"rpc-server" + ext, "llama-rpc-server" + ext, "ggml-rpc-server" + ext})
	res.LlamaServerPath = findExe(binDir, []string{"llama-server" + ext, "server" + ext})
	res.LlamaCliPath = findExe(binDir, []string{"llama-cli" + ext, "main" + ext})

	versionFile := filepath.Join(binDir, ".llamamesh_version")
	if raw, err := os.ReadFile(versionFile); err == nil {
		v := strings.TrimSpace(string(raw))
		if v != "" {
			res.VersionTag = v
		}
	}

	if res.LlamaServerPath != "" {
		help := sysinfo.RunQuickCmd(2500*time.Millisecond, res.LlamaServerPath, "--help")
		res.SupportsRpcFlag = strings.Contains(help, "--rpc")
		if res.VersionTag == "not installed" {
			verOut := sysinfo.RunQuickCmd(2*time.Second, res.LlamaServerPath, "--version")
			if first := firstNonEmptyLine(verOut); first != "" {
				res.VersionTag = first
			} else {
				res.VersionTag = "installed (local)"
			}
		}
	}

	if res.RpcServerPath != "" {
		rHelp := sysinfo.RunQuickCmd(2500*time.Millisecond, res.RpcServerPath, "--help")
		res.RpcSupportsMem = strings.Contains(rHelp, "--mem") || strings.Contains(rHelp, "-m,") || strings.Contains(rHelp, " -m ")
		res.RpcSupportsCache = strings.Contains(rHelp, "--cache") || strings.Contains(rHelp, "-c,") || strings.Contains(rHelp, " -c ")
		res.RpcSupportsThreads = strings.Contains(rHelp, "--threads") || strings.Contains(rHelp, "-t,")
		if res.VersionTag == "not installed" {
			res.VersionTag = "rpc-server ready"
		}
	}
	return res
}

func FetchLatestRelease() (*GithubReleaseInfo, *GithubReleaseAsset, error) {
	return FetchLatestReleaseWithBackend("")
}

func FetchLatestReleaseWithBackend(preferBackend string) (*GithubReleaseInfo, *GithubReleaseAsset, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest("GET", "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=10", nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("failed contacting GitHub releases: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}
	var rels []GithubReleaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		return nil, nil, err
	}

	hasVk := HasLocalVulkanRuntime()
	for i := range rels {
		if len(rels[i].Assets) == 0 {
			continue
		}
		if best := SelectBestAssetWithCaps(rels[i].Assets, runtime.GOOS, runtime.GOARCH, preferBackend, hasVk); best != nil {
			return &rels[i], best, nil
		}
	}
	return nil, nil, fmt.Errorf("no prebuilt llama.cpp archive matched %s/%s in recent releases", runtime.GOOS, runtime.GOARCH)
}

func HasLocalVulkanRuntime() bool {
	switch runtime.GOOS {
	case "windows":
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		_, err := os.Stat(filepath.Join(sysRoot, "System32", "vulkan-1.dll"))
		return err == nil
	case "linux":
		for _, p := range []string{"/usr/lib/x86_64-linux-gnu/libvulkan.so.1", "/usr/lib/aarch64-linux-gnu/libvulkan.so.1", "/usr/lib64/libvulkan.so.1", "/usr/lib/libvulkan.so.1"} {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func SelectBestAsset(assets []GithubReleaseAsset, goos, goarch, preferBackend string) *GithubReleaseAsset {
	return SelectBestAssetWithCaps(assets, goos, goarch, preferBackend, true)
}

func SelectBestAssetWithCaps(assets []GithubReleaseAsset, goos, goarch, preferBackend string, hasVulkan bool) *GithubReleaseAsset {
	var best *GithubReleaseAsset
	bestScore := -1

	for i := range assets {
		a := &assets[i]
		name := strings.ToLower(a.Name)
		if !(strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz")) {
			continue
		}
		if strings.Contains(name, "cudart") || strings.Contains(name, "sha256") || strings.Contains(name, "xcframework") ||
			strings.HasSuffix(name, "-ui.tar.gz") || strings.Contains(name, "android") || strings.Contains(name, "s390x") ||
			strings.Contains(name, "zdnn") {
			continue
		}
		if preferBackend == "" && (strings.Contains(name, "openvino") || strings.Contains(name, "rocm") ||
			strings.Contains(name, "sycl") || strings.Contains(name, "snapdragon") || strings.Contains(name, "opencl")) {
			continue
		}

		switch goos {
		case "windows":
			if !strings.Contains(name, "win") {
				continue
			}
		case "darwin":
			if !(strings.Contains(name, "macos") || strings.Contains(name, "darwin")) {
				continue
			}
		case "linux":
			if !(strings.Contains(name, "ubuntu") || strings.Contains(name, "linux")) {
				continue
			}
		}

		switch goarch {
		case "amd64":
			if strings.Contains(name, "arm64") || strings.Contains(name, "aarch64") {
				continue
			}
			if !(strings.Contains(name, "x64") || strings.Contains(name, "amd64") || strings.Contains(name, "x86_64")) {
				continue
			}
		case "arm64":
			if !(strings.Contains(name, "arm64") || strings.Contains(name, "aarch64")) {
				continue
			}
		}

		score := 10
		if preferBackend != "" && strings.Contains(name, strings.ToLower(preferBackend)) {
			score += 60
		} else {
			if strings.Contains(name, "vulkan") {
				if hasVulkan {
					score += 35
				} else {
					score += 5 // Deprioritize Vulkan when host lacks vulkan-1.dll / libvulkan.so.1
				}
			} else if goos == "darwin" {
				score += 35
			} else if strings.Contains(name, "cpu") || strings.Contains(name, "avx2") || (!strings.Contains(name, "cuda") && goos == "linux") {
				score += 25
			} else if strings.Contains(name, "cuda") {
				score += 4
			}
		}

		if score > bestScore {
			bestScore = score
			best = a
		}
	}
	return best
}

func DownloadAndInstall(binDir string, preferBackend string, onProgress func(stage string, pct int)) (*ResolvedBinaries, error) {
	if onProgress != nil {
		onProgress("Querying ggml-org/llama.cpp latest release...", 2)
	}
	rel, asset, err := FetchLatestReleaseWithBackend(preferBackend)
	if err != nil {
		return nil, err
	}

	_ = os.MkdirAll(binDir, 0755)
	archivePath := filepath.Join(binDir, asset.Name)

	client := &http.Client{Timeout: 15 * time.Minute}
	req, err := http.NewRequest("GET", asset.BrowserDownloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(archivePath)
	if err != nil {
		return nil, err
	}

	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}
	buf := make([]byte, 128*1024)
	var downloaded int64
	lastPct := -1

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				return nil, wErr
			}
			downloaded += int64(n)
			if total > 0 && onProgress != nil {
				pct := int((downloaded * 85) / total) + 5
				if pct != lastPct {
					lastPct = pct
					onProgress(fmt.Sprintf("Downloading %s (%d / %d MB)", asset.Name, downloaded/(1024*1024), total/(1024*1024)), pct)
				}
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = out.Close()
			return nil, rErr
		}
	}
	_ = out.Close()

	if onProgress != nil {
		onProgress("Extracting archive...", 92)
	}
	if err := ImportArchive(archivePath, binDir); err != nil {
		return nil, err
	}
	_ = os.Remove(archivePath)
	_ = os.WriteFile(filepath.Join(binDir, ".llamamesh_version"), []byte(rel.TagName+" ("+asset.Name+")\n"), 0644)

	if onProgress != nil {
		onProgress("Verifying binaries...", 99)
	}
	resolved := Inspect(binDir)
	if onProgress != nil {
		onProgress("Complete", 100)
	}
	return &resolved, nil
}

func ImportArchive(archivePath, destDir string) error {
	_ = os.MkdirAll(destDir, 0755)
	low := strings.ToLower(archivePath)
	if strings.HasSuffix(low, ".zip") {
		return extractZipFlat(archivePath, destDir)
	}
	if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
		return extractTarGzFlat(archivePath, destDir)
	}
	return fmt.Errorf("unsupported archive format (use .zip or .tar.gz)")
}

func extractZipFlat(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if base == "" || strings.HasPrefix(base, ".") {
			continue
		}
		target := filepath.Join(destDir, base)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0755
		}
		if runtime.GOOS != "windows" && ( !strings.Contains(base, ".") || strings.HasSuffix(base, ".so") || strings.HasSuffix(base, ".dylib") ) {
			mode |= 0755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, cErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if cErr != nil {
			return cErr
		}
	}
	return nil
}

func extractTarGzFlat(tarGzPath, destDir string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeSymlink {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base == "" || strings.HasPrefix(base, ".") {
			continue
		}
		target := filepath.Join(destDir, base)
		if hdr.Typeflag == tar.TypeSymlink {
			_ = os.Remove(target)
			_ = os.Symlink(filepath.Base(hdr.Linkname), target)
			continue
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			return err
		}
		_, cErr := io.Copy(out, tr)
		_ = out.Close()
		if cErr != nil {
			return cErr
		}
	}
	return nil
}

func findExe(binDir string, candidates []string) string {
	for _, name := range candidates {
		direct := filepath.Join(binDir, name)
		if isRegularFile(direct) {
			return direct
		}
	}
	// Check one directory level down inside binDir
	entries, err := os.ReadDir(binDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			for _, name := range candidates {
				sub := filepath.Join(binDir, e.Name(), name)
				if isRegularFile(sub) {
					return sub
				}
			}
		}
	}
	for _, name := range candidates {
		if lp, err := exec.LookPath(name); err == nil {
			return lp
		}
	}
	return ""
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			return t
		}
	}
	return ""
}
