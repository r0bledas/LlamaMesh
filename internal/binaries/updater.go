package binaries

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type UpdateStatus struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	AssetName       string `json:"assetName,omitempty"`
	AssetURL        string `json:"assetUrl,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	IsMacAppBundle  bool   `json:"isMacAppBundle"`
	CheckedAt       string `json:"checkedAt"`
}

var (
	updCacheMu sync.Mutex
	updCached  *UpdateStatus
	updCacheTs time.Time
)

func IsNewerVersion(latest, current string) bool {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			n, _ := strconv.Atoi(parts[i])
			out[i] = n
		}
		return out
	}
	l := parse(latest)
	c := parse(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func ExpectedUpdateAssetName(goos, goarch string, isMacApp bool) string {
	switch goos {
	case "darwin":
		if isMacApp {
			return fmt.Sprintf("LlamaMesh-macos-%s.zip", goarch)
		}
		return fmt.Sprintf("llamamesh-macos-%s", goarch)
	case "windows":
		return fmt.Sprintf("llamamesh-windows-%s.exe", goarch)
	default:
		return fmt.Sprintf("llamamesh-linux-%s", goarch)
	}
}

func DetectMacAppBundle(exePath string) (string, bool) {
	idx := strings.Index(exePath, ".app/Contents/MacOS")
	if idx < 0 {
		return "", false
	}
	return exePath[:idx+4], true
}

func CheckLlamaMeshUpdate(currentVersion string, force bool) (UpdateStatus, error) {
	updCacheMu.Lock()
	if !force && updCached != nil && time.Since(updCacheTs) < 10*time.Minute {
		cp := *updCached
		updCacheMu.Unlock()
		return cp, nil
	}
	updCacheMu.Unlock()

	exe, _ := os.Executable()
	_, isMacApp := DetectMacAppBundle(exe)
	wantAsset := ExpectedUpdateAssetName(goruntime.GOOS, goruntime.GOARCH, isMacApp)

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest("GET", "https://api.github.com/repos/r0bledas/LlamaMesh/releases/latest", nil)
	if err != nil {
		return UpdateStatus{}, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/"+currentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return UpdateStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return UpdateStatus{}, fmt.Errorf("GitHub releases API returned HTTP %d", resp.StatusCode)
	}

	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return UpdateStatus{}, err
	}

	st := UpdateStatus{
		CurrentVersion:  strings.TrimPrefix(currentVersion, "v"),
		LatestVersion:   strings.TrimPrefix(rel.TagName, "v"),
		UpdateAvailable: IsNewerVersion(rel.TagName, currentVersion),
		ReleaseURL:      rel.HTMLURL,
		IsMacAppBundle:  isMacApp,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, wantAsset) {
			st.AssetName = a.Name
			st.AssetURL = a.BrowserDownloadURL
			break
		}
	}

	updCacheMu.Lock()
	cp := st
	updCached = &cp
	updCacheTs = time.Now()
	updCacheMu.Unlock()
	return st, nil
}

// ApplySelfUpdate downloads the latest release asset and prepares an atomic swap + relaunch.
func ApplySelfUpdate(currentVersion string) (UpdateStatus, error) {
	st, err := CheckLlamaMeshUpdate(currentVersion, true)
	if err != nil {
		return st, err
	}
	if st.AssetURL == "" {
		return st, fmt.Errorf("no matching release asset found for %s/%s", goruntime.GOOS, goruntime.GOARCH)
	}
	exe, err := os.Executable()
	if err != nil {
		return st, err
	}
	exe, _ = filepath.EvalSymlinks(exe)

	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequest("GET", st.AssetURL, nil)
	if err != nil {
		return st, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/"+currentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return st, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	// macOS .app bundle self-update via ditto + detached swap & open
	if appPath, ok := DetectMacAppBundle(exe); ok && goruntime.GOOS == "darwin" {
		tmpDir, err := os.MkdirTemp("", "llamamesh-upd-*")
		if err != nil {
			return st, err
		}
		zipPath := filepath.Join(tmpDir, st.AssetName)
		out, err := os.Create(zipPath)
		if err != nil {
			return st, err
		}
		if _, err := io.Copy(out, resp.Body); err != nil {
			_ = out.Close()
			return st, err
		}
		_ = out.Close()

		extractDir := filepath.Join(tmpDir, "extracted")
		if err := os.MkdirAll(extractDir, 0755); err != nil {
			return st, err
		}
		if outBytes, err := exec.Command("ditto", "-x", "-k", zipPath, extractDir).CombinedOutput(); err != nil {
			return st, fmt.Errorf("failed extracting macOS update: %v (%s)", err, strings.TrimSpace(string(outBytes)))
		}
		newApp := filepath.Join(extractDir, "LlamaMesh.app")
		if _, err := os.Stat(newApp); err != nil {
			return st, fmt.Errorf("extracted archive missing LlamaMesh.app")
		}
		_ = exec.Command("xattr", "-dr", "com.apple.quarantine", newApp).Run()

		script := `sleep 1; pkill -x llamamesh-menubar 2>/dev/null || true; pkill -x llamamesh 2>/dev/null || true; sleep 0.6; rm -rf "$1"; mv "$2" "$1"; xattr -dr com.apple.quarantine "$1" 2>/dev/null || true; open -n "$1"; rm -rf "$3"`
		cmd := exec.Command("sh", "-c", script, "_", appPath, newApp, tmpDir)
		if err := cmd.Start(); err != nil {
			return st, fmt.Errorf("failed scheduling app relaunch: %w", err)
		}
		return st, nil
	}

	// Standalone binary update (Windows / Linux / macOS CLI)
	newPath := exe + ".new"
	oldPath := exe + ".old"
	out, err := os.Create(newPath)
	if err != nil {
		return st, err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		_ = os.Remove(newPath)
		return st, err
	}
	_ = out.Close()
	if goruntime.GOOS != "windows" {
		_ = os.Chmod(newPath, 0755)
	}
	_ = os.Remove(oldPath)
	if err := os.Rename(exe, oldPath); err != nil {
		_ = os.Remove(newPath)
		return st, fmt.Errorf("failed moving current binary aside: %w", err)
	}
	if err := os.Rename(newPath, exe); err != nil {
		_ = os.Rename(oldPath, exe)
		return st, fmt.Errorf("failed placing updated binary: %w", err)
	}

	// Relaunch Web Studio cleanly (never use cmd.exe start "" "..." which mangles quotes into \\)
	if goruntime.GOOS == "windows" {
		psSafe := strings.ReplaceAll(exe, "'", "''")
		psCmd := fmt.Sprintf("Start-Sleep -Milliseconds 1200; Start-Process -FilePath '%s' -ArgumentList 'gui','--bind-all','--no-open' -WindowStyle Hidden", psSafe)
		cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command", psCmd)
		_ = cmd.Start()
	} else {
		cmd := exec.Command("sh", "-c", `sleep 1; "$1" gui --bind-all --no-open >/dev/null 2>&1 &`, "_", exe)
		_ = cmd.Start()
	}
	return st, nil
}
