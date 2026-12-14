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
