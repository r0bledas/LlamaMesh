package sysinfo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/models"
)

var (
	gpuOnce      sync.Once
	cachedGpu    string
	memCacheMu   sync.Mutex
	memCacheTot  int64
	memCacheAv   int64
	memCacheTs   time.Time
	ipCacheMu    sync.Mutex
	ipCachePrim  string
	ipCacheTs    string
	ipCacheAll   []string
	ipCacheTime  time.Time
)

func PlatformTag() string {
	osTag := runtime.GOOS
	switch osTag {
	case "windows":
		osTag = "win"
	case "darwin":
		osTag = "macos"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	return fmt.Sprintf("%s-%s", osTag, arch)
}

func GetMemoryMb() (totalMb int64, availMb int64) {
	memCacheMu.Lock()
	if memCacheTot > 0 && time.Since(memCacheTs) < 3*time.Second {
		t, a := memCacheTot, memCacheAv
		memCacheMu.Unlock()
		return t, a
	}
	memCacheMu.Unlock()

	t, a := readMemoryMbUncached()
	memCacheMu.Lock()
	memCacheTot = t
	memCacheAv = a
	memCacheTs = time.Now()
	memCacheMu.Unlock()
	return t, a
}

func readMemoryMbUncached() (totalMb int64, availMb int64) {
	switch runtime.GOOS {
	case "linux":
		if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
			var totalKb, availKb, freeKb, cachedKb int64
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					totalKb = parseFirstInt(line)
				} else if strings.HasPrefix(line, "MemAvailable:") {
					availKb = parseFirstInt(line)
				} else if strings.HasPrefix(line, "MemFree:") {
					freeKb = parseFirstInt(line)
				} else if strings.HasPrefix(line, "Cached:") {
					cachedKb = parseFirstInt(line)
				}
			}
			if availKb <= 0 {
				availKb = freeKb + cachedKb
			}
			if totalKb > 0 {
				return totalKb / 1024, max64(256, availKb/1024)
			}
		}
	case "windows":
		if t, a, ok := getWindowsMemoryMb(); ok {
			return t, a
		}
	case "darwin":
		totStr := strings.TrimSpace(RunQuickCmd(1500*time.Millisecond, "sysctl", "-n", "hw.memsize"))
		totBytes, _ := strconv.ParseInt(totStr, 10, 64)
		vmOut := RunQuickCmd(1500*time.Millisecond, "vm_stat")
		var pageSize int64 = 4096
		if m := regexp.MustCompile(`page size of (\d+) bytes`).FindStringSubmatch(vmOut); len(m) == 2 {
			if ps, err := strconv.ParseInt(m[1], 10, 64); err == nil && ps > 0 {
				pageSize = ps
			}
		}
		var freeP, inactP, specP int64
		for _, line := range strings.Split(vmOut, "\n") {
			if strings.HasPrefix(line, "Pages free:") {
				freeP = parseFirstInt(line)
			} else if strings.HasPrefix(line, "Pages inactive:") {
				inactP = parseFirstInt(line)
			} else if strings.HasPrefix(line, "Pages speculative:") {
				specP = parseFirstInt(line)
			}
		}
		if totBytes > 0 {
			tMb := totBytes / (1024 * 1024)
			aMb := ((freeP + inactP + specP) * pageSize) / (1024 * 1024)
			if aMb < tMb/4 {
				aMb = max64(aMb, int64(float64(tMb)*0.55))
			}
			return tMb, max64(256, aMb)
		}
	}
	return 8192, 4096
}

func ComputeSafeRpcMemoryMb(availMb int64, s *models.ClusterSettings) int64 {
	totMb, _ := GetMemoryMb()
	if s.UnrestrictedMemory {
		if totMb > availMb {
			return totMb
		}
		return availMb
	}
	// If the user explicitly specified an exact MB budget, honor it 100% without clamping
	if s.WorkerMaxMemoryMb > 0 {
		return s.WorkerMaxMemoryMb
	}
	ratio := s.WorkerShareRatio
	if ratio <= 0 {
		ratio = 0.65
	}
	// Base auto-budget on stable Total RAM (quantized to 256 MB steps) so live OS page-cache
	// fluctuations don't constantly jitter the UI pool readout or tensor-split sliders.
	baseMb := totMb
	if baseMb <= 0 {
		baseMb = availMb
	}
	scaled := int64(float64(baseMb) * ratio)
	if ratio <= 0.85 {
		cushionCap := max64(256, baseMb-2048)
		if scaled > cushionCap {
			scaled = cushionCap
		}
	}
	// Quantize to nearest 256 MB for rock-solid stability
	scaled = (scaled / 256) * 256
	return max64(256, scaled)
}

func SplitCliArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case (ch == ' ' || ch == '\t') && !inSingle && !inDouble:
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func IsTailscaleIP(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
}

func IsLinkLocalIP(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 169 && v4[1] == 254
}

func IsLinkLocalIPString(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	return ip != nil && IsLinkLocalIP(ip)
}

func IsDirectEthernetInterfaceName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(low, "wi-fi") || strings.Contains(low, "wifi") || strings.Contains(low, "wlan") ||
		strings.Contains(low, "wireless") || strings.Contains(low, "tailscale") || strings.Contains(low, "bluetooth") ||
		strings.Contains(low, "vethernet") || strings.Contains(low, "docker") || strings.Contains(low, "wsl") ||
		strings.Contains(low, "vmware") || strings.Contains(low, "vbox") || strings.Contains(low, "hyper-v") ||
		strings.Contains(low, "npcap") || strings.Contains(low, "loopback") || strings.Contains(low, "bridge") ||
		strings.Contains(low, "utun") {
		return false
	}
	return strings.Contains(low, "ethernet") || strings.Contains(low, "eth") || strings.HasPrefix(low, "en") ||
		strings.Contains(low, "thunderbolt") || strings.Contains(low, "usb") || strings.Contains(low, "lan")
}

func GetDirectEthernetIP() string {
	_, _, all := GetLocalIPv4s()
	for _, ip := range all {
		if IsLinkLocalIPString(ip) {
			return ip
		}
	}
	return ""
}

// GetArpNeighborIPs parses the local OS ARP table (`arp -a`) to instantly find peers
// on direct link-local Ethernet cables (169.254.x.y/16) and local subnets without scanning /16.
func GetArpNeighborIPs() []string {
	out := RunQuickCmd(2*time.Second, "arp", "-a")
	if out == "" {
		return nil
	}
	var ips []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		low := strings.ToLower(line)
		// Skip broadcast / multicast / incomplete entries
		if strings.Contains(low, "incomplete") || strings.Contains(low, "ff-ff-ff-ff-ff-ff") || strings.Contains(low, "ff:ff:ff:ff:ff:ff") {
			continue
		}
		for _, tok := range strings.Fields(line) {
			cand := strings.Trim(tok, "()[] ,;:")
			ip := net.ParseIP(cand)
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsMulticast() || v4[3] == 255 || v4[3] == 0 {
				continue
			}
			// Keep RFC 3927 link-local direct cable peers and RFC 1918 private LAN peers
			isPriv := v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) || (v4[0] == 192 && v4[1] == 168)
			if !IsLinkLocalIP(v4) && !isPriv {
				continue
			}
			s := v4.String()
			if !seen[s] {
				seen[s] = true
				ips = append(ips, s)
			}
		}
	}
	return ips
}

func GetLocalIPv4s() (primary string, tailscale string, all []string) {
	ipCacheMu.Lock()
	if !ipCacheTime.IsZero() && time.Since(ipCacheTime) < 15*time.Second {
		p, ts := ipCachePrim, ipCacheTs
		cp := make([]string, len(ipCacheAll))
		copy(cp, ipCacheAll)
		ipCacheMu.Unlock()
		return p, ts, cp
	}
	ipCacheMu.Unlock()

	p, ts, list := getLocalIPv4sUncached()
	ipCacheMu.Lock()
	ipCachePrim = p
	ipCacheTs = ts
	ipCacheAll = list
	ipCacheTime = time.Now()
	ipCacheMu.Unlock()
	cp := make([]string, len(list))
	copy(cp, list)
	return p, ts, cp
}

func getLocalIPv4sUncached() (primary string, tailscale string, all []string) {
	var lan []string
	var directEth []string
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			low := strings.ToLower(iface.Name)
			if strings.Contains(low, "docker") || strings.Contains(low, "vethernet") ||
				strings.Contains(low, "vmware") || strings.Contains(low, "vbox") ||
				strings.Contains(low, "wsl") || strings.Contains(low, "hyper-v") ||
				strings.Contains(low, "npcap") || strings.Contains(low, "loopback") ||
				strings.Contains(low, "bridge") || strings.Contains(low, "utun") {
				if !strings.Contains(low, "tailscale") {
					continue
				}
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				v4 := ip.To4()
				if v4 == nil || v4.IsLoopback() {
					continue
				}
				s := v4.String()
				if v4.IsLinkLocalUnicast() {
					// Preserve RFC 3927 (169.254.x.y) direct Ethernet cable IPs!
					if IsDirectEthernetInterfaceName(iface.Name) && !containsStr(directEth, s) {
						directEth = append(directEth, s)
					}
					continue
				}
				if IsTailscaleIP(v4) || strings.Contains(low, "tailscale") {
					if tailscale == "" {
						tailscale = s
					}
				} else if !containsStr(lan, s) {
					lan = append(lan, s)
				}
			}
		}
	}

	// Prefer the interface used for default outbound LAN route
	if conn, err := net.DialTimeout("udp4", "192.168.1.1:80", 150*time.Millisecond); err == nil {
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			if v4 := ua.IP.To4(); v4 != nil && !v4.IsLoopback() && !IsTailscaleIP(v4) && !v4.IsLinkLocalUnicast() {
				routed := v4.String()
				lan = append([]string{routed}, removeStr(lan, routed)...)
			}
		}
		_ = conn.Close()
	}

	if len(lan) > 0 {
		primary = lan[0]
	} else if len(directEth) > 0 {
		primary = directEth[0]
	} else if tailscale != "" {
		primary = tailscale
	} else {
		primary = "127.0.0.1"
	}

	all = append(all, lan...)
	for _, de := range directEth {
		if !containsStr(all, de) {
			all = append(all, de)
		}
	}
	if tailscale != "" && !containsStr(all, tailscale) {
		all = append(all, tailscale)
	}
	if len(all) == 0 {
		all = []string{"127.0.0.1"}
	}
	return primary, tailscale, all
}

func GetTailscalePeerIPs() []string {
	var peers []string
	out := RunQuickCmd(2*time.Second, "tailscale", "status", "--json")
	if !strings.HasPrefix(strings.TrimSpace(out), "{") {
		return peers
	}
	var parsed struct {
		Peer map[string]struct {
			Online       bool     `json:"Online"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Peer"`
	}
	if json.Unmarshal([]byte(out), &parsed) != nil {
		return peers
	}
	for _, p := range parsed.Peer {
		if !p.Online {
			continue
		}
		for _, ip := range p.TailscaleIPs {
			if strings.Contains(ip, ".") && !containsStr(peers, ip) {
				peers = append(peers, ip)
				break
			}
		}
	}
	return peers
}

func DetectGpuSummary() string {
	gpuOnce.Do(func() {
		switch runtime.GOOS {
		case "darwin":
			if runtime.GOARCH == "arm64" {
				brand := strings.TrimSpace(RunQuickCmd(1500*time.Millisecond, "sysctl", "-n", "machdep.cpu.brand_string"))
				if brand != "" {
					cachedGpu = brand + " (Metal Unified GPU)"
					return
				}
				cachedGpu = "Apple Silicon (Metal GPU)"
				return
			}
			cachedGpu = "macOS Intel / Metal"
		case "windows":
			sysRoot := os.Getenv("SystemRoot")
			if sysRoot == "" {
				sysRoot = `C:\Windows`
			}
			if _, err := os.Stat(filepath.Join(sysRoot, "System32", "vulkan-1.dll")); err == nil {
				cachedGpu = "Vulkan / DirectX Compatible GPU"
				return
			}
			cachedGpu = "CPU (" + runtime.GOARCH + ")"
		case "linux":
			if _, err := os.Stat("/dev/nvidia0"); err == nil {
				cachedGpu = "NVIDIA GPU (CUDA / Vulkan)"
				return
			}
			if _, err := os.Stat("/dev/dri"); err == nil {
				cachedGpu = "Linux DRM / Vulkan GPU"
				return
			}
			cachedGpu = "CPU (" + runtime.GOARCH + ")"
		default:
			cachedGpu = "CPU"
		}
	})
	return cachedGpu
}

func BuildLocalTelemetry(s *models.ClusterSettings, rpcRunning bool, llamaVer string) models.NodeTelemetry {
	totMb, availMb := GetMemoryMb()
	prim, ts, all := GetLocalIPv4s()
	directEth := ""
	for _, ip := range all {
		if IsLinkLocalIPString(ip) {
			directEth = ip
			break
		}
	}
	linkType := "lan"
	if IsLinkLocalIPString(prim) {
		linkType = "direct-ethernet"
	} else if ts != "" && prim == ts {
		linkType = "tailscale"
	}
	return models.NodeTelemetry{
		Protocol:         "LLAMAMESH_V1",
		NodeID:           s.NodeID,
		NodeName:         s.NodeName,
		OsDescription:    fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		PlatformTag:      PlatformTag(),
		PrimaryIP:        prim,
		DirectEthernetIP: directEth,
		TailscaleIP:      ts,
		LinkType:         linkType,
		AllIPs:           all,
		CpuCores:         runtime.NumCPU(),
		TotalRamMb:       totMb,
		AvailableRamMb:   availMb,
		SafeRpcMemoryMb:  ComputeSafeRpcMemoryMb(availMb, s),
		GpuSummary:       DetectGpuSummary(),
		AgentPort:        s.AgentPort,
		RpcPort:          s.RpcPort,
		RpcRunning:       rpcRunning,
		RpcPortReachable: rpcRunning,
		AuthRequired:     s.AuthPin != "",
		IsRawRpcOnly:     false,
		LlamaVersion:     llamaVer,
		LatencyMs:        0.1,
		LastSeenUnix:     time.Now().Unix(),
		NodeRole:         s.EffectiveRole(),
		RoleEpochUnix:    s.RoleEpochUnix,
		CoordinatorPort:  s.CoordinatorPort,
		WebGuiPort:       s.WebGuiPort,
	}
}

func IsTcpPortFree(port int) bool {
	if ok, _ := ProbeTcp("127.0.0.1", port, 120*time.Millisecond); ok {
		return false
	}
	lnAll, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return false
	}
	_ = lnAll.Close()
	lnLocal, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = lnLocal.Close()
	return true
}

func FindNextFreeTcpPort(preferred int, maxOffset int) int {
	if maxOffset < 1 {
		maxOffset = 20
	}
	for offset := 0; offset <= maxOffset; offset++ {
		cand := preferred + offset
		if IsTcpPortFree(cand) {
			return cand
		}
	}
	return preferred
}

func ProbeTcp(host string, port int, timeout time.Duration) (bool, float64) {
	t0 := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return false, -1
	}
	_ = conn.Close()
	ms := math.Round(float64(time.Since(t0).Microseconds())/100.0) / 10.0
	return true, ms
}

func FirewallRemediationCommand(s *models.ClusterSettings) string {
	switch runtime.GOOS {
	case "windows":
		return fmt.Sprintf(
			`netsh advfirewall firewall add rule name="LlamaMesh TCP" dir=in action=allow protocol=TCP localport=%d,%d,%d & netsh advfirewall firewall add rule name="LlamaMesh UDP" dir=in action=allow protocol=UDP localport=%d`,
			s.AgentPort, s.RpcPort, s.CoordinatorPort, s.DiscoveryPort)
	case "linux":
		return fmt.Sprintf(
			"sudo ufw allow %d/tcp && sudo ufw allow %d/tcp && sudo ufw allow %d/tcp && sudo ufw allow %d/udp",
			s.AgentPort, s.RpcPort, s.CoordinatorPort, s.DiscoveryPort)
	default:
		return "Allow incoming connections for llamamesh and rpc-server when prompted by macOS Firewall."
	}
}

func HasWindowsFirewallRules() bool {
	if runtime.GOOS != "windows" {
		return true
	}
	out := RunQuickCmd(2500*time.Millisecond, "netsh", "advfirewall", "firewall", "show", "rule", "name=LlamaMesh TCP")
	return strings.Contains(out, "LlamaMesh TCP")
}

func TryConfigureWindowsFirewall(s *models.ClusterSettings) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	script := fmt.Sprintf(
		`netsh advfirewall firewall delete rule name="LlamaMesh TCP" >nul 2>&1 & netsh advfirewall firewall delete rule name="LlamaMesh UDP" >nul 2>&1 & %s`,
		FirewallRemediationCommand(s))
	cmd := exec.Command("cmd", "/C", script)
	if cmd.Run() == nil && HasWindowsFirewallRules() {
		return true
	}
	// Non-admin shell fallback: request interactive Windows UAC elevation with a 25s timeout
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	escaped := strings.ReplaceAll(script, `'`, `''`)
	psUac := fmt.Sprintf(`Start-Process -FilePath cmd.exe -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '/C %s'`, escaped)
	_ = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", psUac).Run()
	return HasWindowsFirewallRules()
}

type SleepGuard struct {
	cmd *exec.Cmd
}

func AcquireSleepGuard(enable bool) *SleepGuard {
	if !enable {
		return &SleepGuard{}
	}
	pid := os.Getpid()
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("caffeinate", "-i", "-w", strconv.Itoa(pid))
	} else if runtime.GOOS == "windows" {
		ps := fmt.Sprintf(
			`$sig='[DllImport("kernel32.dll")] public static extern uint SetThreadExecutionState(uint f);'; $t=Add-Type -MemberDefinition $sig -Name 'SleepUtil' -Namespace 'Win32' -PassThru; while (Get-Process -Id %d -ErrorAction SilentlyContinue) { $t::SetThreadExecutionState(0x80000001) | Out-Null; Start-Sleep -Seconds 30 }`,
			pid)
		cmd = exec.Command("powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps)
	}
	if cmd != nil {
		_ = cmd.Start()
	}
	return &SleepGuard{cmd: cmd}
}

func (g *SleepGuard) Release() {
	if g != nil && g.cmd != nil && g.cmd.Process != nil {
		_ = g.cmd.Process.Kill()
	}
}

func OpenBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/C", "start", "", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func RunQuickCmd(timeout time.Duration, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return string(out)
}

func parseFirstInt(line string) int64 {
	m := regexp.MustCompile(`(\d+)`).FindStringSubmatch(line)
	if len(m) < 2 {
		return 0
	}
	v, _ := strconv.ParseInt(m[1], 10, 64)
	return v
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func containsStr(list []string, target string) bool {
	for _, x := range list {
		if x == target {
			return true
		}
	}
	return false
}

func removeStr(list []string, target string) []string {
	var out []string
	for _, x := range list {
		if x != target {
			out = append(out, x)
		}
	}
	return out
}
