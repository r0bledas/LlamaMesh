package hub

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CuratedPreset struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	FileName    string  `json:"fileName"`
	SizeGb      float64 `json:"sizeGb"`
	Recommended string  `json:"recommended"`
	URL         string  `json:"url"`
}

func Presets() []CuratedPreset {
	return []CuratedPreset{
		{
			ID:          "qwen2.5-1.5b",
			Title:       "Qwen 2.5 1.5B Instruct (Q4_K_M)",
			FileName:    "qwen2.5-1.5b-instruct-q4_k_m.gguf",
			SizeGb:      1.12,
			Recommended: "Instant 1-minute cluster test (fits on any machine)",
			URL:         "https://huggingface.co/Qwen/Qwen2.5-1.5B-Instruct-GGUF/resolve/main/qwen2.5-1.5b-instruct-q4_k_m.gguf",
		},
		{
			ID:          "llama-3.2-3b",
			Title:       "Llama 3.2 3B Instruct (Q4_K_M)",
			FileName:    "Llama-3.2-3B-Instruct-Q4_K_M.gguf",
			SizeGb:      2.02,
			Recommended: "Fast everyday assistant (4+ GB RAM)",
			URL:         "https://huggingface.co/bartowski/Llama-3.2-3B-Instruct-GGUF/resolve/main/Llama-3.2-3B-Instruct-Q4_K_M.gguf",
		},
		{
			ID:          "qwen2.5-7b",
			Title:       "Qwen 2.5 7B Instruct (Q4_K_M)",
			FileName:    "Qwen2.5-7B-Instruct-Q4_K_M.gguf",
			SizeGb:      4.68,
			Recommended: "Strong coding & reasoning (8+ GB pooled RAM)",
			URL:         "https://huggingface.co/bartowski/Qwen2.5-7B-Instruct-GGUF/resolve/main/Qwen2.5-7B-Instruct-Q4_K_M.gguf",
		},
		{
			ID:          "qwen2.5-14b",
			Title:       "Qwen 2.5 14B Instruct (Q4_K_M)",
			FileName:    "Qwen2.5-14B-Instruct-Q4_K_M.gguf",
			SizeGb:      8.99,
			Recommended: "2-Laptop RPC Cluster Sweet Spot (14+ GB pooled RAM)",
			URL:         "https://huggingface.co/bartowski/Qwen2.5-14B-Instruct-GGUF/resolve/main/Qwen2.5-14B-Instruct-Q4_K_M.gguf",
		},
		{
			ID:          "qwen2.5-32b",
			Title:       "Qwen 2.5 32B Instruct (Q4_K_M)",
			FileName:    "Qwen2.5-32B-Instruct-Q4_K_M.gguf",
			SizeGb:      19.85,
			Recommended: "2-4 Machine Heavyweight Cluster (24+ GB pooled RAM)",
			URL:         "https://huggingface.co/bartowski/Qwen2.5-32B-Instruct-GGUF/resolve/main/Qwen2.5-32B-Instruct-Q4_K_M.gguf",
		},
	}
}

func ResolveTarget(idOrUrl string) (url string, fileName string, err error) {
	clean := strings.TrimSpace(idOrUrl)
	if clean == "" {
		return "", "", fmt.Errorf("empty model preset or URL")
	}
	for _, p := range Presets() {
		if strings.EqualFold(p.ID, clean) || strings.EqualFold(p.FileName, clean) {
			return p.URL, p.FileName, nil
		}
	}
	if strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "https://") {
		// Normalize HuggingFace /blob/ links into direct /resolve/ download links automatically!
		if strings.Contains(clean, "huggingface.co/") && strings.Contains(clean, "/blob/") {
			clean = strings.Replace(clean, "/blob/", "/resolve/", 1)
		}
		base := filepath.Base(strings.Split(clean, "?")[0])
		if !strings.HasSuffix(strings.ToLower(base), ".gguf") {
			return "", "", fmt.Errorf("URL must point to a .gguf file (got %s)", base)
		}
		return clean, base, nil
	}
	return "", "", fmt.Errorf("unknown preset %q (use preset ID like qwen2.5-1.5b or a direct https://.../*.gguf URL)", clean)
}

func DownloadGguf(idOrUrl string, destDir string, onProgress func(stage string, pct int)) (string, error) {
	dlUrl, fileName, err := ResolveTarget(idOrUrl)
	if err != nil {
		return "", err
	}
	_ = os.MkdirAll(destDir, 0755)
	finalPath := filepath.Join(destDir, fileName)
	partPath := finalPath + ".part"

	var existingBytes int64
	if st, err := os.Stat(partPath); err == nil {
		existingBytes = st.Size()
	}

	client := &http.Client{Timeout: 2 * time.Hour}
	req, err := http.NewRequest("GET", dlUrl, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")
	if existingBytes > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingBytes))
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out *os.File
	var totalBytes int64
	switch resp.StatusCode {
	case 206:
		totalBytes = existingBytes + resp.ContentLength
		out, err = os.OpenFile(partPath, os.O_APPEND|os.O_WRONLY, 0644)
	case 200:
		existingBytes = 0
		totalBytes = resp.ContentLength
		out, err = os.Create(partPath)
	default:
		return "", fmt.Errorf("download server returned HTTP %d", resp.StatusCode)
	}
	if err != nil {
		return "", err
	}

	buf := make([]byte, 256*1024)
	downloaded := existingBytes
	lastPct := -1
	t0 := time.Now()

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				return "", wErr
			}
			downloaded += int64(n)
			if totalBytes > 0 && onProgress != nil {
				pct := int((downloaded * 100) / totalBytes)
				if pct != lastPct {
					lastPct = pct
					elapsed := time.Since(t0).Seconds()
					speedMb := 0.0
					if elapsed > 0.2 {
						speedMb = float64(downloaded-existingBytes) / (1024 * 1024) / elapsed
					}
					onProgress(fmt.Sprintf("Pulling %s (%d / %d MB @ %.1f MB/s)",
						fileName, downloaded/(1024*1024), totalBytes/(1024*1024), speedMb), pct)
				}
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = out.Close()
			return "", rErr
		}
	}
	_ = out.Close()

	_ = os.Remove(finalPath)
	if err := os.Rename(partPath, finalPath); err != nil {
		return "", err
	}
	if onProgress != nil {
		onProgress("Ready: "+fileName, 100)
	}
	return finalPath, nil
}

// DiscoverExternalModelDirs locates existing zero-copy GGUF folders (LM Studio, Ollama/Downloads, eLlama)
func DiscoverExternalModelDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []string{
		filepath.Join(home, ".lmstudio", "models"),
		filepath.Join(home, ".cache", "lm-studio", "models"),
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "Documents", "models"),
		`F:\llms`,
		`D:\llms`,
	}
	var found []string
	for _, dir := range candidates {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		if hasAnyGguf(dir, 3) {
			found = append(found, dir)
		}
	}
	return found
}

func hasAnyGguf(root string, maxDepth int) bool {
	found := false
	rootSlash := strings.Count(filepath.Clean(root), string(os.PathSeparator))
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return filepath.SkipDir
		}
		if found {
			return filepath.SkipAll
		}
		depth := strings.Count(filepath.Clean(p), string(os.PathSeparator)) - rootSlash
		if d.IsDir() && depth > maxDepth {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
