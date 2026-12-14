package doctor

import (
	"fmt"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/binaries"
	"github.com/r0bledas/LlamaMesh/internal/gguf"
	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/runtime"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

func Run(mgr *runtime.Manager, autoFix bool) []models.DoctorCheckItem {
	var report []models.DoctorCheckItem
	s := mgr.GetSettings()
	binDir := s.ResolveLlamaBinDir()
	modelsDir := s.ResolveModelsDir()

	// 1. Network interfaces
	prim, ts, all := sysinfo.GetLocalIPv4s()
	if prim == "127.0.0.1" && ts == "" {
		report = append(report, models.DoctorCheckItem{
			ID:      "network",
			Title:   "LAN / Tailscale Network Interface",
			Status:  "FAIL",
			Detail:  "Only loopback 127.0.0.1 detected. Other machines cannot reach this node.",
			FixHint: "Connect to Ethernet, Wi-Fi, or Tailscale so this machine gets a routable LAN IPv4.",
		})
	} else {
		detail := fmt.Sprintf("Primary IP: %s (All: %v)", prim, all)
		if ts != "" {
			detail += fmt.Sprintf(" | Tailscale: %s", ts)
		}
		report = append(report, models.DoctorCheckItem{
			ID:     "network",
			Title:  "LAN / Tailscale Network Interface",
			Status: "PASS",
			Detail: detail,
		})
	}

	// 2. Physical & Safe RPC Memory
	totMb, availMb := sysinfo.GetMemoryMb()
	safeMb := sysinfo.ComputeSafeRpcMemoryMb(availMb, &s)
	memStatus := "PASS"
	memHint := ""
	if availMb < 1536 {
		memStatus = "WARN"
		memHint = "Free RAM is below 1.5 GB. Close heavy browsers/apps before hosting large models."
	}
	report = append(report, models.DoctorCheckItem{
		ID:      "memory",
		Title:   "Physical RAM & OS Safety Cushion",
		Status:  memStatus,
		Detail:  fmt.Sprintf("Total: %d MB | Free: %d MB | Safe Worker Share: %d MB (leaves >= 1 GB for OS)", totMb, availMb, safeMb),
		FixHint: memHint,
	})

	// 3. llama.cpp Binaries (rpc-server & llama-server)
	bins := binaries.Inspect(binDir)
	fixedBins := false
	if (bins.RpcServerPath == "" || bins.LlamaServerPath == "") && autoFix {
		if downloaded, err := binaries.DownloadAndInstall(binDir, "", nil); err == nil {
			bins = *downloaded
			fixedBins = true
		}
	}

	if bins.RpcServerPath == "" {
		report = append(report, models.DoctorCheckItem{
			ID:      "rpc_binary",
			Title:   "llama.cpp Worker Binary (rpc-server)",
			Status:  "FAIL",
			Detail:  fmt.Sprintf("Not found in %s", binDir),
			FixHint: "Run 'llamamesh install-llama' or click Auto-Install llama.cpp in the GUI.",
		})
	} else {
		report = append(report, models.DoctorCheckItem{
			ID:        "rpc_binary",
			Title:     "llama.cpp Worker Binary (rpc-server)",
			Status:    "PASS",
			Detail:    fmt.Sprintf("Found %s (%s)", bins.RpcServerPath, bins.VersionTag),
			AutoFixed: fixedBins,
		})
	}

	if bins.LlamaServerPath == "" {
		report = append(report, models.DoctorCheckItem{
			ID:      "server_binary",
			Title:   "llama.cpp Coordinator Binary (llama-server)",
			Status:  "WARN",
			Detail:  fmt.Sprintf("Not found in %s (only required on the Coordinator machine)", binDir),
			FixHint: "Run 'llamamesh install-llama' on the machine hosting models.",
		})
	} else if !bins.SupportsRpcFlag {
		report = append(report, models.DoctorCheckItem{
			ID:      "server_rpc_flag",
			Title:   "Coordinator GGML_RPC Support (--rpc)",
			Status:  "FAIL",
			Detail:  fmt.Sprintf("%s does not advertise --rpc in --help", bins.LlamaServerPath),
			FixHint: "Reinstall official llama.cpp release via 'llamamesh install-llama' (built with GGML_RPC=ON).",
		})
	} else {
		report = append(report, models.DoctorCheckItem{
			ID:        "server_binary",
			Title:     "Coordinator Binary & GGML_RPC Support",
			Status:    "PASS",
			Detail:    fmt.Sprintf("Found %s (--rpc verified)", bins.LlamaServerPath),
			AutoFixed: fixedBins,
		})
	}

	// 4. Ports check
	rpcFree := sysinfo.IsTcpPortFree(s.RpcPort) || mgr.IsWorkerRunning()
	coordFree := sysinfo.IsTcpPortFree(s.CoordinatorPort) || mgr.IsCoordinatorRunning()
	if !rpcFree {
		report = append(report, models.DoctorCheckItem{
			ID:      "ports_rpc",
			Title:   fmt.Sprintf("RPC Port (%d)", s.RpcPort),
			Status:  "WARN",
			Detail:  fmt.Sprintf("TCP port %d is already occupied by another process.", s.RpcPort),
			FixHint: "Stop any existing rpc-server instance or change rpcPort in Settings.",
		})
	} else {
		report = append(report, models.DoctorCheckItem{
			ID:     "ports_rpc",
			Title:  fmt.Sprintf("RPC & Coordinator Ports (%d / %d)", s.RpcPort, s.CoordinatorPort),
			Status: mapBool(coordFree, "PASS", "WARN"),
			Detail: fmt.Sprintf("RPC :%d ready | Coordinator :%d %s", s.RpcPort, s.CoordinatorPort, mapBool(coordFree, "ready", "in use")),
		})
	}

	// 5. Firewall Guidance / Auto-fix
	fwReady := sysinfo.HasWindowsFirewallRules()
	fwFixed := false
	if !fwReady && autoFix {
		fwFixed = sysinfo.TryConfigureWindowsFirewall(&s)
		fwReady = fwFixed || sysinfo.HasWindowsFirewallRules()
	}
	if fwReady {
		report = append(report, models.DoctorCheckItem{
			ID:        "firewall",
			Title:     "OS Firewall Readiness",
			Status:    "PASS",
			Detail:    mapBool(fwFixed, "Windows Firewall rules applied for LlamaMesh ports.", "Inbound LAN/Tailscale rules ready for ports 50050-50052 and Coordinator."),
			AutoFixed: fwFixed,
		})
	} else {
		report = append(report, models.DoctorCheckItem{
			ID:      "firewall",
			Title:   "OS Firewall Readiness",
			Status:  "WARN",
			Detail:  "Windows Defender Firewall inbound rules for LlamaMesh (ports 50050-50052) are not active yet -- other machines may not discover this node.",
			FixHint: "Run 'llamamesh doctor --fix' (accept the UAC Administrator prompt) or run in Admin PowerShell: " + sysinfo.FirewallRemediationCommand(&s),
		})
	}

	// 6. Local GGUF Models (including zero-copy linked external directories)
	allDirs := runtime.AllModelDirs(&s)
	modelsList := gguf.ScanDirectories(allDirs, false)
	if len(modelsList) == 0 {
		report = append(report, models.DoctorCheckItem{
			ID:      "models",
			Title:   "Local GGUF Models Catalog",
			Status:  "WARN",
			Detail:  fmt.Sprintf("0 .gguf models across %d scanned folder(s) (fine if this machine is only a Worker)", len(allDirs)),
			FixHint: fmt.Sprintf("Use MODELS HUB to search/pull from Hugging Face, run 'llamamesh import-dirs', or drop a .gguf in %s.", modelsDir),
		})
	} else {
		chatCount := 0
		for _, m := range modelsList {
			if !m.IsNonChat {
				chatCount++
			}
		}
		report = append(report, models.DoctorCheckItem{
			ID:     "models",
			Title:  "Local GGUF Models Catalog",
			Status: "PASS",
			Detail: fmt.Sprintf("%d GGUF file(s) ready (%d chat LLM, %d non-chat/embedding) across %d folder(s)", len(modelsList), chatCount, len(modelsList)-chatCount, len(allDirs)),
		})
	}

	// 7. Discovered Workers Reachability & Latency
	workers := mgr.Discovery.ActiveScan(&s)
	if len(workers) == 0 {
		report = append(report, models.DoctorCheckItem{
			ID:      "workers",
			Title:   "Mesh Worker Discovery",
			Status:  "WARN",
			Detail:  "No remote workers currently active on LAN or Tailscale.",
			FixHint: "Run 'llamamesh join' (or click Start Worker in the GUI) on any second computer.",
		})
	} else {
		for _, w := range workers {
			host := w.PrimaryIP
			if host == "" {
				host = w.TailscaleIP
			}
			ok, lat := sysinfo.ProbeTcp(host, w.RpcPort, 450*time.Millisecond)
			st := "PASS"
			hint := ""
			det := fmt.Sprintf("%s (%s:%d) | Safe RAM: %d MB | RPC reachable in %.1f ms", w.NodeName, host, w.RpcPort, w.SafeRpcMemoryMb, lat)
			if !ok {
				st = "WARN"
				det = fmt.Sprintf("%s (%s) discovered via Agent :%d, waiting for rpc-server :%d (auto-starts on launch)", w.NodeName, host, w.AgentPort, w.RpcPort)
				if w.IsRawRpcOnly {
					st = "FAIL"
					hint = fmt.Sprintf("Check firewall or verify rpc-server is running on %s:%d.", host, w.RpcPort)
				}
			} else if lat > 25.0 {
				hint = "High network latency (>25 ms) — wired Gigabit Ethernet is strongly recommended over Wi-Fi for faster tokens/sec."
			}
			report = append(report, models.DoctorCheckItem{
				ID:      "worker_" + w.NodeID,
				Title:   "Worker Node: " + w.NodeName,
				Status:  st,
				Detail:  det,
				FixHint: hint,
			})
		}
	}

	return report
}

func mapBool(cond bool, t, f string) string {
	if cond {
		return t
	}
	return f
}
