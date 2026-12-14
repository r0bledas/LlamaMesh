package gguf

import (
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

	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

const ggufMagic uint32 = 0x46554747 // "GGUF" LE

var quantRegex = regexp.MustCompile(`(?i)(I?Q[0-9]+_[A-Z0-9_]+|Q[0-9]+_[0-9]|BF16|F16|F32|MXFP4)`)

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
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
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
	f, err := os.Open(path)
	if err != nil {
		return models.GgufModelInfo{}, false
	}
	defer f.Close()

	var magic, ver uint32
	if binary.Read(f, binary.LittleEndian, &magic) != nil || magic != ggufMagic {
		return models.GgufModelInfo{}, false
	}
	if binary.Read(f, binary.LittleEndian, &ver) != nil {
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
	if binary.Read(f, binary.LittleEndian, &tensorCount) != nil ||
		binary.Read(f, binary.LittleEndian, &kvCount) != nil {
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
		key, err := readString(f, 256)
		if err != nil {
			break
		}
		var vtype uint32
		if binary.Read(f, binary.LittleEndian, &vtype) != nil {
			break
		}
		sVal, iVal, isStr, isInt, err := readValue(f, vtype, 0)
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
	m.IsNonChat = m.IsMmproj || IsNonChatModel(m.Architecture, m.FileName)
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
	}

	args := []string{
		"-m", model.FilePath,
		"--host", s.CoordinatorHost,
		"--port", strconv.Itoa(s.CoordinatorPort),
		"-c", strconv.Itoa(maxInt(0, inf.ContextSize)),
		"-t", strconv.Itoa(maxInt(1, inf.Threads)),
		"-b", strconv.Itoa(maxInt(1, inf.BatchSize)),
		"-ub", strconv.Itoa(maxInt(1, inf.UBatchSize)),
	}
	if plan.RpcEndpointsArg != "" {
		args = append(args, "--rpc", plan.RpcEndpointsArg, "-ngl", strconv.Itoa(maxInt(0, inf.GpuLayers)))
		if (len(plan.Allocations) > 1 || strings.TrimSpace(s.CustomTensorSplit) != "") && plan.TensorSplitArg != "" {
			args = append(args, "-ts", plan.TensorSplitArg)
		}
	} else if inf.GpuLayers > 0 {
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
	return plan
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

func readString(r io.ReadSeeker, maxKeep int) (string, error) {
	var length uint64
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return "", err
	}
	if length > 16*1024*1024 {
		return "", fmt.Errorf("oversized string")
	}
	n := int(length)
	if n <= maxKeep {
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return string(buf), nil
	}
	buf := make([]byte, maxKeep)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	if _, err := r.Seek(int64(n-maxKeep), io.SeekCurrent); err != nil {
		return "", err
	}
	return string(buf), nil
}

func readValue(r io.ReadSeeker, vtype uint32, depth int) (string, int, bool, bool, error) {
	if depth > 3 {
		return "", 0, false, false, fmt.Errorf("array depth")
	}
	switch vtype {
	case 0, 1, 7:
		var b [1]byte
		_, err := io.ReadFull(r, b[:])
		return "", int(b[0]), false, true, err
	case 2:
		var v uint16
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", int(v), false, true, err
	case 3:
		var v int16
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", int(v), false, true, err
	case 4:
		var v uint32
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", int(v), false, true, err
	case 5:
		var v int32
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", int(v), false, true, err
	case 6:
		var v uint32
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", 0, false, false, err
	case 8:
		s, err := readString(r, 256)
		return s, 0, true, false, err
	case 9:
		var elemType uint32
		var count uint64
		if err := binary.Read(r, binary.LittleEndian, &elemType); err != nil {
			return "", 0, false, false, err
		}
		if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
			return "", 0, false, false, err
		}
		if count > 2_000_000 {
			return "", 0, false, false, fmt.Errorf("array too large")
		}
		fixed := fixedElemSize(elemType)
		if fixed > 0 {
			_, err := r.Seek(int64(count)*int64(fixed), io.SeekCurrent)
			return "", 0, false, false, err
		}
		for i := uint64(0); i < count; i++ {
			if _, _, _, _, err := readValue(r, elemType, depth+1); err != nil {
				return "", 0, false, false, err
			}
		}
		return "", 0, false, false, nil
	case 10, 11, 12:
		var v uint64
		err := binary.Read(r, binary.LittleEndian, &v)
		return "", int(v), false, vtype != 12, err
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
