package hub

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	hfQuantRe = regexp.MustCompile(`(?i)(UD-I?Q[0-9]+_[A-Z0-9_]+|I?Q[0-9]+_[A-Z0-9_]+|Q[0-9]+_[0-9]|BF16|F16|F32|MXFP4)`)
	hfSplitRe = regexp.MustCompile(`(?i)-0000[0-9]-of-000[0-9]+\.gguf$`)
)

type HfRepoSummary struct {
	ID           string   `json:"id"`
	Author       string   `json:"author"`
	Downloads    int64    `json:"downloads"`
	Likes        int64    `json:"likes"`
	PipelineTag  string   `json:"pipelineTag"`
	LastModified string   `json:"lastModified"`
	Tags         []string `json:"tags,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type HfRepoDetails struct {
	ID           string       `json:"id"`
	Author       string       `json:"author"`
	Downloads    int64        `json:"downloads"`
	Likes        int64        `json:"likes"`
	PipelineTag  string       `json:"pipelineTag"`
	LastModified string       `json:"lastModified"`
	Architecture string       `json:"architecture"`
	Capabilities []string     `json:"capabilities"`
	Readme       string       `json:"readme"`
	Files        []HfGgufFile `json:"files"`
}

var (
	repoCacheMu sync.Mutex
	repoCache   = map[string]cachedRepoDetails{}
)

type cachedRepoDetails struct {
	details HfRepoDetails
	fetched time.Time
}

type HfGgufFile struct {
	RepoID       string   `json:"repoId"`
	RFilename    string   `json:"rfilename"`
	FileName     string   `json:"fileName"`
	Quantization string   `json:"quantization"`
	SizeBytes    int64    `json:"sizeBytes"`
	SizeMb       int64    `json:"sizeMb"`
	SizeGb       float64  `json:"sizeGb"`
	EstimatedMb  int64    `json:"estimatedTotalMb"`
	DownloadURL  string   `json:"downloadUrl"`
	IsMmproj     bool     `json:"isMmproj"`
	IsAuxiliary  bool     `json:"isAuxiliary,omitempty"`
	IsSplitPart  bool     `json:"isSplitPart"`
	PartCount    int      `json:"partCount,omitempty"`
	SplitURLs    []string `json:"splitUrls,omitempty"`
}

func SearchHuggingFaceGguf(query string, limit int) ([]HfRepoSummary, error) {
	return SearchHuggingFaceGgufSorted(query, "downloads", limit)
}

func SearchHuggingFaceGgufSorted(query string, sortBy string, limit int) ([]HfRepoSummary, error) {
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	hfSort := "downloads"
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "likes":
		hfSort = "likes"
	case "recent", "lastmodified", "updated":
		hfSort = "lastModified"
	}
	apiUrl := fmt.Sprintf("https://huggingface.co/api/models?filter=gguf&sort=%s&direction=-1&limit=%d", hfSort, limit)
	if q != "" {
		apiUrl += "&search=" + url.QueryEscape(q)
	}
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest("GET", apiUrl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach Hugging Face Hub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Hugging Face Hub returned HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		ID           string   `json:"id"`
		ModelID      string   `json:"modelId"`
		Author       string   `json:"author"`
		Downloads    int64    `json:"downloads"`
		Likes        int64    `json:"likes"`
		PipelineTag  string   `json:"pipeline_tag"`
		LastModified string   `json:"lastModified"`
		Tags         []string `json:"tags"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]HfRepoSummary, 0, len(raw))
	for _, r := range raw {
		id := r.ID
		if id == "" {
			id = r.ModelID
		}
		if id == "" {
			continue
		}
		author := r.Author
		if author == "" && strings.Contains(id, "/") {
			author = strings.SplitN(id, "/", 2)[0]
		}
		out = append(out, HfRepoSummary{
			ID:           id,
			Author:       author,
			Downloads:    r.Downloads,
			Likes:        r.Likes,
			PipelineTag:  r.PipelineTag,
			LastModified: r.LastModified,
			Tags:         r.Tags,
			Capabilities: InferCapabilities(id, r.Tags, r.PipelineTag, ""),
		})
	}
	return out, nil
}

// StripYamlFrontmatter removes leading --- ... --- YAML metadata from HF README.md files.
func StripYamlFrontmatter(md string) string {
	trimmed := strings.TrimSpace(md)
	if !strings.HasPrefix(trimmed, "---") {
		return trimmed
	}
	rest := trimmed[3:]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return trimmed
	}
	return strings.TrimSpace(rest[idx+4:])
}

// InferCapabilities derives monochrome capability badges (VISION, TOOLS, REASONING, CODING, MOE).
func InferCapabilities(repoID string, tags []string, pipelineTag string, readme string) []string {
	blob := strings.ToLower(repoID + " " + pipelineTag + " " + strings.Join(tags, " "))
	if len(readme) > 2000 {
		blob += " " + strings.ToLower(readme[:2000])
	} else {
		blob += " " + strings.ToLower(readme)
	}
	var caps []string
	has := func(kws ...string) bool {
		for _, k := range kws {
			if strings.Contains(blob, k) {
				return true
			}
		}
		return false
	}
	if has("vision", "image-text", "multimodal", "-vl-", "_vl_", "llava", "gemma-3", "gemma-4", "qwen2-vl", "qwen2.5-vl") {
		caps = append(caps, "VISION")
	}
	if has("tool", "function-call", "function_call", "agentic") {
		caps = append(caps, "TOOLS")
	}
	if has("reason", "thinking", "r1", "qwq", "deepseek-r1", "cot") {
		caps = append(caps, "REASONING")
	}
	if has("coder", "code", "starcoder", "codellama", "devstral") {
		caps = append(caps, "CODING")
	}
	if has("moe", "mixtral", "-a3b", "-a2b", "a22b", "experts") {
		caps = append(caps, "MOE")
	}
	return caps
}

func FetchRepoDetails(repoID string) (HfRepoDetails, error) {
	cleanRepo := strings.TrimSpace(repoID)
	cleanRepo = strings.TrimPrefix(cleanRepo, "https://huggingface.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "http://huggingface.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "https://hf.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "hf.co/")
	cleanRepo = strings.Trim(cleanRepo, "/")
	parts := strings.Split(cleanRepo, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return HfRepoDetails{}, fmt.Errorf("invalid Hugging Face repo %q (expected owner/repo)", repoID)
	}
	cleanRepo = parts[0] + "/" + parts[1]

	repoCacheMu.Lock()
	if cached, ok := repoCache[strings.ToLower(cleanRepo)]; ok && time.Since(cached.fetched) < 10*time.Minute {
		repoCacheMu.Unlock()
		return cached.details, nil
	}
	repoCacheMu.Unlock()

	files, err := ListRepoGgufFiles(cleanRepo)
	if err != nil {
		return HfRepoDetails{}, err
	}

	details := HfRepoDetails{
		ID:     cleanRepo,
		Author: parts[0],
		Files:  files,
	}

	client := &http.Client{Timeout: 10 * time.Second}
	metaUrl := fmt.Sprintf("https://huggingface.co/api/models/%s/%s", url.PathEscape(parts[0]), url.PathEscape(parts[1]))
	if req, err := http.NewRequest("GET", metaUrl, nil); err == nil {
		req.Header.Set("User-Agent", "LlamaMesh/1.0")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 {
				var meta struct {
					Downloads    int64    `json:"downloads"`
					Likes        int64    `json:"likes"`
					PipelineTag  string   `json:"pipeline_tag"`
					LastModified string   `json:"lastModified"`
					Tags         []string `json:"tags"`
					Gguf         struct {
						Architecture string `json:"architecture"`
					} `json:"gguf"`
				}
				if json.NewDecoder(resp.Body).Decode(&meta) == nil {
					details.Downloads = meta.Downloads
					details.Likes = meta.Likes
					details.PipelineTag = meta.PipelineTag
					details.LastModified = meta.LastModified
					details.Architecture = meta.Gguf.Architecture
					details.Capabilities = InferCapabilities(cleanRepo, meta.Tags, meta.PipelineTag, "")
				}
			}
		}
	}

	readmeUrl := fmt.Sprintf("https://huggingface.co/%s/%s/raw/main/README.md", url.PathEscape(parts[0]), url.PathEscape(parts[1]))
	if req, err := http.NewRequest("GET", readmeUrl, nil); err == nil {
		req.Header.Set("User-Agent", "LlamaMesh/1.0")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 12*1024))
				cleanMd := StripYamlFrontmatter(string(raw))
				if len(cleanMd) > 6000 {
					cleanMd = cleanMd[:6000] + "\n\n... (truncated)"
				}
				details.Readme = cleanMd
				if len(details.Capabilities) == 0 {
					details.Capabilities = InferCapabilities(cleanRepo, nil, details.PipelineTag, cleanMd)
				}
			}
		}
	}

	repoCacheMu.Lock()
	repoCache[strings.ToLower(cleanRepo)] = cachedRepoDetails{details: details, fetched: time.Now()}
	repoCacheMu.Unlock()
	return details, nil
}

// IsAuxiliaryGguf reports whether a GGUF file path represents an auxiliary/sidecar weight
// (mmproj vision projector, dflash/mtp speculative draft heads, imatrix, etc.) rather than
// the primary runnable LLM weights.
func IsAuxiliaryGguf(relPath string) bool {
	low := strings.ToLower(strings.TrimSpace(relPath))
	base := strings.ToLower(filepath.Base(low))
	return strings.Contains(low, "mmproj") ||
		strings.Contains(low, "dflash") ||
		strings.Contains(low, "-mtp") ||
		strings.Contains(low, "_mtp") ||
		strings.Contains(low, "mtp-") ||
		strings.Contains(low, "mtp_") ||
		strings.HasPrefix(base, "mtp") ||
		strings.Contains(low, "draft") ||
		strings.Contains(low, "imatrix") ||
		strings.Contains(low, "projector")
}

func ListRepoGgufFiles(repoID string) ([]HfGgufFile, error) {
	cleanRepo := strings.TrimSpace(repoID)
	cleanRepo = strings.TrimPrefix(cleanRepo, "https://huggingface.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "http://huggingface.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "https://hf.co/")
	cleanRepo = strings.TrimPrefix(cleanRepo, "hf.co/")
	cleanRepo = strings.Trim(cleanRepo, "/")
	parts := strings.Split(cleanRepo, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid Hugging Face repo %q (expected owner/repo)", repoID)
	}
	cleanRepo = parts[0] + "/" + parts[1]

	apiUrl := fmt.Sprintf("https://huggingface.co/api/models/%s/%s?blobs=true", url.PathEscape(parts[0]), url.PathEscape(parts[1]))
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest("GET", apiUrl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LlamaMesh/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not inspect Hugging Face repo %s: %w", cleanRepo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Hugging Face repo %s returned HTTP %d", cleanRepo, resp.StatusCode)
	}
	var payload struct {
		Siblings []struct {
			RFilename string `json:"rfilename"`
			Size      int64  `json:"size"`
			LFS       struct {
				Size int64 `json:"size"`
			} `json:"lfs"`
		} `json:"siblings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	var files []HfGgufFile
	type splitGroup struct {
		prefix   string
		baseName string
		quant    string
		totalSz  int64
		urls     []string
		firstRel string
		isAux    bool
	}
	splitGroups := map[string]*splitGroup{}
	var splitOrder []string

	for _, sib := range payload.Siblings {
		if !strings.HasSuffix(strings.ToLower(sib.RFilename), ".gguf") {
			continue
		}
		sz := sib.Size
		if sz <= 0 && sib.LFS.Size > 0 {
			sz = sib.LFS.Size
		}
		base := filepath.Base(sib.RFilename)
		quant := "GGUF"
		if m := hfQuantRe.FindStringSubmatch(base); len(m) >= 2 {
			quant = strings.ToUpper(m[1])
		} else if m := hfQuantRe.FindStringSubmatch(sib.RFilename); len(m) >= 2 {
			quant = strings.ToUpper(m[1])
		}
		var segs []string
		for _, seg := range strings.Split(sib.RFilename, "/") {
			segs = append(segs, url.PathEscape(seg))
		}
		dlUrl := fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s", cleanRepo, strings.Join(segs, "/"))
		lowPath := strings.ToLower(sib.RFilename)
		aux := IsAuxiliaryGguf(lowPath)

		if hfSplitRe.MatchString(base) {
			prefix := strings.ToLower(hfSplitRe.ReplaceAllString(sib.RFilename, ""))
			g, ok := splitGroups[prefix]
			if !ok {
				cleanBase := hfSplitRe.ReplaceAllString(base, "") + ".gguf"
				g = &splitGroup{
					prefix:   prefix,
					baseName: cleanBase,
					quant:    quant,
					firstRel: sib.RFilename,
					isAux:    aux,
				}
				splitGroups[prefix] = g
				splitOrder = append(splitOrder, prefix)
			}
			g.totalSz += sz
			g.urls = append(g.urls, dlUrl)
			continue
		}

		szMb := sz / (1024 * 1024)
		estTotal := szMb + int64(float64(szMb)*0.12) + 650
		files = append(files, HfGgufFile{
			RepoID:       cleanRepo,
			RFilename:    sib.RFilename,
			FileName:     base,
			Quantization: quant,
			SizeBytes:    sz,
			SizeMb:       szMb,
			SizeGb:       math.Round((float64(sz)/(1024*1024*1024))*100) / 100,
			EstimatedMb:  estTotal,
			DownloadURL:  dlUrl,
			IsMmproj:     strings.Contains(lowPath, "mmproj"),
			IsAuxiliary:  aux,
			IsSplitPart:  false,
			PartCount:    1,
		})
	}

	for _, key := range splitOrder {
		g := splitGroups[key]
		sort.Strings(g.urls)
		szMb := g.totalSz / (1024 * 1024)
		estTotal := szMb + int64(float64(szMb)*0.12) + 650
		files = append(files, HfGgufFile{
			RepoID:       cleanRepo,
			RFilename:    g.firstRel,
			FileName:     fmt.Sprintf("%s (%d parts)", g.baseName, len(g.urls)),
			Quantization: g.quant,
			SizeBytes:    g.totalSz,
			SizeMb:       szMb,
			SizeGb:       math.Round((float64(g.totalSz)/(1024*1024*1024))*100) / 100,
			EstimatedMb:  estTotal,
			DownloadURL:  g.urls[0],
			IsMmproj:     strings.Contains(strings.ToLower(g.baseName), "mmproj"),
			IsAuxiliary:  g.isAux,
			IsSplitPart:  false,
			PartCount:    len(g.urls),
			SplitURLs:    g.urls,
		})
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].IsAuxiliary != files[j].IsAuxiliary {
			return !files[i].IsAuxiliary
		}
		if files[i].SizeBytes != files[j].SizeBytes {
			return files[i].SizeBytes < files[j].SizeBytes
		}
		return strings.ToLower(files[i].FileName) < strings.ToLower(files[j].FileName)
	})
	return files, nil
}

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
		if strings.HasSuffix(strings.ToLower(strings.Split(clean, "?")[0]), ".gguf") {
			base := filepath.Base(strings.Split(clean, "?")[0])
			return clean, base, nil
		}
		// Allow pasting a Hugging Face repo URL like https://huggingface.co/owner/repo
		clean = strings.TrimPrefix(clean, "https://huggingface.co/")
		clean = strings.TrimPrefix(clean, "http://huggingface.co/")
		clean = strings.TrimPrefix(clean, "https://hf.co/")
	}

	// Support shorthand owner/repo or owner/repo:Q4_K_M (like Ollama / hf.co/owner/repo:quant)
	clean = strings.TrimPrefix(clean, "hf.co/")
	if strings.Contains(clean, "/") && !strings.Contains(clean, " ") {
		repoPart := clean
		wantQuant := ""
		if idx := strings.Index(clean, ":"); idx > 0 {
			repoPart = clean[:idx]
			wantQuant = strings.ToUpper(strings.TrimSpace(clean[idx+1:]))
		}
		files, err := ListRepoGgufFiles(repoPart)
		if err != nil {
			return "", "", err
		}
		var usable []HfGgufFile
		for _, f := range files {
			if !f.IsMmproj && !f.IsSplitPart {
				usable = append(usable, f)
			}
		}
		if len(usable) == 0 {
			return "", "", fmt.Errorf("no single-file .gguf weights found in %s", repoPart)
		}
		if wantQuant != "" {
			for _, f := range usable {
				if strings.EqualFold(f.Quantization, wantQuant) || strings.Contains(strings.ToUpper(f.FileName), wantQuant) {
					return f.DownloadURL, f.FileName, nil
				}
			}
			return "", "", fmt.Errorf("quantization %q not found in %s (run 'llamamesh files %s' to list files)", wantQuant, repoPart, repoPart)
		}
		prefs := []string{"Q4_K_M", "Q4_K_S", "IQ4_XS", "Q5_K_M", "Q4_0", "Q8_0"}
		for _, p := range prefs {
			for _, f := range usable {
				if strings.EqualFold(f.Quantization, p) {
					return f.DownloadURL, f.FileName, nil
				}
			}
		}
		return usable[0].DownloadURL, usable[0].FileName, nil
	}

	return "", "", fmt.Errorf("unknown target %q (use preset ID, owner/repo[:Q4_K_M], or direct https://.../*.gguf URL)", clean)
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
					onProgress(fmt.Sprintf("Downloading %s (%d / %d MB @ %.1f MB/s)",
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

var (
	extDirsCacheMu sync.Mutex
	extDirsCached  []string
	extDirsCacheTs time.Time
)

// DiscoverExternalModelDirs locates existing zero-copy GGUF folders (LM Studio, Ollama blobs, Downloads, eLlama)
func DiscoverExternalModelDirs() []string {
	extDirsCacheMu.Lock()
	if !extDirsCacheTs.IsZero() && time.Since(extDirsCacheTs) < 60*time.Second {
		cp := make([]string, len(extDirsCached))
		copy(cp, extDirsCached)
		extDirsCacheMu.Unlock()
		return cp
	}
	extDirsCacheMu.Unlock()

	found := discoverExternalModelDirsUncached()
	extDirsCacheMu.Lock()
	extDirsCached = found
	extDirsCacheTs = time.Now()
	extDirsCacheMu.Unlock()
	cp := make([]string, len(found))
	copy(cp, found)
	return cp
}

func discoverExternalModelDirsUncached() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []string{
		filepath.Join(home, ".lmstudio", "models"),
		filepath.Join(home, ".cache", "lm-studio", "models"),
		filepath.Join(home, ".ollama", "models", "blobs"),
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "Documents", "models"),
		`F:\llms`,
		`D:\llms`,
	}
	if ollamaDir := strings.TrimSpace(os.Getenv("OLLAMA_MODELS")); ollamaDir != "" {
		candidates = append(candidates, filepath.Join(ollamaDir, "blobs"))
	}
	var found []string
	seen := map[string]bool{}
	for _, dir := range candidates {
		clean := filepath.Clean(dir)
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		st, err := os.Stat(clean)
		if err != nil || !st.IsDir() {
			continue
		}
		if hasAnyGguf(clean, 3) {
			seen[key] = true
			found = append(found, clean)
		}
	}
	return found
}

func isGgufMagicFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [4]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return false
	}
	return string(hdr[:]) == "GGUF"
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
		if !d.IsDir() {
			low := strings.ToLower(d.Name())
			if strings.HasSuffix(low, ".gguf") || (strings.HasPrefix(low, "sha256-") && isGgufMagicFile(p)) {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
}
