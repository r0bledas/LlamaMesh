package gguf

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

const ggufMagic uint32 = 0x46554747 // "GGUF" LE

var (
	quantRegex     = regexp.MustCompile(`(?i)(I?Q[0-9]+_[A-Z0-9_]+|Q[0-9]+_[0-9]|BF16|F16|F32|MXFP4)`)
	inspectCacheMu sync.RWMutex
	inspectCache   = map[string]cachedGgufInfo{}
)

type cachedGgufInfo struct {
	size    int64
	modUnix int64
	info    models.GgufModelInfo
}

func InvalidateInspectCache() {
	inspectCacheMu.Lock()
	inspectCache = map[string]cachedGgufInfo{}
	inspectCacheMu.Unlock()
}

func ScanDirectory(dir string, includeMmproj bool) []models.GgufModelInfo {
	return ScanDirectories([]string{dir}, includeMmproj)
}

func ScanDirectories(dirs []string, includeMmproj bool) []models.GgufModelInfo {
	var list []models.GgufModelInfo
	seen := map[string]bool{}
	for _, dir := range dirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			lowName := strings.ToLower(d.Name())
			isOllamaBlob := strings.HasPrefix(lowName, "sha256-") && strings.EqualFold(filepath.Base(filepath.Dir(path)), "blobs")
			if !strings.HasSuffix(lowName, ".gguf") && !isOllamaBlob {
				return nil
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				abs = path
			}
			key := strings.ToLower(abs)
			if seen[key] {
				return nil
			}
			info, ok := InspectFile(abs)
			if !ok {
				return nil
			}
			seen[key] = true
			if !includeMmproj && info.IsMmproj {
				return nil
			}
			list = append(list, info)
			return nil
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsNonChat != list[j].IsNonChat {
			return !list[i].IsNonChat
		}
		if list[i].SizeBytes != list[j].SizeBytes {
			return list[i].SizeBytes < list[j].SizeBytes
		}
		return strings.ToLower(list[i].FileName) < strings.ToLower(list[j].FileName)
	})
	return list
}

func IsNonChatModel(arch string, fileName string) bool {
	a := strings.ToLower(strings.TrimSpace(arch))
	n := strings.ToLower(strings.TrimSpace(fileName))
	nonChatArchs := []string{
		"bert", "nomic-bert", "jina-bert", "xlm-roberta", "roberta",
		"clip", "whisper", "flux", "sd", "sdxl", "sd3", "qwen_image",
	}
	for _, bad := range nonChatArchs {
		if a == bad || strings.HasPrefix(a, bad+"-") || strings.HasPrefix(a, bad+"_") || strings.HasPrefix(a, "qwen_image") {
			return true
		}
	}
	nonChatNames := []string{
		"mmproj", "bge-", "embed", "rerank", "minilm", "e5-", "whisper", "qwen-image", "flux-",
	}
	for _, kw := range nonChatNames {
		if strings.Contains(n, kw) {
			return true
		}
	}
	return false
}

func PickDefaultChatModel(list []models.GgufModelInfo) *models.GgufModelInfo {
	for i := range list {
		if !list[i].IsNonChat && !list[i].IsMmproj {
			return &list[i]
		}
	}
	if len(list) > 0 {
		return &list[0]
	}
	return nil
}

func ExportCatalog(list []models.GgufModelInfo, format string) string {
	switch strings.ToLower(format) {
	case "csv":
		var sb strings.Builder
		sb.WriteString("filename,size_gb,quantization,architecture,layers,context_length,path\n")
		for _, m := range list {
			sb.WriteString(fmt.Sprintf("%q,%.2f,%s,%s,%d,%d,%q\n",
				m.FileName, m.SizeGb, m.Quantization, m.Architecture, m.BlockCount, m.ContextLength, m.FilePath))
		}
		return sb.String()
	case "md", "markdown":
		var sb strings.Builder
		sb.WriteString("| File | Size (GB) | Quant | Arch | Layers | Context |\n|---|---:|---|---|---:|---:|\n")
		for _, m := range list {
			sb.WriteString(fmt.Sprintf("| %s | %.2f | %s | %s | %d | %d |\n",
				m.FileName, m.SizeGb, m.Quantization, m.Architecture, m.BlockCount, m.ContextLength))
		}
		return sb.String()
	default:
		var sb strings.Builder
		for i, m := range list {
			sb.WriteString(fmt.Sprintf("%d. %s (%.2f GB | %s | %s | %d layers | ctx %d) -> %s\n",
				i+1, m.FileName, m.SizeGb, m.Quantization, m.Architecture, m.BlockCount, m.ContextLength, m.FilePath))
		}
		return sb.String()
	}
}

func InspectFile(path string) (models.GgufModelInfo, bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() < 24 {
		return models.GgufModelInfo{}, false
	}
	cacheKey := strings.ToLower(filepath.Clean(path))
	modUnix := st.ModTime().UnixNano()
	inspectCacheMu.RLock()
	if c, ok := inspectCache[cacheKey]; ok && c.size == st.Size() && c.modUnix == modUnix {
		inspectCacheMu.RUnlock()
		return c.info, true
	}
	inspectCacheMu.RUnlock()

	f, err := os.Open(path)
	if err != nil {
		return models.GgufModelInfo{}, false
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64*1024)

	var magic, ver uint32
	if binary.Read(br, binary.LittleEndian, &magic) != nil || magic != ggufMagic {
		return models.GgufModelInfo{}, false
	}
	if binary.Read(br, binary.LittleEndian, &ver) != nil {
		return models.GgufModelInfo{}, false
	}

	name := filepath.Base(path)
	sizeBytes := st.Size()
	sizeMb := sizeBytes / (1024 * 1024)
	if sizeMb < 1 {
		sizeMb = 1
	}
	m := models.GgufModelInfo{
		FilePath:        path,
		FileName:        name,
		SizeBytes:       sizeBytes,
		SizeMb:          sizeMb,
		SizeGb:          math.Round((float64(sizeBytes)/(1024*1024*1024))*100) / 100,
		GgufVersion:     ver,
		Architecture:    "llama",
		ModelName:       strings.TrimSuffix(name, filepath.Ext(name)),
		Quantization:    GuessQuant(name),
		BlockCount:      32,
		ContextLength:   8192,
		EmbeddingLength: 4096,
		IsMmproj:        strings.Contains(strings.ToLower(name), "mmproj"),
	}
	if ver < 2 || ver > 3 {
		return m, true
	}

	var tensorCount, kvCount uint64
	if binary.Read(br, binary.LittleEndian, &tensorCount) != nil ||
		binary.Read(br, binary.LittleEndian, &kvCount) != nil {
		return m, true
	}
	m.TensorCount = tensorCount

	maxKv := kvCount
	if maxKv > 96 {
		maxKv = 96
	}
	kvStr := map[string]string{}
	kvInt := map[string]int{}

	for i := uint64(0); i < maxKv; i++ {
		key, err := readString(br, 256)
		if err != nil {
			break
		}
		var vtype uint32
		if binary.Read(br, binary.LittleEndian, &vtype) != nil {
			break
		}
		// Skip huge tokenizer vocab arrays once architecture metadata has already been read
		if vtype == 9 && strings.HasPrefix(key, "tokenizer.") && kvStr["general.architecture"] != "" {
			if _, ok := kvInt[kvStr["general.architecture"]+".block_count"]; ok {
				break
			}
		}
		sVal, iVal, isStr, isInt, err := readValue(br, vtype, 0)
		if err != nil {
			break
		}
		if isStr {
			kvStr[key] = sVal
		} else if isInt {
			kvInt[key] = iVal
		}
	}

	if arch, ok := kvStr["general.architecture"]; ok && arch != "" {
		m.Architecture = arch
		if strings.EqualFold(arch, "clip") {
			m.IsMmproj = true
		}
	}
	if gname, ok := kvStr["general.name"]; ok && gname != "" {
		m.ModelName = gname
		if strings.HasPrefix(strings.ToLower(m.FileName), "sha256-") {
			m.FileName = gname + " (ollama blob)"
		}
	}
	pfx := m.Architecture
	if bc, ok := kvInt[pfx+".block_count"]; ok && bc > 0 {
		m.BlockCount = bc
	}
	if cl, ok := kvInt[pfx+".context_length"]; ok && cl > 0 {
		m.ContextLength = cl
	}
	if el, ok := kvInt[pfx+".embedding_length"]; ok && el > 0 {
		m.EmbeddingLength = el
	}
	if ec, ok := kvInt[pfx+".expert_count"]; ok && ec > 0 {
		m.ExpertCount = ec
	}
	if eu, ok := kvInt[pfx+".expert_used_count"]; ok && eu > 0 {
		m.ExpertUsedCount = eu
	}
	m.IsNonChat = m.IsMmproj || IsNonChatModel(m.Architecture, m.FileName)
	inspectCacheMu.Lock()
	inspectCache[cacheKey] = cachedGgufInfo{size: st.Size(), modUnix: modUnix, info: m}
	inspectCacheMu.Unlock()
	return m, true
}

func GuessQuant(fileName string) string {
	m := quantRegex.FindStringSubmatch(fileName)
	if len(m) >= 2 {
		return strings.ToUpper(m[1])
	}
	return "GGUF"
}

func BuildPlan(
	model *models.GgufModelInfo,
	s *models.ClusterSettings,
	local models.NodeTelemetry,
	workers []models.NodeTelemetry,
	llamaServerExe string,
) models.ClusterFitPlan {
	plan := models.ClusterFitPlan{
		Allocations: []models.NodeAllocationSlice{},
		Warnings:    []string{},
		Suggestions: []string{},
		CliArgs:     []string{},
	}
	inf := s.Inference
	coordMb := local.SafeRpcMemoryMb
	if !s.IncludeCoordinatorCompute && coordMb > 1024 {
		coordMb = 1024
	}
	plan.CoordinatorAvailableMb = coordMb

	var active []models.NodeTelemetry
	for _, w := range workers {
		if w.RpcRunning || w.RpcPortReachable || w.IsRawRpcOnly {
			active = append(active, w)
			plan.WorkersPooledMb += max64(256, w.SafeRpcMemoryMb)
		}
	}
	plan.TotalClusterMb = plan.CoordinatorAvailableMb + plan.WorkersPooledMb

	if model == nil {
		plan.Fits = true
		plan.Warnings = append(plan.Warnings, "Select or place a .gguf model in your models directory.")
		return plan
	}

	plan.WeightsMb = model.SizeMb
	plan.KvCacheMb = EstimateKvCacheMb(*model, inf.ContextSize, inf.KvCacheTypeK, inf.KvCacheTypeV)
	overhead := int64(float64(plan.WeightsMb)*0.08) + 384
	if overhead > 2048 {
		overhead = 2048
	}
	plan.ComputeOverheadMb = overhead
	plan.RequiredTotalMb = plan.WeightsMb + plan.KvCacheMb + plan.ComputeOverheadMb
	plan.Fits = plan.TotalClusterMb >= plan.RequiredTotalMb
	plan.IsMoE = model.ExpertCount > 1 && model.ExpertUsedCount > 0
	plan.FitLevel, plan.MemUtilizationPct = ClassifyPoolFit(plan.RequiredTotalMb, plan.TotalClusterMb)

	mode := strings.ToLower(strings.TrimSpace(s.RoutingMode))
	if mode == "" {
		mode = "smart"
	}
	fitsLocally := plan.RequiredTotalMb <= int64(float64(coordMb)*0.88)
	useMesh := len(active) > 0 && mode != "local-only"
	if mode == "smart" && fitsLocally && len(active) > 0 {
		useMesh = false
		plan.RoutingUsed = "local-smart"
		plan.Suggestions = append(plan.Suggestions,
			"SMART ROUTING: Model fits comfortably on Coordinator alone -- skipping network RPC for 3-5x faster tok/s (pass --mesh or switch Routing Mode to Force Mesh to test distributed splitting).")
	} else if useMesh {
		plan.RoutingUsed = "distributed-mesh"
	} else {
		plan.RoutingUsed = "local-only"
	}

	if useMesh {
		for _, w := range active {
			host := w.PrimaryIP
			if host == "" {
				host = w.TailscaleIP
			}
			if w.LatencyMs > 25.0 {
				plan.Warnings = append(plan.Warnings,
					fmt.Sprintf("High RPC link latency to %s (%.1f ms) -- Wi-Fi or relayed Tailscale can bottleneck token speed; prefer Ethernet if available.", w.NodeName, w.LatencyMs))
			}
			plan.Allocations = append(plan.Allocations, models.NodeAllocationSlice{
				Name:          w.NodeName,
				Endpoint:      fmt.Sprintf("%s:%d", host, w.RpcPort),
				ContributedMb: max64(256, w.SafeRpcMemoryMb),
			})
		}
	}
	if s.IncludeCoordinatorCompute || len(plan.Allocations) == 0 || !useMesh {
		plan.Allocations = append(plan.Allocations, models.NodeAllocationSlice{
			Name:          local.NodeName + " (Coordinator)",
			Endpoint:      "local",
			ContributedMb: max64(256, coordMb),
		})
	}

	var sumMb int64
	for _, a := range plan.Allocations {
		sumMb += a.ContributedMb
	}
	if sumMb < 1 {
		sumMb = 1
	}
	var splitParts []string
	for i := range plan.Allocations {
		plan.Allocations[i].SplitPercent = math.Round((float64(plan.Allocations[i].ContributedMb)*1000.0)/float64(sumMb)) / 10.0
		w := math.Max(1.0, math.Round((float64(plan.Allocations[i].ContributedMb)/256.0)*10.0)/10.0)
		splitParts = append(splitParts, strconv.FormatFloat(w, 'f', -1, 64))
	}

	if useMesh {
		var eps []string
		for _, w := range active {
			host := w.PrimaryIP
			if host == "" {
				host = w.TailscaleIP
			}
			eps = append(eps, fmt.Sprintf("%s:%d", host, w.RpcPort))
		}
		plan.RpcEndpointsArg = strings.Join(eps, ",")
		plan.TensorSplitArg = strings.Join(splitParts, ",")
	}
	if strings.TrimSpace(s.CustomTensorSplit) != "" {
		plan.TensorSplitArg = strings.TrimSpace(s.CustomTensorSplit)
		// Reflect custom -ts weights directly in Allocation SplitPercent so sliders & topology bars never snap back!
		rawParts := strings.Split(plan.TensorSplitArg, ",")
		if len(rawParts) == len(plan.Allocations) {
			var vals []float64
			var tot float64
			valid := true
			for _, rp := range rawParts {
				v, err := strconv.ParseFloat(strings.TrimSpace(rp), 64)
				if err != nil || v < 0 {
					valid = false
					break
				}
				vals = append(vals, v)
				tot += v
			}
			if valid && tot > 0 {
				for i := range plan.Allocations {
					plan.Allocations[i].SplitPercent = math.Round((vals[i]*1000.0)/tot) / 10.0
				}
			}
		}
	}

	port := s.CoordinatorPort
	if port <= 0 {
		port = 8080
	}
	if local.CoordinatorRunning && local.CoordinatorPort > 0 {
		// Coordinator is already active on local.CoordinatorPort — keep it stable and do not probe/shift!
		port = local.CoordinatorPort
	} else if !sysinfo.IsTcpPortFree(port) {
		if nextPort := sysinfo.FindNextFreeTcpPort(port+1, 25); nextPort != port {
			port = nextPort
		}
	}
	plan.ResolvedPort = port

	args := []string{
		"-m", model.FilePath,
		"--host", s.CoordinatorHost,
		"--port", strconv.Itoa(port),
		"-c", strconv.Itoa(maxInt(0, inf.ContextSize)),
		"-t", strconv.Itoa(maxInt(1, inf.Threads)),
		"-b", strconv.Itoa(maxInt(1, inf.BatchSize)),
		"-ub", strconv.Itoa(maxInt(1, inf.UBatchSize)),
	}
	hasLocalGpu := local.GpuSummary != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(local.GpuSummary)), "cpu")
	if plan.RpcEndpointsArg != "" {
		if hasLocalGpu {
			// Coordinator has a local GPU (Metal/CUDA/Vulkan): llama.cpp treats local GPU + all RPC endpoints
			// as offload devices, so -ngl 999 + -ts splits directly across all nodes.
			args = append(args, "--rpc", plan.RpcEndpointsArg, "-ngl", strconv.Itoa(maxInt(0, inf.GpuLayers)))
			if (len(plan.Allocations) > 1 || strings.TrimSpace(s.CustomTensorSplit) != "") && plan.TensorSplitArg != "" {
				args = append(args, "-ts", plan.TensorSplitArg)
			}
		} else {
			// CPU-only Coordinator: llama.cpp's -ts ONLY splits across offload (RPC/GPU) devices and ignores
			// the local CPU. Translate the slider/allocation percentages into an exact -ngl layer count so
			// remote RPC workers run their exact % of layers and the local CPU runs the remaining layers!
			var remotePct float64
			var remoteTsParts []string
			hasLocalSlice := false
			for _, a := range plan.Allocations {
				if a.Endpoint == "local" {
					hasLocalSlice = true
					continue
				}
				remotePct += a.SplitPercent
				remoteTsParts = append(remoteTsParts, strconv.FormatFloat(math.Max(1.0, math.Round(a.SplitPercent*10.0)/10.0), 'f', -1, 64))
			}

			resolvedNgl := maxInt(0, inf.GpuLayers)
			if hasLocalSlice && remotePct < 99.5 {
				totalLayers := model.BlockCount
				if totalLayers <= 0 {
					totalLayers = 32
				}
				// Offload remotePct% of transformer blocks to RPC; keep the rest on Coordinator CPU.
				targetNgl := int(math.Round((float64(totalLayers) * remotePct) / 100.0))
				if remotePct > 0 && targetNgl < 1 {
					targetNgl = 1
				}
				if targetNgl >= totalLayers {
					targetNgl = totalLayers - 1
				}
				if targetNgl < 0 {
					targetNgl = 0
				}
				// Respect an explicit user -ngl cap if lower than totalLayers
				if inf.GpuLayers > 0 && inf.GpuLayers < totalLayers && inf.GpuLayers < targetNgl {
					targetNgl = inf.GpuLayers
				}
				resolvedNgl = targetNgl
			}

			args = append(args, "--rpc", plan.RpcEndpointsArg, "-ngl", strconv.Itoa(resolvedNgl))
			// Only pass -ts when there are 2+ remote RPC devices so llama.cpp distributes the offloaded layers across them.
			if len(remoteTsParts) > 1 {
				args = append(args, "-ts", strings.Join(remoteTsParts, ","))
			}
		}
	} else if inf.GpuLayers > 0 && hasLocalGpu {
		args = append(args, "-ngl", strconv.Itoa(inf.GpuLayers))
		if strings.TrimSpace(s.CustomTensorSplit) != "" {
			args = append(args, "-ts", strings.TrimSpace(s.CustomTensorSplit))
		}
	}
	if !strings.EqualFold(inf.KvCacheTypeK, "f16") && strings.TrimSpace(inf.KvCacheTypeK) != "" {
		args = append(args, "-ctk", strings.TrimSpace(inf.KvCacheTypeK))
	}
	if !strings.EqualFold(inf.KvCacheTypeV, "f16") && strings.TrimSpace(inf.KvCacheTypeV) != "" {
		args = append(args, "-ctv", strings.TrimSpace(inf.KvCacheTypeV))
	}
	if fa := strings.TrimSpace(inf.FlashAttention); fa != "" && !strings.EqualFold(fa, "auto") {
		args = append(args, "-fa", fa)
	}
	if inf.Mlock {
		args = append(args, "--mlock")
	}
	if inf.NoMmap {
		args = append(args, "--no-mmap")
	}
	if extra := sysinfo.SplitCliArgs(s.ExtraServerArgs); len(extra) > 0 {
		args = append(args, extra...)
	}

	plan.CliArgs = args
	quoted := []string{quoteArg(llamaServerExe)}
	for _, a := range args {
		quoted = append(quoted, quoteArg(a))
	}
	plan.ResolvedCommandLine = strings.Join(quoted, " ")

	if !plan.Fits {
		deficit := plan.RequiredTotalMb - plan.TotalClusterMb
		plan.Warnings = append(plan.Warnings,
			fmt.Sprintf("Cluster memory is short by %d MB (%d MB needed vs %d MB safe pool).", deficit, plan.RequiredTotalMb, plan.TotalClusterMb))
		if strings.EqualFold(inf.KvCacheTypeK, "f16") || strings.EqualFold(inf.KvCacheTypeV, "f16") {
			plan.Suggestions = append(plan.Suggestions, "Switch KV Cache quantization (-ctk/-ctv) from f16 to q8_0 or q4_0 to reduce context RAM by 50-70%.")
		}
		if inf.ContextSize > 4096 {
			plan.Suggestions = append(plan.Suggestions, fmt.Sprintf("Lower Context Size from %d to 4096.", inf.ContextSize))
		}
		plan.Suggestions = append(plan.Suggestions, "Run 'llamamesh join' on one more laptop on your LAN/Tailscale to pool extra RAM.")
	}

	plan.EstimatedTps = EstimateTokensPerSec(model, local, active, useMesh)
	plan.FitScore = ComputeFitScore(plan.FitLevel, plan.MemUtilizationPct, plan.EstimatedTps, model.Quantization)
	return plan
}

// ClassifyPoolFit returns an llmfit-inspired fit tier and pool utilization percentage.
func ClassifyPoolFit(requiredMb, poolMb int64) (string, float64) {
	if poolMb <= 0 {
		return "TOO TIGHT", 999.0
	}
	pct := math.Round((float64(requiredMb)*1000.0)/float64(poolMb)) / 10.0
	switch {
	case pct <= 60.0:
		return "PERFECT", pct
	case pct <= 85.0:
		return "GOOD", pct
	case pct <= 100.0:
		return "MARGINAL", pct
	default:
		return "TOO TIGHT", pct
	}
}

// EstimateTokensPerSec computes a lightweight bandwidth-roofline tok/s estimate
// inspired by llmfit, accounting for MoE active expert ratio and RPC overhead.
func EstimateTokensPerSec(model *models.GgufModelInfo, local models.NodeTelemetry, activeWorkers []models.NodeTelemetry, useMesh bool) float64 {
	if model == nil || model.SizeMb <= 0 {
		return 0
	}
	activeSizeGb := float64(model.SizeMb) / 1024.0
	if model.ExpertCount > 1 && model.ExpertUsedCount > 0 && model.ExpertUsedCount < model.ExpertCount {
		// Approximate active weights per token: shared embeddings/attn (~15%) + active expert fraction.
		activeFrac := 0.15 + 0.85*(float64(model.ExpertUsedCount)/float64(model.ExpertCount))
		if activeFrac > 1.0 {
			activeFrac = 1.0
		}
		activeSizeGb *= activeFrac
	}
	if activeSizeGb < 0.05 {
		activeSizeGb = 0.05
	}

	// Conservative effective memory bandwidth in GB/s (DDR/iGPU vs discrete GPU).
	bwGbps := 22.0
	gpuLower := strings.ToLower(local.GpuSummary)
	switch {
	case strings.Contains(gpuLower, "rtx 4090"), strings.Contains(gpuLower, "rtx 5090"):
		bwGbps = 800.0
	case strings.Contains(gpuLower, "rtx 3090"), strings.Contains(gpuLower, "rtx 4080"), strings.Contains(gpuLower, "apple m3 max"), strings.Contains(gpuLower, "apple m4 max"):
		bwGbps = 450.0
	case strings.Contains(gpuLower, "rtx"), strings.Contains(gpuLower, "radeon rx"), strings.Contains(gpuLower, "apple m"):
		bwGbps = 180.0
	case strings.Contains(gpuLower, "gtx"), strings.Contains(gpuLower, "arc"):
		bwGbps = 110.0
	}

	efficiency := 0.55
	modeFactor := 0.55 // CPU / mixed default
	if bwGbps >= 100.0 {
		modeFactor = 0.90
	}
	if useMesh && len(activeWorkers) > 0 {
		// Network RPC serialization penalty across nodes.
		modeFactor *= 0.45
	}

	tps := (bwGbps / activeSizeGb) * efficiency * modeFactor
	if tps > 250.0 {
		tps = 250.0
	}
	return math.Round(tps*10.0) / 10.0
}

// ComputeFitScore produces a 0-100 composite score from fit tier, speed, and quant quality.
func ComputeFitScore(fitLevel string, memPct float64, estTps float64, quant string) int {
	if fitLevel == "TOO TIGHT" {
		return 0
	}
	fitPts := 65.0
	switch fitLevel {
	case "PERFECT":
		fitPts = 95.0
	case "GOOD":
		fitPts = 80.0
	case "MARGINAL":
		fitPts = 55.0
	}
	speedPts := math.Min(100.0, (estTps/25.0)*100.0)
	quantPts := 75.0
	q := strings.ToUpper(quant)
	switch {
	case strings.Contains(q, "F16"), strings.Contains(q, "BF16"), strings.Contains(q, "Q8"):
		quantPts = 100.0
	case strings.Contains(q, "Q6"), strings.Contains(q, "Q5"):
		quantPts = 90.0
	case strings.Contains(q, "Q4"):
		quantPts = 82.0
	case strings.Contains(q, "Q3"):
		quantPts = 65.0
	case strings.Contains(q, "Q2"), strings.Contains(q, "IQ2"), strings.Contains(q, "IQ1"):
		quantPts = 45.0
	}
	score := int(math.Round(0.40*fitPts + 0.35*speedPts + 0.25*quantPts))
	if score < 1 {
		score = 1
	}
	if score > 100 {
		score = 100
	}
	return score
}

func EstimateKvCacheMb(m models.GgufModelInfo, ctx int, ctk, ctv string) int64 {
	bk := kvBytesPerElem(ctk)
	bv := kvBytesPerElem(ctv)
	bytes := float64(m.BlockCount) * float64(m.EmbeddingLength) * float64(ctx) * (bk + bv) * 0.5
	mb := int64(bytes / (1024 * 1024))
	if mb < 64 {
		mb = 64
	}
	return mb
}

func kvBytesPerElem(q string) float64 {
	switch strings.ToLower(q) {
	case "q4_0":
		return 0.5625
	case "q8_0":
		return 1.0625
	default:
		return 2.0
	}
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

func discardN(r *bufio.Reader, n int64) error {
	for n > 0 {
		step := n
		if step > 1<<30 {
			step = 1 << 30
		}
		skipped, err := r.Discard(int(step))
		n -= int64(skipped)
		if err != nil {
			return err
		}
	}
	return nil
}

func readString(r *bufio.Reader, maxKeep int) (string, error) {
	var lenBuf [8]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return "", err
	}
	length := binary.LittleEndian.Uint64(lenBuf[:])
	if length > 16*1024*1024 {
		return "", fmt.Errorf("oversized string")
	}
	n := int(length)
	if n == 0 {
		return "", nil
	}
	if n <= maxKeep {
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return string(buf), nil
	}
	if maxKeep <= 0 {
		return "", discardN(r, int64(n))
	}
	buf := make([]byte, maxKeep)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	if err := discardN(r, int64(n-maxKeep)); err != nil {
		return "", err
	}
	return string(buf), nil
}

func readValue(r *bufio.Reader, vtype uint32, depth int) (string, int, bool, bool, error) {
	if depth > 3 {
		return "", 0, false, false, fmt.Errorf("array depth")
	}
	switch vtype {
	case 0, 1, 7:
		var b [1]byte
		_, err := io.ReadFull(r, b[:])
		return "", int(b[0]), false, true, err
	case 2:
		var b [2]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, false, true, err
		}
		return "", int(binary.LittleEndian.Uint16(b[:])), false, true, nil
	case 3:
		var b [2]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, false, true, err
		}
		return "", int(int16(binary.LittleEndian.Uint16(b[:]))), false, true, nil
	case 4:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, false, true, err
		}
		return "", int(binary.LittleEndian.Uint32(b[:])), false, true, nil
	case 5:
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, false, true, err
		}
		return "", int(int32(binary.LittleEndian.Uint32(b[:]))), false, true, nil
	case 6:
		return "", 0, false, false, discardN(r, 4)
	case 8:
		keep := 256
		if depth > 0 {
			keep = 0
		}
		s, err := readString(r, keep)
		return s, 0, depth == 0, false, err
	case 9:
		var hdr [12]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return "", 0, false, false, err
		}
		elemType := binary.LittleEndian.Uint32(hdr[0:4])
		count := binary.LittleEndian.Uint64(hdr[4:12])
		if count > 2_000_000 {
			return "", 0, false, false, fmt.Errorf("array too large")
		}
		fixed := fixedElemSize(elemType)
		if fixed > 0 {
			return "", 0, false, false, discardN(r, int64(count)*int64(fixed))
		}
		for i := uint64(0); i < count; i++ {
			if _, _, _, _, err := readValue(r, elemType, depth+1); err != nil {
				return "", 0, false, false, err
			}
		}
		return "", 0, false, false, nil
	case 10, 11, 12:
		var b [8]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", 0, false, false, err
		}
		return "", int(binary.LittleEndian.Uint64(b[:])), false, vtype != 12, nil
	default:
		return "", 0, false, false, fmt.Errorf("unknown gguf vtype %d", vtype)
	}
}

func fixedElemSize(t uint32) int {
	switch t {
	case 0, 1, 7:
		return 1
	case 2, 3:
		return 2
	case 4, 5, 6:
		return 4
	case 10, 11, 12:
		return 8
	default:
		return 0
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
