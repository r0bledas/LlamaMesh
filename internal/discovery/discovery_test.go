package discovery

import (
	"testing"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

func TestDirectEthernetLinkPriority(t *testing.T) {
	if !sysinfo.IsLinkLocalIPString("169.254.42.10") {
		t.Fatal("expected 169.254.42.10 to be classified as RFC 3927 link-local")
	}
	if sysinfo.IsLinkLocalIPString("192.168.1.18") {
		t.Fatal("did not expect 192.168.1.18 to be classified as link-local")
	}
	if !sysinfo.IsDirectEthernetInterfaceName("Ethernet") || !sysinfo.IsDirectEthernetInterfaceName("USB 10/100/1000 LAN") || !sysinfo.IsDirectEthernetInterfaceName("en5") {
		t.Fatal("expected wired Ethernet/USB-LAN interface names to match")
	}
	if sysinfo.IsDirectEthernetInterfaceName("Wi-Fi") || sysinfo.IsDirectEthernetInterfaceName("Tailscale") {
		t.Fatal("did not expect Wi-Fi or Tailscale to match direct Ethernet")
	}

	svc := NewService("local-node")
	now := time.Now().Unix()

	// 1. Peer initially seen over Tailscale (rank 1)
	svc.Upsert(models.NodeTelemetry{
		Protocol:         "LLAMAMESH_V1",
		NodeID:           "mac-peer",
		NodeName:         "Mac-M2",
		PrimaryIP:        "100.88.12.4",
		AgentPort:        50050,
		RpcPort:          50052,
		RpcPortReachable: true,
		LatencyMs:        12.5,
		LastSeenUnix:     now,
	})
	got := svc.ListNodes(&models.ClusterSettings{AllowTailscale: true})
	if len(got) != 1 || got[0].LinkType != "tailscale" || got[0].PrimaryIP != "100.88.12.4" {
		t.Fatalf("expected tailscale link initially when AllowTailscale=true, got %+v", got)
	}
	// When AllowTailscale=false (default), tailscale-only peer must be hidden!
	gotOff := svc.ListNodes(&models.ClusterSettings{AllowTailscale: false})
	if len(gotOff) != 0 {
		t.Fatalf("expected 0 peers when AllowTailscale=false for tailscale-only peer, got %+v", gotOff)
	}

	// 2. Peer seen over router LAN (rank 2) -> upgrades from Tailscale and remembers TailscaleIP
	svc.Upsert(models.NodeTelemetry{
		Protocol:         "LLAMAMESH_V1",
		NodeID:           "mac-peer",
		NodeName:         "Mac-M2",
		PrimaryIP:        "192.168.1.7",
		AgentPort:        50050,
		RpcPort:          50052,
		RpcPortReachable: true,
		LatencyMs:        1.8,
		LastSeenUnix:     now + 1,
	})
	got = svc.ListNodes(nil)
	if got[0].LinkType != "lan" || got[0].PrimaryIP != "192.168.1.7" || got[0].TailscaleIP != "100.88.12.4" {
		t.Fatalf("expected upgrade to lan with preserved TailscaleIP, got %+v", got[0])
	}

	// 3. Peer seen over Direct Ethernet Cable 169.254.x.y (rank 3) -> upgrades to direct-ethernet!
	svc.Upsert(models.NodeTelemetry{
		Protocol:         "LLAMAMESH_V1",
		NodeID:           "mac-peer",
		NodeName:         "Mac-M2",
		PrimaryIP:        "169.254.77.2",
		AgentPort:        50050,
		RpcPort:          50052,
		RpcPortReachable: true,
		LatencyMs:        0.3,
		LastSeenUnix:     now + 2,
	})
	got = svc.ListNodes(nil)
	if got[0].LinkType != "direct-ethernet" || got[0].PrimaryIP != "169.254.77.2" || got[0].DirectEthernetIP != "169.254.77.2" {
		t.Fatalf("expected upgrade to direct-ethernet, got %+v", got[0])
	}

	// 4. Subsequent slower LAN beacon within 20s must NOT downgrade healthy direct-ethernet wire!
	svc.Upsert(models.NodeTelemetry{
		Protocol:         "LLAMAMESH_V1",
		NodeID:           "mac-peer",
		NodeName:         "Mac-M2",
		PrimaryIP:        "192.168.1.7",
		AgentPort:        50050,
		RpcPort:          50052,
		RpcPortReachable: true,
		LatencyMs:        2.4,
		LastSeenUnix:     now + 4,
	})
	got = svc.ListNodes(nil)
	if got[0].LinkType != "direct-ethernet" || got[0].PrimaryIP != "169.254.77.2" {
		t.Fatalf("expected direct-ethernet priority to hold over router LAN, got %+v", got[0])
	}
}
