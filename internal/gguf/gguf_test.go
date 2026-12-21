package gguf

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/r0bledas/LlamaMesh/internal/models"
)

func writeSyntheticGguf(t *testing.T, dir, name, arch string, layers uint32, ctx uint32) string {
	t.Helper()
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x46554747)) // GGUF
	_ = binary.Write(&buf, binary.LittleEndian, uint32(3))          // v3
	_ = binary.Write(&buf, binary.LittleEndian, uint64(291))        // tensors
	_ = binary.Write(&buf, binary.LittleEndian, uint64(3))          // 3 KVs

	writeKvStr := func(k, v string) {
		_ = binary.Write(&buf, binary.LittleEndian, uint64(len(k)))
		buf.WriteString(k)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(8)) // string
		_ = binary.Write(&buf, binary.LittleEndian, uint64(len(v)))
		buf.WriteString(v)
	}
	writeKvU32 := func(k string, v uint32) {
		_ = binary.Write(&buf, binary.LittleEndian, uint64(len(k)))
		buf.WriteString(k)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(4)) // uint32
		_ = binary.Write(&buf, binary.LittleEndian, v)
	}

	writeKvStr("general.architecture", arch)
	writeKvU32(arch+".block_count", layers)
	writeKvU32(arch+".context_length", ctx)
	buf.Write(make([]byte, 4096))

	fp := filepath.Join(dir, name)
	if err := os.WriteFile(fp, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestInspectFileAndMmprojFilter(t *testing.T) {
	tmp := t.TempDir()
	mainModel := writeSyntheticGguf(t, tmp, "Qwen2.5-14B-Instruct-Q4_K_M.gguf", "qwen2", 48, 32768)
	_ = writeSyntheticGguf(t, tmp, "mmproj-Qwen2-VL-f16.gguf", "clip", 24, 4096)

	info, ok := InspectFile(mainModel)
	if !ok {
		t.Fatal("expected valid GGUF parse")
	}
	if info.Architecture != "qwen2" || info.BlockCount != 48 || info.ContextLength != 32768 || info.Quantization != "Q4_K_M" {
		t.Fatalf("unexpected parsed metadata: %+v", info)
	}

	scanned := ScanDirectory(tmp, false)
	if len(scanned) != 1 {
		t.Fatalf("expected mmproj to be filtered out, got %d files", len(scanned))
	}
}

func TestSmartVsDistributedMeshPlanning(t *testing.T) {
	s := models.DefaultSettings()
	local := models.NodeTelemetry{NodeName: "MainPC", SafeRpcMemoryMb: 8000}
	workers := []models.NodeTelemetry{
		{NodeName: "Laptop2", PrimaryIP: "192.168.1.25", RpcPort: 50052, SafeRpcMemoryMb: 9000, RpcRunning: true},
	}

	// Small 1.5 GB model should pick local-smart in "smart" mode
	small := &models.GgufModelInfo{FilePath: "small.gguf", SizeMb: 1500, BlockCount: 28, EmbeddingLength: 1536}
	planSmall := BuildPlan(small, &s, local, workers, "llama-server")
	if planSmall.RoutingUsed != "local-smart" || strings.Contains(planSmall.ResolvedCommandLine, "--rpc") {
		t.Fatalf("expected smart local-first routing for small model, got %s (%s)", planSmall.RoutingUsed, planSmall.ResolvedCommandLine)
	}

	// Large 11 GB model exceeds local 8 GB -> automatically engages distributed-mesh across Laptop2 + MainPC!
	large := &models.GgufModelInfo{FilePath: "large14b.gguf", SizeMb: 11000, BlockCount: 48, EmbeddingLength: 5120}
	planLarge := BuildPlan(large, &s, local, workers, "llama-server")
	if !planLarge.Fits || planLarge.RoutingUsed != "distributed-mesh" || !strings.Contains(planLarge.ResolvedCommandLine, "--rpc 192.168.1.25:50052") {
		t.Fatalf("expected distributed-mesh with --rpc for 11 GB model, got fits=%v routing=%s cmd=%s",
			planLarge.Fits, planLarge.RoutingUsed, planLarge.ResolvedCommandLine)
	}
}

func TestNonChatEmbeddingDeprioritized(t *testing.T) {
	tmp := t.TempDir()
	_ = writeSyntheticGguf(t, tmp, "bge-small-en-v1.5-q8_0.gguf", "bert", 12, 512)
	_ = writeSyntheticGguf(t, tmp, "qwen-image-2.1-UC-Q8_0.gguf", "qwen_image21", 28, 4096)
	chatPath := writeSyntheticGguf(t, tmp, "qwen2.5-0.5b-instruct-q4_k_m.gguf", "qwen2", 24, 32768)

	scanned := ScanDirectory(tmp, false)
	if len(scanned) != 3 {
		t.Fatalf("expected 3 models in catalog, got %d", len(scanned))
	}
	picked := PickDefaultChatModel(scanned)
	if picked == nil || picked.FilePath != chatPath {
		t.Fatalf("expected chat model qwen2.5-0.5b to be picked ahead of bert/qwen_image21, got %+v", picked)
	}
	if scanned[0].FilePath != chatPath {
		t.Fatalf("expected chat model sorted first in catalog, got %s", scanned[0].FileName)
	}
}

func TestClassifyPoolFitAndMoEEstimate(t *testing.T) {
	if lvl, _ := ClassifyPoolFit(5000, 10000); lvl != "PERFECT" {
		t.Fatalf("expected PERFECT, got %s", lvl)
	}
	if lvl, _ := ClassifyPoolFit(7500, 10000); lvl != "GOOD" {
		t.Fatalf("expected GOOD, got %s", lvl)
	}
	if lvl, _ := ClassifyPoolFit(9500, 10000); lvl != "MARGINAL" {
		t.Fatalf("expected MARGINAL, got %s", lvl)
	}
	if lvl, _ := ClassifyPoolFit(11000, 10000); lvl != "TOO TIGHT" {
		t.Fatalf("expected TOO TIGHT, got %s", lvl)
	}

	local := models.NodeTelemetry{NodeName: "T450", GpuSummary: "CPU (amd64)"}
	dense := &models.GgufModelInfo{SizeMb: 20480, Quantization: "Q4_K_M"}
	moe := &models.GgufModelInfo{SizeMb: 20480, Quantization: "Q4_K_M", ExpertCount: 64, ExpertUsedCount: 8}
	denseTps := EstimateTokensPerSec(dense, local, nil, false)
	moeTps := EstimateTokensPerSec(moe, local, nil, false)
	if moeTps <= denseTps {
		t.Fatalf("expected MoE tok/s (%.1f) > dense tok/s (%.1f) for same weight size", moeTps, denseTps)
	}
	if ComputeFitScore("TOO TIGHT", 120, 5, "Q4_K_M") != 0 {
		t.Fatal("expected TOO TIGHT fit score to be 0")
	}
}

func TestOllamaBlobZeroCopyScanAndLatencyWarning(t *testing.T) {
	blobsDir := filepath.Join(t.TempDir(), "blobs")
	if err := os.MkdirAll(blobsDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = writeSyntheticGguf(t, blobsDir, "sha256-abcdef1234567890", "qwen2", 24, 8192)
	_ = os.WriteFile(filepath.Join(blobsDir, "sha256-notagguf"), []byte("hello world not a gguf file at all"), 0644)

	scanned := ScanDirectory(blobsDir, false)
	if len(scanned) != 1 {
		t.Fatalf("expected 1 valid GGUF Ollama blob, got %d", len(scanned))
	}

	s := models.DefaultSettings()
	s.RoutingMode = "always-mesh"
	local := models.NodeTelemetry{NodeName: "T450", SafeRpcMemoryMb: 5500}
	workers := []models.NodeTelemetry{
		{NodeName: "T470", PrimaryIP: "192.168.1.2", RpcPort: 50052, SafeRpcMemoryMb: 3800, RpcRunning: true, LatencyMs: 42.5},
	}
	m := &models.GgufModelInfo{FilePath: "test.gguf", SizeMb: 500, BlockCount: 24, EmbeddingLength: 1024}
	plan := BuildPlan(m, &s, local, workers, "llama-server")
	foundWarn := false
	for _, w := range plan.Warnings {
		if strings.Contains(w, "High RPC link latency") {
			foundWarn = true
			break
		}
	}
	if !foundWarn {
		t.Fatalf("expected high latency warning for 42.5ms worker, got warnings=%v", plan.Warnings)
	}
}

func TestBuildPlanCpuCoordinatorTrueLayerSplit(t *testing.T) {
	s := models.DefaultSettings()
	s.RoutingMode = "always-mesh"
	s.CustomTensorSplit = "50,50"
	local := models.NodeTelemetry{NodeName: "T450", SafeRpcMemoryMb: 10496, GpuSummary: "CPU (amd64)"}
	workers := []models.NodeTelemetry{
		{NodeName: "Mac", PrimaryIP: "192.168.1.7", RpcPort: 50052, SafeRpcMemoryMb: 8192, RpcRunning: true},
	}
	m := &models.GgufModelInfo{FilePath: "llama-1b.gguf", SizeMb: 600, BlockCount: 16, EmbeddingLength: 2048}
	plan := BuildPlan(m, &s, local, workers, "llama-server")
	if !strings.Contains(plan.ResolvedCommandLine, "--rpc 192.168.1.7:50052 -ngl 8") {
		t.Fatalf("expected CPU coordinator 50/50 split on 16-layer model to emit -ngl 8, got: %s", plan.ResolvedCommandLine)
	}
	if strings.Contains(plan.ResolvedCommandLine, "-ts") {
		t.Fatalf("expected single RPC worker with CPU coordinator to omit -ts, got: %s", plan.ResolvedCommandLine)
	}

	// 3-node split: 2 remote RPC workers (40%, 40%) + CPU coordinator (20%) on 20-layer model -> -ngl 16 -ts 40,40
	s.CustomTensorSplit = "40,40,20"
	workers2 := []models.NodeTelemetry{
		{NodeName: "Mac", PrimaryIP: "192.168.1.7", RpcPort: 50052, SafeRpcMemoryMb: 8192, RpcRunning: true},
		{NodeName: "T470", PrimaryIP: "192.168.1.9", RpcPort: 50052, SafeRpcMemoryMb: 8192, RpcRunning: true},
	}
	m2 := &models.GgufModelInfo{FilePath: "qwen.gguf", SizeMb: 2000, BlockCount: 20, EmbeddingLength: 2048}
	plan2 := BuildPlan(m2, &s, local, workers2, "llama-server")
	if !strings.Contains(plan2.ResolvedCommandLine, "-ngl 16 -ts 40,40") {
		t.Fatalf("expected 3-node CPU coordinator 40/40/20 split to emit -ngl 16 -ts 40,40, got: %s", plan2.ResolvedCommandLine)
	}
}
