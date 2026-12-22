package runtime

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/discovery"
	"github.com/r0bledas/LlamaMesh/internal/gguf"
	"github.com/r0bledas/LlamaMesh/internal/models"
)

func getFreeTcpPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestTwoNodeMeshRoleSyncAndInPlaceHandoff(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("LLAMAMESH_HOME", filepath.Join(tmpDir, "portable-root"))

	agentA := getFreeTcpPort(t)
	discA := getFreeTcpPort(t)
	rpcA := getFreeTcpPort(t)

	agentB := getFreeTcpPort(t)
	discB := getFreeTcpPort(t)
	rpcB := getFreeTcpPort(t)

	setA := models.DefaultSettings()
	setA.NodeID = "node-a-t450"
	setA.NodeName = "T450"
	setA.NodeRole = "coordinator"
	setA.RoleEpochUnix = 1000
	setA.ModelsDirectory = filepath.Join(tmpDir, "custom-models-a")
	setA.LlamaBinDirectory = filepath.Join(tmpDir, "custom-bins-a")
	setA.AgentPort = agentA
	setA.DiscoveryPort = discA
	setA.RpcPort = rpcA

	setB := models.DefaultSettings()
	setB.NodeID = "node-b-mac"
	setB.NodeName = "Mac-M2"
	setB.NodeRole = "worker"
	setB.RoleEpochUnix = 0
	setB.ModelsDirectory = filepath.Join(tmpDir, "custom-models-b")
	setB.LlamaBinDirectory = filepath.Join(tmpDir, "custom-bins-b")
	setB.AgentPort = agentB
	setB.DiscoveryPort = discB
	setB.RpcPort = rpcB

	mgrA := NewManager(setA)
	defer func() {
		mgrA.Shutdown()
		time.Sleep(120 * time.Millisecond)
	}()
	if err := mgrA.StartAgentServer(); err != nil {
		t.Fatalf("mgrA StartAgentServer: %v", err)
	}

	mgrB := NewManager(setB)
	defer func() {
		mgrB.Shutdown()
		time.Sleep(120 * time.Millisecond)
	}()
	if err := mgrB.StartAgentServer(); err != nil {
		t.Fatalf("mgrB StartAgentServer: %v", err)
	}

	// Cross-discover over loopback agent endpoints
	teleB, okB := discovery.ProbeRemoteNode("127.0.0.1", agentB, rpcB, "")
	if !okB {
		t.Fatalf("expected ProbeRemoteNode to discover mgrB on 127.0.0.1:%d", agentB)
	}
	mgrA.Discovery.Upsert(teleB)

	teleA, okA := discovery.ProbeRemoteNode("127.0.0.1", agentA, rpcA, "")
	if !okA {
		t.Fatalf("expected ProbeRemoteNode to discover mgrA on 127.0.0.1:%d", agentA)
	}
	mgrB.Discovery.Upsert(teleA)

	// 1. Both nodes must agree that T450 (node-a-t450) is the active Cluster Coordinator
	ccA, _ := mgrA.StatusSummary()["clusterCoordinator"].(*models.NodeTelemetry)
	ccB, _ := mgrB.StatusSummary()["clusterCoordinator"].(*models.NodeTelemetry)
	if ccA == nil || ccB == nil || ccA.NodeID != "node-a-t450" || ccB.NodeID != "node-a-t450" {
		t.Fatalf("expected both nodes to elect node-a-t450, got A=%v B=%v", ccA, ccB)
	}

	// 2. Hand Coordinator role from T450 to Mac-M2 in-place via SetRole
	if err := mgrA.SetRole("worker", "127.0.0.1", false); err != nil {
		t.Fatalf("SetRole handoff to Mac-M2 failed: %v", err)
	}
	// Refresh mgrB's view of mgrA
	if freshA, ok := discovery.ProbeRemoteNode("127.0.0.1", agentA, rpcA, ""); ok {
		mgrB.Discovery.Upsert(freshA)
	}

	if mgrA.GetSettings().EffectiveRole() != "worker" || mgrB.GetSettings().EffectiveRole() != "coordinator" {
		t.Fatalf("expected A=worker B=coordinator after handoff, got A=%s B=%s",
			mgrA.GetSettings().EffectiveRole(), mgrB.GetSettings().EffectiveRole())
	}
	ccA2, _ := mgrA.StatusSummary()["clusterCoordinator"].(*models.NodeTelemetry)
	ccB2, _ := mgrB.StatusSummary()["clusterCoordinator"].(*models.NodeTelemetry)
	if ccA2 == nil || ccB2 == nil || ccA2.NodeID != "node-b-mac" || ccB2.NodeID != "node-b-mac" {
		t.Fatalf("expected both nodes to elect node-b-mac after handoff, got A=%v B=%v", ccA2, ccB2)
	}

	// 3. Promote T450 back to Coordinator directly on mgrA -> mgrB must auto step-down via /api/node/step-down
	time.Sleep(5 * time.Millisecond)
	if err := mgrA.SetRole("coordinator", "", false); err != nil {
		t.Fatalf("SetRole promote T450 failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgrB.GetSettings().EffectiveRole() == "worker" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if mgrB.GetSettings().EffectiveRole() != "worker" {
		t.Fatalf("expected mgrB to step down to worker when mgrA claimed coordinator, got %s", mgrB.GetSettings().EffectiveRole())
	}
	// Verify custom folders were never overwritten on either portable node
	if mgrA.GetSettings().ModelsDirectory != setA.ModelsDirectory || mgrB.GetSettings().ModelsDirectory != setB.ModelsDirectory {
		t.Fatalf("expected custom portable model folders to remain untouched")
	}
}

func TestBuildPlanNoPortDriftWhileCoordinatorRunning(t *testing.T) {
	// Occupy a real TCP port to simulate our own running llama-server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	s := models.DefaultSettings()
	s.CoordinatorPort = busyPort
	m := &models.GgufModelInfo{FilePath: "test.gguf", SizeMb: 500, BlockCount: 16, EmbeddingLength: 2048}

	// While local.CoordinatorRunning is true on busyPort, BuildPlan must keep busyPort and NEVER drift to busyPort+1!
	localRunning := models.NodeTelemetry{
		NodeName:           "T450",
		SafeRpcMemoryMb:    8192,
		CoordinatorRunning: true,
		CoordinatorPort:    busyPort,
	}
	plan := gguf.BuildPlan(m, &s, localRunning, nil, "llama-server")
	if plan.ResolvedPort != busyPort {
		t.Fatalf("expected ResolvedPort=%d without drift while running, got %d", busyPort, plan.ResolvedPort)
	}
}
