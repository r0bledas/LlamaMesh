package discovery

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

type Service struct {
	mu          sync.RWMutex
	nodes       map[string]models.NodeTelemetry
	localID     string
	stopCh      chan struct{}
	bcastWakeCh chan struct{}
	onPeerSeen  func(models.NodeTelemetry)
	running     bool
}

func NewService(localNodeID string) *Service {
	return &Service{
		nodes:       make(map[string]models.NodeTelemetry),
		localID:     localNodeID,
		stopCh:      make(chan struct{}),
		bcastWakeCh: make(chan struct{}, 1),
	}
}

func (s *Service) SetOnPeerSeen(fn func(models.NodeTelemetry)) {
	s.mu.Lock()
	s.onPeerSeen = fn
	s.mu.Unlock()
}

func (s *Service) BroadcastNow() {
	select {
	case s.bcastWakeCh <- struct{}{}:
	default:
	}
}

func (s *Service) StartListener(discoveryPort int) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	s.mu.Unlock()

	addr := &net.UDPAddr{IP: net.IPv4zero, Port: discoveryPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}

	go func() {
		defer conn.Close()
		buf := make([]byte, 8192)
		for {
			select {
			case <-s.stopCh:
				return
			default:
			}
			_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			n, remote, err := conn.ReadFromUDP(buf)
			if err != nil {
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					continue
				}
				if strings.Contains(err.Error(), "use of closed network connection") {
					return
				}
				time.Sleep(150 * time.Millisecond)
				continue
			}
			var tele models.NodeTelemetry
			if json.Unmarshal(buf[:n], &tele) != nil {
				continue
			}
			if tele.Protocol == "LLAMAMESH_BYE" && tele.NodeID != "" && tele.NodeID != s.localID {
				s.Remove(tele.NodeID)
				continue
			}
			if tele.Protocol != "LLAMAMESH_V1" || tele.NodeID == "" || tele.NodeID == s.localID {
				continue
			}
			if remote != nil && remote.IP != nil {
				tele.PrimaryIP = remote.IP.String()
			}
			// Measure link latency against the peer's HTTP AgentPort (:50050) rather than
			// connecting/disconnecting against ggml-rpc-server's single-client :50052 accept loop!
			if tele.AgentPort > 0 {
				if _, lat := sysinfo.ProbeTcp(tele.PrimaryIP, tele.AgentPort, 250*time.Millisecond); lat >= 0 {
					tele.LatencyMs = lat
				}
				tele.RpcPortReachable = tele.RpcPortReachable || tele.RpcRunning
			} else {
				ok, lat := sysinfo.ProbeTcp(tele.PrimaryIP, tele.RpcPort, 300*time.Millisecond)
				tele.RpcPortReachable = ok
				if lat >= 0 {
					tele.LatencyMs = lat
				}
			}
			tele.LastSeenUnix = time.Now().Unix()
			s.Upsert(tele)
		}
	}()
	return nil
}

func (s *Service) StartBroadcaster(discoveryPort int, buildTelemetry func() models.NodeTelemetry) {
	go func() {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil {
			return
		}
		defer conn.Close()

		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		sendOnce := func() {
			tele := buildTelemetry()
			raw, err := json.Marshal(tele)
			if err != nil {
				return
			}
			// 1. Default route global broadcast
			if uaddr, err := net.ResolveUDPAddr("udp4", fmt.Sprintf("255.255.255.255:%d", discoveryPort)); err == nil {
				_, _ = conn.WriteToUDP(raw, uaddr)
			}
			// 2. Per-interface bound broadcast (essential so direct Ethernet cables 169.254.x.y/16
			// and secondary wired LAN NICs actually transmit beacons even while Wi-Fi is default gateway!)
			for _, ipStr := range tele.AllIPs {
				parts := strings.Split(ipStr, ".")
				if len(parts) != 4 || parts[0] == "100" || parts[0] == "127" {
					continue
				}
				var bcasts []string
				if parts[0] == "169" && parts[1] == "254" {
					bcasts = []string{
						fmt.Sprintf("169.254.255.255:%d", discoveryPort),
						fmt.Sprintf("255.255.255.255:%d", discoveryPort),
					}
				} else {
					bcasts = []string{fmt.Sprintf("%s.%s.%s.255:%d", parts[0], parts[1], parts[2], discoveryPort)}
				}
				if laddr, err := net.ResolveUDPAddr("udp4", ipStr+":0"); err == nil {
					if ifConn, err := net.ListenUDP("udp4", laddr); err == nil {
						for _, b := range bcasts {
							if uaddr, err := net.ResolveUDPAddr("udp4", b); err == nil {
								_, _ = ifConn.WriteToUDP(raw, uaddr)
							}
						}
						_ = ifConn.Close()
					}
				} else {
					for _, b := range bcasts {
						if uaddr, err := net.ResolveUDPAddr("udp4", b); err == nil {
							_, _ = conn.WriteToUDP(raw, uaddr)
						}
					}
				}
			}
		}

		sendOnce()
		for {
			select {
			case <-s.stopCh:
				return
			case <-s.bcastWakeCh:
				sendOnce()
			case <-ticker.C:
				sendOnce()
			}
		}
	}()
}

func (s *Service) Remove(nodeID string) {
	if nodeID == "" {
		return
	}
	s.mu.Lock()
	delete(s.nodes, nodeID)
	s.mu.Unlock()
}

func (s *Service) BroadcastGoodbye(discoveryPort int, allIPs []string) {
	raw, err := json.Marshal(models.NodeTelemetry{
		Protocol: "LLAMAMESH_BYE",
		NodeID:   s.localID,
	})
	if err != nil {
		return
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return
	}
	defer conn.Close()
	if uaddr, err := net.ResolveUDPAddr("udp4", fmt.Sprintf("255.255.255.255:%d", discoveryPort)); err == nil {
		_, _ = conn.WriteToUDP(raw, uaddr)
	}
	for _, ipStr := range allIPs {
		parts := strings.Split(ipStr, ".")
		if len(parts) != 4 || parts[0] == "100" || parts[0] == "127" {
			continue
		}
		bcast := fmt.Sprintf("%s.%s.%s.255:%d", parts[0], parts[1], parts[2], discoveryPort)
		if parts[0] == "169" && parts[1] == "254" {
			bcast = fmt.Sprintf("169.254.255.255:%d", discoveryPort)
		}
		if uaddr, err := net.ResolveUDPAddr("udp4", bcast); err == nil {
			_, _ = conn.WriteToUDP(raw, uaddr)
		}
	}
}

func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.running = false
		close(s.stopCh)
	}
}

func isTailscaleCgnatIP(ip string) bool {
	return strings.HasPrefix(strings.TrimSpace(ip), "100.")
}

func classifyLinkType(ip string) (string, int) {
	if sysinfo.IsLinkLocalIPString(ip) {
		return "direct-ethernet", 3
	}
	if isTailscaleCgnatIP(ip) {
		return "tailscale", 1
	}
	return "lan", 2
}

func (s *Service) Upsert(tele models.NodeTelemetry) {
	if tele.NodeID == "" || tele.NodeID == s.localID {
		return
	}
	// If peer advertises a direct Ethernet cable IP (169.254.x.y) and we ALSO have a local
	// direct Ethernet cable NIC, automatically promote this peer to the direct Gigabit wire!
	if tele.DirectEthernetIP != "" && !sysinfo.IsLinkLocalIPString(tele.PrimaryIP) && sysinfo.GetDirectEthernetIP() != "" && tele.AgentPort > 0 {
		if ok, lat := sysinfo.ProbeTcp(tele.DirectEthernetIP, tele.AgentPort, 180*time.Millisecond); ok {
			tele.PrimaryIP = tele.DirectEthernetIP
			if lat >= 0 {
				tele.LatencyMs = lat
			}
		}
	}

	newType, newRank := classifyLinkType(tele.PrimaryIP)
	tele.LinkType = newType
	if newType == "direct-ethernet" && tele.DirectEthernetIP == "" {
		tele.DirectEthernetIP = tele.PrimaryIP
	}

	s.mu.Lock()
	// Merge available links from previous + new observation
	linkMap := map[string]models.TransportLink{}
	if prev, exists := s.nodes[tele.NodeID]; exists && (tele.LastSeenUnix-prev.LastSeenUnix) <= 20 {
		for _, l := range prev.AvailableLinks {
			linkMap[l.Type] = l
		}
		if prev.PrimaryIP != "" {
			pt, _ := classifyLinkType(prev.PrimaryIP)
			if _, ok := linkMap[pt]; !ok {
				linkMap[pt] = models.TransportLink{Type: pt, IP: prev.PrimaryIP, LatencyMs: prev.LatencyMs, Reachable: true}
			}
		}
		prevType, prevRank := classifyLinkType(prev.PrimaryIP)
		// Preserve higher-priority transport (Direct Ethernet > Router LAN > Tailscale) when healthy
		if prev.PrimaryIP != "" && prevRank > newRank && (prev.RpcPortReachable || prev.AgentPort > 0) {
			if newType == "tailscale" && tele.TailscaleIP == "" {
				tele.TailscaleIP = tele.PrimaryIP
			}
			tele.PrimaryIP = prev.PrimaryIP
			tele.LinkType = prevType
			if prev.DirectEthernetIP != "" {
				tele.DirectEthernetIP = prev.DirectEthernetIP
			}
			if prev.LatencyMs > 0 {
				tele.LatencyMs = prev.LatencyMs
			}
		} else if prevType == "tailscale" && newType != "tailscale" {
			if tele.TailscaleIP == "" {
				tele.TailscaleIP = prev.PrimaryIP
			}
		}
	}
	if tele.PrimaryIP != "" {
		linkMap[tele.LinkType] = models.TransportLink{Type: tele.LinkType, IP: tele.PrimaryIP, LatencyMs: tele.LatencyMs, Reachable: true}
	}
	if tele.DirectEthernetIP != "" {
		if _, ok := linkMap["direct-ethernet"]; !ok {
			linkMap["direct-ethernet"] = models.TransportLink{Type: "direct-ethernet", IP: tele.DirectEthernetIP, LatencyMs: tele.LatencyMs, Reachable: true}
		}
	}
	if tele.TailscaleIP != "" {
		if _, ok := linkMap["tailscale"]; !ok {
			linkMap["tailscale"] = models.TransportLink{Type: "tailscale", IP: tele.TailscaleIP, LatencyMs: tele.LatencyMs, Reachable: true}
		}
	}
	tele.AvailableLinks = make([]models.TransportLink, 0, len(linkMap))
	for _, k := range []string{"direct-ethernet", "lan", "tailscale"} {
		if l, ok := linkMap[k]; ok {
			tele.AvailableLinks = append(tele.AvailableLinks, l)
		}
	}
	s.nodes[tele.NodeID] = tele
	cb := s.onPeerSeen
	s.mu.Unlock()
	if cb != nil {
		cb(tele)
	}
}

// ElectClusterCoordinator deterministically picks the single active Coordinator across local + peers.
// Returns nil if every node in the mesh is explicitly in "worker" mode and none is serving.
func ElectClusterCoordinator(local models.NodeTelemetry, peers []models.NodeTelemetry) *models.NodeTelemetry {
	all := make([]models.NodeTelemetry, 0, 1+len(peers))
	all = append(all, local)
	for _, p := range peers {
		if !p.IsRawRpcOnly {
			all = append(all, p)
		}
	}

	better := func(a, b models.NodeTelemetry) bool {
		if a.CoordinatorRunning != b.CoordinatorRunning {
			return a.CoordinatorRunning
		}
		if a.RoleEpochUnix != b.RoleEpochUnix {
			return a.RoleEpochUnix > b.RoleEpochUnix
		}
		return a.NodeID < b.NodeID
	}

	var best *models.NodeTelemetry
	for i := range all {
		cand := all[i]
		role := strings.ToLower(strings.TrimSpace(cand.NodeRole))
		if role == "" {
			role = "coordinator"
		}
		if !cand.CoordinatorRunning && role != "coordinator" {
			continue
		}
		if best == nil || better(cand, *best) {
			cCopy := cand
			best = &cCopy
		}
	}
	return best
}

func (s *Service) ListNodes(settings *models.ClusterSettings) []models.NodeTelemetry {
	allowTs := settings != nil && settings.AllowTailscale
	now := time.Now().Unix()
	s.mu.RLock()
	outMap := make(map[string]models.NodeTelemetry, len(s.nodes))
	for k, v := range s.nodes {
		if now-v.LastSeenUnix <= 10 {
			if !allowTs && (v.LinkType == "tailscale" || isTailscaleCgnatIP(v.PrimaryIP)) {
				continue
			}
			outMap[k] = v
		}
	}
	s.mu.RUnlock()

	// Merge explicitly saved workers from settings
	if settings != nil {
		for _, sw := range settings.SavedWorkers {
			if !sw.Enabled || sw.Host == "" {
				continue
			}
			already := false
			for _, existing := range outMap {
				if existing.PrimaryIP == sw.Host || existing.TailscaleIP == sw.Host || existing.NodeID == sw.ID {
					already = true
					break
				}
			}
			if !already {
				ok, lat := sysinfo.ProbeTcp(sw.Host, sw.RpcPort, 300*time.Millisecond)
				id := sw.ID
				if id == "" {
					id = fmt.Sprintf("saved-%s-%d", sw.Host, sw.RpcPort)
				}
				name := sw.Name
				if name == "" {
					name = sw.Host
				}
				mem := sw.ManualMemoryMb
				if mem <= 0 {
					mem = 4096
				}
				outMap[id] = models.NodeTelemetry{
					Protocol:         "RAW_RPC",
					NodeID:           id,
					NodeName:         name,
					OsDescription:    "Pinned Worker",
					PlatformTag:      "remote",
					PrimaryIP:        sw.Host,
					AgentPort:        sw.AgentPort,
					RpcPort:          sw.RpcPort,
					SafeRpcMemoryMb:  mem,
					TotalRamMb:       mem,
					AvailableRamMb:   mem,
					RpcRunning:       ok,
					RpcPortReachable: ok,
					IsRawRpcOnly:     sw.IsRawRpcOnly,
					LlamaVersion:     "external",
					LatencyMs:        lat,
					LastSeenUnix:     now,
					NodeRole:         "worker",
				}
			}
		}
	}

	list := make([]models.NodeTelemetry, 0, len(outMap))
	for _, v := range outMap {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].NodeName) < strings.ToLower(list[j].NodeName)
	})
	return list
}

func (s *Service) ActiveScan(settings *models.ClusterSettings) []models.NodeTelemetry {
	_, _, localIPs := sysinfo.GetLocalIPv4s()
	localSet := map[string]bool{"127.0.0.1": true}
	var candidates []string

	for _, lip := range localIPs {
		localSet[lip] = true
		parts := strings.Split(lip, ".")
		if len(parts) == 4 && parts[0] != "100" && parts[0] != "127" && !(parts[0] == "169" && parts[1] == "254") {
			prefix := fmt.Sprintf("%s.%s.%s.", parts[0], parts[1], parts[2])
			for host := 1; host <= 254; host++ {
				cand := fmt.Sprintf("%s%d", prefix, host)
				if !localSet[cand] {
					candidates = append(candidates, cand)
				}
			}
		}
	}

	// Instant direct Ethernet cable (169.254.x.y/16) & local neighbor lookup via OS ARP table
	for _, arpIP := range sysinfo.GetArpNeighborIPs() {
		if !localSet[arpIP] {
			candidates = append(candidates, arpIP)
		}
	}

	if settings != nil && settings.AllowTailscale {
		for _, tsPeer := range sysinfo.GetTailscalePeerIPs() {
			if !localSet[tsPeer] {
				candidates = append(candidates, tsPeer)
			}
		}
	}
	for _, sw := range settings.SavedWorkers {
		if sw.Host != "" && !localSet[sw.Host] {
			candidates = append(candidates, sw.Host)
		}
	}

	// Deduplicate candidates
	seen := map[string]bool{}
	var unique []string
	for _, c := range candidates {
		if !seen[c] {
			seen[c] = true
			unique = append(unique, c)
		}
	}

	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for _, ip := range unique {
		wg.Add(1)
		sem <- struct{}{}
		go func(targetIP string) {
			defer wg.Done()
			defer func() { <-sem }()
			if tele, ok := ProbeRemoteNode(targetIP, settings.AgentPort, settings.RpcPort, settings.AuthPin); ok {
				if tele.NodeID != s.localID {
					s.Upsert(tele)
				}
			}
		}(ip)
	}
	wg.Wait()
	return s.ListNodes(settings)
}

func ProbeRemoteNode(host string, agentPort int, rpcPort int, pin string) (models.NodeTelemetry, bool) {
	// 1. Fast TCP check on LlamaMesh Agent port (:50050)
	if ok, lat := sysinfo.ProbeTcp(host, agentPort, 320*time.Millisecond); ok {
		client := &http.Client{Timeout: 1200 * time.Millisecond}
		req, err := http.NewRequest("GET", fmt.Sprintf("http://%s:%d/api/node/status", host, agentPort), nil)
		if err == nil {
			if pin != "" {
				req.Header.Set("X-LlamaMesh-Pin", pin)
			}
			if resp, err := client.Do(req); err == nil {
				defer resp.Body.Close()
				var tele models.NodeTelemetry
				if json.NewDecoder(resp.Body).Decode(&tele) == nil && tele.NodeID != "" {
					tele.PrimaryIP = host
					tele.LatencyMs = lat
					tele.RpcPortReachable = tele.RpcPortReachable || tele.RpcRunning
					tele.LastSeenUnix = time.Now().Unix()
					return tele, true
				}
			}
		}
	}

	// 2. Fallback: Check if standalone raw rpc-server / LlamaNX is listening on :50052
	if ok, lat := sysinfo.ProbeTcp(host, rpcPort, 280*time.Millisecond); ok {
		return models.NodeTelemetry{
			Protocol:         "RAW_RPC",
			NodeID:           fmt.Sprintf("raw-%s-%d", host, rpcPort),
			NodeName:         fmt.Sprintf("RPC-Node (%s)", host),
			OsDescription:    "Standalone rpc-server / LlamaNX",
			PlatformTag:      "rpc",
			PrimaryIP:        host,
			AgentPort:        0,
			RpcPort:          rpcPort,
			SafeRpcMemoryMb:  4096,
			TotalRamMb:       4096,
			AvailableRamMb:   4096,
			RpcRunning:       true,
			RpcPortReachable: true,
			IsRawRpcOnly:     true,
			LlamaVersion:     "raw-rpc",
			LatencyMs:        lat,
			LastSeenUnix:     time.Now().Unix(),
			NodeRole:         "worker",
		}, true
	}

	return models.NodeTelemetry{}, false
}
