package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/binaries"
	"github.com/r0bledas/LlamaMesh/internal/doctor"
	"github.com/r0bledas/LlamaMesh/internal/gguf"
	"github.com/r0bledas/LlamaMesh/internal/hub"
	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/runtime"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
	"github.com/r0bledas/LlamaMesh/internal/tray"
	"github.com/r0bledas/LlamaMesh/internal/webui"
)

func main() {
	settings := models.LoadSettings()
	mgr := runtime.NewManager(settings)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		mgr.Shutdown()
		os.Exit(0)
	}()

	rawArgs := os.Args[1:]
	args := make([]string, 0, len(rawArgs))
	for _, a := range rawArgs {
		// macOS LaunchServices passes -psn_0_... when double-clicking a .app bundle
		if strings.HasPrefix(a, "-psn_") {
			continue
		}
		args = append(args, a)
	}
	if len(args) == 0 {
		// If launched by double-click (no interactive terminal or from a macOS .app bundle), open GUI directly
		launchedFromMacApp := false
		if goruntime.GOOS == "darwin" {
			if exe, err := os.Executable(); err == nil && strings.Contains(exe, ".app/Contents/MacOS") {
				launchedFromMacApp = true
			}
		}
		if launchedFromMacApp || !isInteractiveStdin() {
			runGui(mgr, false, true)
			return
		}
		runWizard(mgr)
		return
	}

	cmd := strings.ToLower(args[0])
	rest := args[1:]

	switch cmd {
	case "gui", "--gui":
		bindAll := hasFlag(rest, "--bind-all")
		noOpen := hasFlag(rest, "--no-open")
		runGui(mgr, bindAll, !noOpen)

	case "wizard":
		runWizard(mgr)

	case "join", "worker":
		runJoinWorker(mgr, rest)

	case "up", "serve", "coordinator":
		runUpCoordinator(mgr, rest)

	case "discover", "scan":
		s := mgr.GetSettings()
		nodes := mgr.Discovery.ActiveScan(&s)
		if hasFlag(rest, "--json") {
			printJson(nodes)
			return
		}
		fmt.Printf("LLAMAMESH DISCOVERY // %d REMOTE NODE(S) FOUND\n", len(nodes))
		if len(nodes) == 0 {
			fmt.Println("  No workers detected yet. Run 'llamamesh join' on another computer on LAN or Tailscale.")
			return
		}
		for i, n := range nodes {
			state := "IDLE AGENT"
			if n.RpcPortReachable {
				state = "RPC READY"
			}
			fmt.Printf("  %d. %-20s | %s:%d | %-10s | Safe RAM: %d MB | %.1f ms\n",
				i+1, n.NodeName, n.PrimaryIP, n.RpcPort, state, n.SafeRpcMemoryMb, n.LatencyMs)
		}

	case "models":
		s := mgr.GetSettings()
		list := gguf.ScanDirectories(runtime.AllModelDirs(&s), false)
		if hasFlag(rest, "--json") {
			printJson(list)
			return
		}
		fmt.Printf("MODELS CATALOG (%d GGUF files across %d folder(s))\n", len(list), len(runtime.AllModelDirs(&s)))
		for i, m := range list {
			tag := ""
			if m.IsNonChat {
				tag = " | non-chat"
			}
			fmt.Printf("  %d. %s (%.2f GB | %s | arch=%s | layers=%d | ctx=%d%s)\n",
				i+1, m.FileName, m.SizeGb, m.Quantization, m.Architecture, m.BlockCount, m.ContextLength, tag)
		}

	case "search", "hf-search":
		q := strings.Join(rest, " ")
		repos, err := hub.SearchHuggingFaceGguf(q, 15)
		if err != nil {
			fatalf("Search failed: %v", err)
		}
		fmt.Printf("HUGGING FACE GGUF HUB // %d REPOSITORIES\n", len(repos))
		for i, r := range repos {
			fmt.Printf("  %2d. %-48s | %8d downloads | %4d likes\n", i+1, r.ID, r.Downloads, r.Likes)
		}
		fmt.Println("  Inspect quants: llamamesh files <owner/repo>   |   Pull Q4_K_M: llamamesh pull <owner/repo>:Q4_K_M")

	case "files", "hf-files":
		if len(rest) == 0 {
			fatalf("Usage: llamamesh files <owner/repo>")
		}
		files, err := hub.ListRepoGgufFiles(rest[0])
		if err != nil {
			fatalf("Repo lookup failed: %v", err)
		}
		s := mgr.GetSettings()
		bins := binaries.Inspect(s.ResolveLlamaBinDir())
		loc := sysinfo.BuildLocalTelemetry(&s, false, bins.VersionTag)
		nodes := mgr.Discovery.ActiveScan(&s)
		poolMb := loc.SafeRpcMemoryMb
		for _, n := range nodes {
			if n.RpcPortReachable {
				poolMb += n.SafeRpcMemoryMb
			}
		}
		fmt.Printf("GGUF QUANTIZATIONS IN %s (Your Cluster Pool: %d MB)\n", rest[0], poolMb)
		bestIdx := -1
		bestScore := 0
		for i, f := range files {
			if f.IsMmproj || f.IsAuxiliary || f.IsSplitPart || f.EstimatedMb > poolMb {
				continue
			}
			level, pct := gguf.ClassifyPoolFit(f.EstimatedMb, poolMb)
			estTps := gguf.EstimateTokensPerSec(&models.GgufModelInfo{SizeMb: f.SizeMb, Quantization: f.Quantization}, loc, nodes, len(nodes) > 0)
			sc := gguf.ComputeFitScore(level, pct, estTps, f.Quantization)
			if sc > bestScore {
				bestScore = sc
				bestIdx = i
			}
		}
		for i, f := range files {
			if f.IsMmproj || f.IsAuxiliary || f.IsSplitPart {
				continue
			}
			level, pct := gguf.ClassifyPoolFit(f.EstimatedMb, poolMb)
			fit := fmt.Sprintf("%s (%.0f%%)", level, pct)
			if f.EstimatedMb > poolMb {
				fit = fmt.Sprintf("NEEDS +%d MB", f.EstimatedMb-poolMb)
			}
			tag := ""
			if i == bestIdx {
				tag = " [BEST]"
			}
			fmt.Printf("  %-10s | %6.2f GB | %-18s | %s%s\n", f.Quantization, f.SizeGb, fit, f.FileName, tag)
		}

	case "stop":
		runStopDaemons()

	case "export-catalog":
		s := mgr.GetSettings()
		list := gguf.ScanDirectories(runtime.AllModelDirs(&s), false)
		format := flagValue(rest, "--format")
		if format == "" {
			format = "txt"
		}
		if strings.EqualFold(format, "json") {
			printJson(list)
			return
		}
		fmt.Print(gguf.ExportCatalog(list, format))

	case "pull":
		s := mgr.GetSettings()
		if len(rest) == 0 || hasFlag(rest, "--list") {
			fmt.Println("CURATED STARTER GGUF PRESETS (run 'llamamesh pull <id|owner/repo[:Q4_K_M]|url>'):")
			for _, p := range hub.Presets() {
				fmt.Printf("  %-14s | %5.2f GB | %s -- %s\n", p.ID, p.SizeGb, p.Title, p.Recommended)
			}
			return
		}
		saved, err := hub.DownloadGguf(rest[0], s.ResolveModelsDir(), func(st string, pct int) {
			fmt.Printf("\r%-72s [%3d%%]", st, pct)
		})
		fmt.Println()
		if err != nil {
			fatalf("Pull failed: %v", err)
		}
		fmt.Printf("Model ready: %s\n", saved)

	case "import-dirs":
		added, err := mgr.AutoImportExternalModelDirs()
		if err != nil {
			fatalf("Import failed: %v", err)
		}
		if len(added) == 0 {
			fmt.Println("No new external GGUF directories found (checked LM Studio, Downloads, etc.).")
		} else {
			fmt.Printf("Linked %d external GGUF folder(s) zero-copy:\n", len(added))
			for _, d := range added {
				fmt.Printf("  + %s\n", d)
			}
		}

	case "bench", "benchmark":
		if pStr := flagValue(rest, "--port"); pStr != "" {
			if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p < 65536 {
				s := mgr.GetSettings()
				s.CoordinatorPort = p
				_ = mgr.UpdateSettings(s)
			}
		}
		res, err := mgr.RunBenchmark()
		if err != nil {
			fatalf("Benchmark failed: %v", err)
		}
		printJson(res)

	case "plan":
		runPlan(mgr, rest)

	case "doctor":
		fix := hasFlag(rest, "--fix")
		items := doctor.Run(mgr, fix)
		if hasFlag(rest, "--json") {
			printJson(items)
			return
		}
		fmt.Println("LLAMAMESH PRE-FLIGHT DOCTOR")
		for _, it := range items {
			fmt.Printf("  [%-4s] %s -- %s\n", it.Status, it.Title, it.Detail)
			if it.FixHint != "" && it.Status != "PASS" {
				fmt.Printf("         FIX: %s\n", it.FixHint)
			}
		}

	case "install-llama", "update-llama":
		s := mgr.GetSettings()
		binDir := s.ResolveLlamaBinDir()
		if archPath := flagValue(rest, "--from-archive"); archPath != "" {
			fmt.Printf("Importing offline llama.cpp archive %s into %s...\n", archPath, binDir)
			if err := binaries.ImportArchive(archPath, binDir); err != nil {
				fatalf("Import failed: %v", err)
			}
			res := binaries.Inspect(binDir)
			fmt.Printf("Installed: rpc-server=%s | llama-server=%s\n", res.RpcServerPath, res.LlamaServerPath)
			return
		}
		if peerHost := flagValue(rest, "--from-peer"); peerHost != "" {
			res, err := binaries.DownloadFromPeerDepot(peerHost, binDir, func(stage string, pct int) {
				fmt.Printf("\r%-68s [%3d%%]", stage, pct)
			})
			fmt.Println()
			if err != nil {
				fatalf("Peer depot install failed: %v", err)
			}
			fmt.Printf("Ready from LAN peer: %s\n  rpc-server   : %s\n  llama-server : %s\n", res.VersionTag, res.RpcServerPath, res.LlamaServerPath)
			return
		}
		backend := flagValue(rest, "--backend")
		res, err := binaries.DownloadAndInstall(binDir, backend, func(stage string, pct int) {
			fmt.Printf("\r%-68s [%3d%%]", stage, pct)
		})
		fmt.Println()
		if err != nil {
			fatalf("Auto-install failed: %v", err)
		}
		fmt.Printf("Ready: %s\n  rpc-server   : %s\n  llama-server : %s\n", res.VersionTag, res.RpcServerPath, res.LlamaServerPath)

	case "preload-binaries", "preload", "preload-depot":
		s := mgr.GetSettings()
		depotDir := s.ResolveDepotDir()
		meshOnly := hasFlag(rest, "--llamamesh-only")
		llamaOnly := hasFlag(rest, "--llama-only")
		incMesh := !llamaOnly
		incLlama := !meshOnly
		st, err := binaries.PreloadAllPlatforms(depotDir, incMesh, incLlama, func(stage string, pct int) {
			fmt.Printf("\r%-72s [%3d%%]", stage, pct)
		})
		fmt.Println()
		if err != nil {
			fatalf("Preload failed: %v", err)
		}
		prim, _, _ := sysinfo.GetLocalIPv4s()
		fmt.Printf("LAN BINARY SHARING DEPOT READY (%d files // %.1f MB in %s)\n", st.TotalFiles, st.TotalSizeMb, st.DepotDir)
		fmt.Printf("  Portal URL       : http://%s:%d/depot\n", prim, s.AgentPort)
		fmt.Printf("  Windows LAN Join : irm http://%s:%d/depot/install.ps1 | iex\n", prim, s.AgentPort)
		fmt.Printf("  macOS/Linux Join : curl -fsSL http://%s:%d/depot/install.sh | sh\n", prim, s.AgentPort)

	case "prompt":
		s := mgr.GetSettings()
		promptText, portOverride, timeoutSec := parsePromptArgs(rest)
		if promptText == "" {
			fatalf("Usage: llamamesh prompt \"Your question here\" [--port 8080] [--timeout 90]")
		}
		if portOverride > 0 {
			s.CoordinatorPort = portOverride
		}
		runSinglePrompt(s, promptText, time.Duration(timeoutSec)*time.Second)

	case "status":
		if hasFlag(rest, "--json") {
			printJson(mgr.StatusSummary())
			return
		}
		s := mgr.GetSettings()
		bins := binaries.Inspect(s.ResolveLlamaBinDir())
		loc := sysinfo.BuildLocalTelemetry(&s, false, bins.VersionTag)
		fmt.Printf("LlamaMesh v%s (%s)\n", models.Version, loc.PlatformTag)
		fmt.Printf("  Node       : %s (%s)\n", loc.NodeName, loc.PrimaryIP)
		fmt.Printf("  Tailscale  : %s\n", emptyDash(loc.TailscaleIP))
		fmt.Printf("  Memory     : %d MB free / %d MB total (Safe Worker Share: %d MB)\n", loc.AvailableRamMb, loc.TotalRamMb, loc.SafeRpcMemoryMb)
		fmt.Printf("  GPU        : %s\n", loc.GpuSummary)
		fmt.Printf("  llama.cpp  : %s\n", bins.VersionTag)
		fmt.Printf("  Settings   : %s\n", models.SettingsPath())

	case "self-update", "check-update":
		runSelfUpdateCheck()

	case "version", "--version", "-v":
		fmt.Printf("llamamesh %s (%s)\n", models.Version, sysinfo.PlatformTag())

	case "help", "--help", "-h":
		printHelp()

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printHelp()
		os.Exit(1)
	}
}

func runGui(mgr *runtime.Manager, bindAll bool, openBrowser bool) {
	s := mgr.GetSettings()
	// Single-instance guard with automatic newer-version handoff:
	// - If an older version is running, cleanly shut it down via /api/shutdown and take over.
	// - If the same (or newer) version is already running, open its Studio URL and exit cleanly.
	existingURL := fmt.Sprintf("http://127.0.0.1:%d", s.WebGuiPort)
	hc := &http.Client{Timeout: 600 * time.Millisecond}
	if resp, err := hc.Get(existingURL + "/api/status"); err == nil {
		var existing struct {
			Version string `json:"version"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&existing)
		_ = resp.Body.Close()
		if resp.StatusCode == 200 {
			if existing.Version != "" && binaries.IsNewerVersion(existing.Version, models.Version) {
				fmt.Printf("Replacing older LlamaMesh v%s with v%s...\n", existing.Version, models.Version)
				req, _ := http.NewRequest("POST", existingURL+"/api/shutdown", bytes.NewReader([]byte("{}")))
				if req != nil {
					req.Header.Set("Content-Type", "application/json")
					if sr, err := hc.Do(req); err == nil {
						_ = sr.Body.Close()
					}
				}
				// Wait up to 3s for old instance to release WebGuiPort
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					time.Sleep(150 * time.Millisecond)
					if probe, err := hc.Get(existingURL + "/api/status"); err != nil {
						break
					} else {
						_ = probe.Body.Close()
					}
				}
			} else {
				fmt.Printf("LlamaMesh Studio v%s is already running at %s (prevented duplicate instance).\n", existing.Version, existingURL)
				if openBrowser {
					sysinfo.OpenBrowser(existingURL)
				}
				return
			}
		}
	}

	if err := mgr.StartAgentServer(); err != nil {
		fmt.Fprintf(os.Stderr, "[WARN] Agent port notice: %v\n", err)
	}
	url, err := webui.StartServer(mgr, bindAll)
	if err != nil {
		fatalf("Failed starting Web Studio: %v", err)
	}
	prim, _, _ := sysinfo.GetLocalIPv4s()
	fmt.Printf("LLAMAMESH STUDIO LIVE\n")
	fmt.Printf("  Local UI   : %s\n", url)
	if bindAll {
		fmt.Printf("  LAN UI     : http://%s:%d\n", prim, s.WebGuiPort)
	}
	fmt.Printf("  Agent/UDP  : :%d (TCP) / :%d (UDP Discovery)\n", s.AgentPort, s.DiscoveryPort)
	fmt.Println("  Press Ctrl+C or use the system tray / Quit button to stop cleanly.")
	tray.Start(url, func() {
		mgr.Shutdown()
		os.Exit(0)
	})
	if openBrowser {
		sysinfo.OpenBrowser(url)
	}
	select {}
}

func runJoinWorker(mgr *runtime.Manager, args []string) {
	if hasFlag(args, "--daemon") || hasFlag(args, "--background") {
		spawnBackgroundDaemon("join", stripDaemonFlags(args), "worker.log")
		return
	}
	s := mgr.GetSettings()
	if pin := flagValue(args, "--pin"); pin != "" {
		s.AuthPin = pin
	}
	if hasFlag(args, "--no-mem-cap") || hasFlag(args, "--unrestricted") {
		s.UnrestrictedMemory = true
	}
	if memStr := flagValue(args, "--mem"); memStr != "" {
		if mb, err := strconv.ParseInt(memStr, 10, 64); err == nil {
			if mb <= 0 {
				s.UnrestrictedMemory = true
				s.WorkerMaxMemoryMb = 0
			} else {
				s.UnrestrictedMemory = false
				s.WorkerMaxMemoryMb = mb
			}
		}
	}
	if ratioStr := flagValue(args, "--ratio"); ratioStr != "" {
		if r, err := strconv.ParseFloat(ratioStr, 64); err == nil && r > 0 {
			s.WorkerShareRatio = r
		}
	}
	if dev := flagValue(args, "--device"); dev != "" {
		s.RpcDevice = dev
	}
	if extra := flagValue(args, "--extra"); extra != "" {
		s.ExtraWorkerArgs = extra
	}
	s.NodeRole = "worker"
	_ = mgr.UpdateSettings(s)

	if !sysinfo.HasWindowsFirewallRules() {
		fmt.Println("[WARN] Windows Firewall inbound rules for LlamaMesh (ports 50050-50052) are not active yet.")
		fmt.Println("       Run 'llamamesh doctor --fix' so other computers on your LAN/Tailscale can discover this worker.")
	}

	if err := mgr.StartAgentServer(); err != nil {
		fmt.Fprintf(os.Stderr, "[WARN] Agent listener notice: %v\n", err)
	}
	fmt.Println("Starting LlamaMesh Worker (auto-downloading llama.cpp if needed)...")
	if err := mgr.StartWorker(true); err != nil {
		fatalf("Worker failed: %v", err)
	}
	writePidFile(filepath.Join(models.PortableRoot(), "worker.pid"), os.Getpid())
	defer removePidFile(filepath.Join(models.PortableRoot(), "worker.pid"))

	prim, ts, _ := sysinfo.GetLocalIPv4s()
	_, avail := sysinfo.GetMemoryMb()
	safe := sysinfo.ComputeSafeRpcMemoryMb(avail, &s)
	fmt.Println("WORKER ONLINE -- BROADCASTING TO MESH AUTOMATICALLY")
	fmt.Printf("  Node Name  : %s\n", s.NodeName)
	fmt.Printf("  LAN RPC    : %s:%d\n", prim, s.RpcPort)
	if ts != "" {
		fmt.Printf("  Tailscale  : %s:%d\n", ts, s.RpcPort)
	}
	fmt.Printf("  Shared RAM : %d MB (leaves OS cushion)\n", safe)
	fmt.Println("  Any Coordinator on your network will discover this machine automatically. Press Ctrl+C to leave.")
	select {}
}

func runUpCoordinator(mgr *runtime.Manager, args []string) {
	if hasFlag(args, "--daemon") || hasFlag(args, "--background") {
		spawnBackgroundDaemon("up", stripDaemonFlags(args), "coordinator.log")
		return
	}
	s := mgr.GetSettings()
	modelOverride := flagValue(args, "-m")
	if modelOverride == "" {
		modelOverride = flagValue(args, "--model")
	}
	if hasFlag(args, "--mesh") || hasFlag(args, "--force-mesh") {
		s.RoutingMode = "always-mesh"
	} else if hasFlag(args, "--local") {
		s.RoutingMode = "local-only"
	} else if mode := flagValue(args, "--mode"); mode != "" {
		s.RoutingMode = mode
	}
	if pStr := flagValue(args, "--port"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p < 65536 {
			s.CoordinatorPort = p
		}
	}
	if ctxStr := flagValue(args, "--ctx"); ctxStr != "" {
		if c, err := strconv.Atoi(ctxStr); err == nil && c >= 0 {
			s.Inference.ContextSize = c
		}
	}
	if kv := flagValue(args, "--kv"); kv != "" {
		s.Inference.KvCacheTypeK = kv
		s.Inference.KvCacheTypeV = kv
	}
	if ts := flagValue(args, "--ts"); ts != "" {
		s.CustomTensorSplit = ts
	}
	if nglStr := flagValue(args, "-ngl"); nglStr != "" {
		if ngl, err := strconv.Atoi(nglStr); err == nil && ngl >= 0 {
			s.Inference.GpuLayers = ngl
		}
	}
	if tStr := flagValue(args, "--threads"); tStr != "" {
		if th, err := strconv.Atoi(tStr); err == nil && th > 0 {
			s.Inference.Threads = th
		}
	}
	if extra := flagValue(args, "--extra"); extra != "" {
		s.ExtraServerArgs = extra
	}
	s.NodeRole = "coordinator"
	s.RoleEpochUnix = time.Now().UnixMilli()
	_ = mgr.UpdateSettings(s)

	binDir := s.ResolveLlamaBinDir()
	bins := binaries.Inspect(binDir)
	if bins.LlamaServerPath == "" {
		fmt.Println("llama-server missing -- auto-installing official llama.cpp release...")
		if _, err := binaries.DownloadAndInstall(binDir, "", func(st string, pct int) {
			fmt.Printf("\r%-65s [%3d%%]", st, pct)
		}); err != nil {
			fmt.Println()
			fatalf("Auto-install failed: %v", err)
		}
		fmt.Println()
	}

	_ = mgr.StartAgentServer()
	fmt.Println("Scanning LAN & Tailscale for Mesh Workers...")
	workers := mgr.Discovery.ActiveScan(&s)
	fmt.Printf("Found %d remote worker(s).\n", len(workers))

	if err := mgr.StartCoordinator(modelOverride); err != nil {
		fatalf("Coordinator failed: %v", err)
	}
	writePidFile(filepath.Join(models.PortableRoot(), "coordinator.pid"), os.Getpid())
	defer removePidFile(filepath.Join(models.PortableRoot(), "coordinator.pid"))
	activeSettings := mgr.GetSettings()
	url, _ := webui.StartServer(mgr, false)
	prim, _, _ := sysinfo.GetLocalIPv4s()
	fmt.Println("COORDINATOR SERVING DISTRIBUTED CLUSTER")
	fmt.Printf("  OpenAI API : http://%s:%d/v1\n", prim, activeSettings.CoordinatorPort)
	fmt.Printf("  llama.cpp  : http://127.0.0.1:%d\n", activeSettings.CoordinatorPort)
	if url != "" {
		fmt.Printf("  Web Studio : %s\n", url)
	}
	fmt.Println("  Press Ctrl+C to stop cluster.")
	select {}
}

func runPlan(mgr *runtime.Manager, args []string) {
	s := mgr.GetSettings()
	if hasFlag(args, "--mesh") || hasFlag(args, "--force-mesh") {
		s.RoutingMode = "always-mesh"
	} else if hasFlag(args, "--local") {
		s.RoutingMode = "local-only"
	} else if mode := flagValue(args, "--mode"); mode != "" {
		s.RoutingMode = mode
	}
	if pStr := flagValue(args, "--port"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p < 65536 {
			s.CoordinatorPort = p
		}
	}
	bins := binaries.Inspect(s.ResolveLlamaBinDir())
	local := sysinfo.BuildLocalTelemetry(&s, false, bins.VersionTag)
	workers := mgr.Discovery.ActiveScan(&s)
	list := gguf.ScanDirectories(runtime.AllModelDirs(&s), false)

	var chosen *models.GgufModelInfo
	if mp := flagValue(args, "-m"); mp != "" {
		if info, ok := gguf.InspectFile(mp); ok {
			chosen = &info
		}
	} else if len(list) > 0 {
		chosen = gguf.PickDefaultChatModel(list)
	}

	exe := bins.LlamaServerPath
	if exe == "" {
		exe = "llama-server"
	}
	plan := gguf.BuildPlan(chosen, &s, local, workers, exe)
	if hasFlag(args, "--json") {
		printJson(plan)
		return
	}
	if chosen == nil {
		fmt.Println("No .gguf model specified or found in models/ directory. Pass -m path/to/model.gguf.")
		return
	}
	fmt.Printf("CLUSTER MEMORY PLAN // %s (%.2f GB)\n", chosen.FileName, chosen.SizeGb)
	fmt.Printf("  Required   : %d MB (Weights %d MB + KV %d MB + Overhead %d MB)\n",
		plan.RequiredTotalMb, plan.WeightsMb, plan.KvCacheMb, plan.ComputeOverheadMb)
	fmt.Printf("  Safe Pool  : %d MB (Fits: %v | %s %.1f%% | Score: %d/100 | Est: ~%.1f tok/s)\n",
		plan.TotalClusterMb, plan.Fits, plan.FitLevel, plan.MemUtilizationPct, plan.FitScore, plan.EstimatedTps)
	for _, a := range plan.Allocations {
		fmt.Printf("  Slice      : %-26s | %-20s | %5d MB (%.1f%%)\n", a.Name, a.Endpoint, a.ContributedMb, a.SplitPercent)
	}
	fmt.Printf("  Command    : %s\n", plan.ResolvedCommandLine)
	for _, w := range plan.Warnings {
		fmt.Printf("  WARNING    : %s\n", w)
	}
	for _, sg := range plan.Suggestions {
		fmt.Printf("  TIP        : %s\n", sg)
	}
}

func parsePromptArgs(args []string) (prompt string, port int, timeoutSec int) {
	timeoutSec = 90
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.EqualFold(a, "--port") && i+1 < len(args) {
			if p, err := strconv.Atoi(args[i+1]); err == nil && p > 0 && p < 65536 {
				port = p
			}
			i++
			continue
		}
		if strings.EqualFold(a, "--timeout") && i+1 < len(args) {
			if t, err := strconv.Atoi(args[i+1]); err == nil && t > 0 {
				timeoutSec = t
			}
			i++
			continue
		}
		words = append(words, a)
	}
	return strings.TrimSpace(strings.Join(words, " ")), port, timeoutSec
}

func sendPromptWithRetry(endpoint string, prompt string, temperature float64, maxWait time.Duration, pollInterval time.Duration, onWaiting func()) (string, time.Duration, error) {
	if maxWait <= 0 {
		maxWait = 90 * time.Second
	}
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	payload, _ := json.Marshal(map[string]any{
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"temperature": temperature,
	})
	client := &http.Client{Timeout: 3 * time.Minute}
	deadline := time.Now().Add(maxWait)
	dialDeadline := time.Now().Add(20 * time.Second)
	if dialDeadline.After(deadline) {
		dialDeadline = deadline
	}
	notified := false
	for {
		t0 := time.Now()
		resp, err := client.Post(endpoint, "application/json", bytes.NewReader(payload))
		if err != nil {
			if time.Now().Before(dialDeadline) {
				if !notified && onWaiting != nil {
					notified = true
					onWaiting()
				}
				time.Sleep(pollInterval)
				continue
			}
			return "", 0, err
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusServiceUnavailable &&
			(strings.Contains(strings.ToLower(string(raw)), "loading model") || strings.Contains(strings.ToLower(string(raw)), "unavailable_error")) {
			if time.Now().Before(deadline) {
				if !notified && onWaiting != nil {
					notified = true
					onWaiting()
				}
				time.Sleep(pollInterval)
				continue
			}
			return "", 0, fmt.Errorf("model still loading after %v: %s", maxWait, strings.TrimSpace(string(raw)))
		}

		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
			return "", 0, fmt.Errorf("unexpected response (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return out.Choices[0].Message.Content, time.Since(t0), nil
	}
}

func runSinglePrompt(s models.ClusterSettings, prompt string, maxWait time.Duration) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", s.CoordinatorPort)
	text, elapsed, err := sendPromptWithRetry(endpoint, prompt, s.Inference.Temperature, maxWait, time.Second, func() {
		fmt.Fprintln(os.Stderr, "[LlamaMesh] Waiting for model to finish loading...")
	})
	if err != nil {
		fatalf("Prompt failed on 127.0.0.1:%d: %v", s.CoordinatorPort, err)
	}
	fmt.Println(text)
	fmt.Printf("\n[Completed in %.2fs]\n", elapsed.Seconds())
}

func runWizard(mgr *runtime.Manager) {
	reader := bufio.NewReader(os.Stdin)
	for {
		s := mgr.GetSettings()
		bins := binaries.Inspect(s.ResolveLlamaBinDir())
		depot := binaries.InspectDepot(s.ResolveDepotDir())
		prim, ts, _ := sysinfo.GetLocalIPv4s()
		_, avail := sysinfo.GetMemoryMb()

		fmt.Println("================================================================")
		fmt.Printf(" LLAMAMESH v%s // ZERO-CONFIG LLAMA.CPP RPC CLUSTER WIZARD\n", models.Version)
		fmt.Println("================================================================")
		fmt.Printf(" Node: %s | LAN: %s | Tailscale: %s | Free RAM: %d MB\n", s.NodeName, prim, emptyDash(ts), avail)
		fmt.Printf(" llama.cpp: %s | LAN Depot: %d file(s) (%.1f MB) | Routing: %s\n", bins.VersionTag, depot.TotalFiles, depot.TotalSizeMb, s.RoutingMode)
		fmt.Println("----------------------------------------------------------------")
		fmt.Println(" [1] Open Visual Web Studio GUI (Recommended for Beginners)")
		fmt.Println(" [2] Join Mesh as Worker (Share this computer's RAM in 1 click)")
		fmt.Println(" [3] Start Coordinator & Host Model (Auto-discover all workers)")
		fmt.Println(" [4] Scan LAN & Tailscale for Active Workers")
		fmt.Println(" [5] Auto-Install or Update Official llama.cpp Binaries")
		fmt.Println(" [6] Preload All OS Binaries (Offline LAN Binary Sharing Depot)")
		fmt.Println(" [7] Hugging Face GGUF Hub (Search, Pull, or Auto-Link Folders)")
		fmt.Println(" [8] Cluster Memory Plan & Benchmark / Prompt Test")
		fmt.Println(" [9] Engine & Memory Settings (Routing, RAM Cap, Ctx, KV Cache)")
		fmt.Println(" [10] Run Cluster Doctor & Auto-Fix Firewall / Setup")
		fmt.Println(" [0] Exit")
		fmt.Print("\nSelect option [0-10]: ")

		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		switch strings.TrimSpace(line) {
		case "1":
			runGui(mgr, false, true)
			return
		case "2":
			runJoinWorker(mgr, nil)
			return
		case "3":
			runUpCoordinator(mgr, nil)
			return
		case "4":
			nodes := mgr.Discovery.ActiveScan(&s)
			fmt.Printf("\nDiscovered %d remote worker(s):\n", len(nodes))
			for _, n := range nodes {
				fmt.Printf(" - %s (%s:%d) | Safe RAM: %d MB | RPC Reachable: %v\n",
					n.NodeName, n.PrimaryIP, n.RpcPort, n.SafeRpcMemoryMb, n.RpcPortReachable)
			}
			fmt.Println()
		case "5":
			_, err := binaries.DownloadAndInstall(s.ResolveLlamaBinDir(), "", func(st string, pct int) {
				fmt.Printf("\r%-65s [%3d%%]", st, pct)
			})
			fmt.Println()
			if err != nil {
				fmt.Printf("Error: %v\n\n", err)
			} else {
				fmt.Printf("llama.cpp installed successfully.\n\n")
			}
		case "6":
			fmt.Println("\nLAN Depot: [a] Preload LlamaMesh Binaries  [b] Preload ALL llama.cpp Engines  [c] Preload Both  [d] View Downloaded Files")
			fmt.Print("Choose [a/b/c/d]: ")
			sub, _ := reader.ReadString('\n')
			switch strings.ToLower(strings.TrimSpace(sub)) {
			case "a", "b", "c":
				incMesh := strings.TrimSpace(strings.ToLower(sub)) != "b"
				incLlama := strings.TrimSpace(strings.ToLower(sub)) != "a"
				st, err := binaries.PreloadAllPlatforms(s.ResolveDepotDir(), incMesh, incLlama, func(stage string, pct int) {
					fmt.Printf("\r%-72s [%3d%%]", stage, pct)
				})
				fmt.Println()
				if err != nil {
					fmt.Printf("Preload failed: %v\n\n", err)
				} else {
					fmt.Printf("LAN BINARY SHARING DEPOT READY (%d files // %.1f MB)\n", st.TotalFiles, st.TotalSizeMb)
					fmt.Printf("  Portal URL       : http://%s:%d/depot\n", prim, s.AgentPort)
					fmt.Printf("  Windows LAN Join : irm http://%s:%d/depot/install.ps1 | iex\n", prim, s.AgentPort)
					fmt.Printf("  macOS/Linux Join : curl -fsSL http://%s:%d/depot/install.sh | sh\n\n", prim, s.AgentPort)
				}
			case "d":
				st := binaries.InspectDepot(s.ResolveDepotDir())
				fmt.Printf("\nDOWNLOADED DEPOT FILES (%d files // %.1f MB in %s):\n", st.TotalFiles, st.TotalSizeMb, st.DepotDir)
				for _, f := range st.LlamaMeshFiles {
					fmt.Printf("  [llamamesh] %-44s %.1f MB\n", f.Name, f.SizeMb)
				}
				for _, f := range st.LlamaCppFiles {
					fmt.Printf("  [llama.cpp] %-44s %.1f MB\n", f.Name, f.SizeMb)
				}
				fmt.Println()
			}
		case "7":
			fmt.Println("\nModels Hub: [a] Search HF GGUF  [b] Pull owner/repo[:quant] or URL  [c] Auto-Link LM Studio/Downloads")
			fmt.Print("Choose [a/b/c]: ")
			sub, _ := reader.ReadString('\n')
			switch strings.ToLower(strings.TrimSpace(sub)) {
			case "a":
				fmt.Print("Search query (blank = trending): ")
				q, _ := reader.ReadString('\n')
				res, err := hub.SearchHuggingFaceGguf(strings.TrimSpace(q), 10)
				if err != nil {
					fmt.Printf("Search error: %v\n\n", err)
				} else {
					for i, r := range res {
						fmt.Printf(" [%2d] %-45s (%d downloads)\n", i+1, r.ID, r.Downloads)
					}
					fmt.Printf("Tip: Run 'llamamesh files <owner/repo>' or pull via option [7]->[b].\n\n")
				}
			case "b":
				fmt.Print("Target (preset ID, owner/repo[:Q4_K_M], or .gguf URL): ")
				tgt, _ := reader.ReadString('\n')
				tgt = strings.TrimSpace(tgt)
				if tgt != "" {
					dest, err := hub.DownloadGguf(tgt, s.ResolveModelsDir(), func(stage string, pct int) {
						fmt.Printf("\r%-72s [%3d%%]", stage, pct)
					})
					fmt.Println()
					if err != nil {
						fmt.Printf("Pull error: %v\n\n", err)
					} else {
						fmt.Printf("Saved: %s\n\n", dest)
					}
				}
			case "c":
				added, err := mgr.AutoImportExternalModelDirs()
				if err != nil {
					fmt.Printf("Import error: %v\n\n", err)
				} else {
					fmt.Printf("Linked %d external GGUF folder(s).\n\n", len(added))
				}
			}
		case "8":
			fmt.Println("\nCluster Tools: [a] Memory Fit Plan  [b] Run Benchmark  [c] Send Prompt")
			fmt.Print("Choose [a/b/c]: ")
			sub, _ := reader.ReadString('\n')
			switch strings.ToLower(strings.TrimSpace(sub)) {
			case "a":
				runPlan(mgr, nil)
				fmt.Println()
			case "b":
				res, err := mgr.RunBenchmark()
				if err != nil {
					fmt.Printf("Benchmark error: %v\n\n", err)
				} else {
					printJson(res)
					fmt.Println()
				}
			case "c":
				fmt.Print("Prompt: ")
				p, _ := reader.ReadString('\n')
				p = strings.TrimSpace(p)
				if p != "" {
					runSinglePrompt(s, p, 90*time.Second)
					fmt.Println()
				}
			}
		case "9":
			fmt.Printf("\nCurrent Settings: Routing=%s | ShareRatio=%.2f | MaxMemMB=%d | Unrestricted=%v | Ctx=%d | KV=%s/%s\n",
				s.RoutingMode, s.WorkerShareRatio, s.WorkerMaxMemoryMb, s.UnrestrictedMemory, s.Inference.ContextSize, s.Inference.KvCacheTypeK, s.Inference.KvCacheTypeV)
			fmt.Print("Routing mode [smart / always-mesh / local-only] (Enter to keep): ")
			if v, _ := reader.ReadString('\n'); strings.TrimSpace(v) != "" {
				s.RoutingMode = strings.TrimSpace(v)
			}
			fmt.Print("Worker RAM MB (0 = auto ratio, -1 = unrestricted, Enter to keep): ")
			if v, _ := reader.ReadString('\n'); strings.TrimSpace(v) != "" {
				if mb, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
					if mb < 0 {
						s.UnrestrictedMemory = true
						s.WorkerMaxMemoryMb = 0
					} else {
						s.UnrestrictedMemory = false
						s.WorkerMaxMemoryMb = mb
					}
				}
			}
			fmt.Print("Context size (-c, e.g. 4096, 8192, 0=max, Enter to keep): ")
			if v, _ := reader.ReadString('\n'); strings.TrimSpace(v) != "" {
				if c, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && c >= 0 {
					s.Inference.ContextSize = c
				}
			}
			fmt.Print("KV cache type (f16, q8_0, q4_0, Enter to keep): ")
			if v, _ := reader.ReadString('\n'); strings.TrimSpace(v) != "" {
				kv := strings.TrimSpace(v)
				s.Inference.KvCacheTypeK = kv
				s.Inference.KvCacheTypeV = kv
			}
			if err := mgr.UpdateSettings(s); err != nil {
				fmt.Printf("Save error: %v\n\n", err)
			} else {
				fmt.Printf("Settings saved.\n\n")
			}
		case "10":
			items := doctor.Run(mgr, true)
			fmt.Println()
			for _, it := range items {
				fmt.Printf(" [%-4s] %s: %s\n", it.Status, it.Title, it.Detail)
			}
			fmt.Println()
		case "0", "q", "quit", "exit":
			return
		}
	}
}

func printHelp() {
	fmt.Printf(`LlamaMesh v%s -- Beginner-friendly cross-platform llama.cpp RPC cluster orchestrator

USAGE:
  llamamesh                       Launch interactive Beginner Terminal Wizard (or GUI on double-click)
  llamamesh gui [--bind-all]      Open visual Web Studio GUI in default browser
  llamamesh join [--daemon]       Share this computer as an auto-discovered RPC Worker (--daemon survives SSH exit)
  llamamesh up [--mesh] [--port]  Auto-discover workers, calculate tensor-split, and serve GGUF (--daemon for background)
  llamamesh stop                  Stop any background LlamaMesh Worker or Coordinator processes on this machine
  llamamesh discover [--json]     Scan LAN and Tailscale for active workers and raw RPC nodes
  llamamesh models [--json]       List local GGUF models across models/ and linked zero-copy folders
  llamamesh search [query]        Search live Hugging Face GGUF repositories sorted by downloads
  llamamesh files <owner/repo>    Inspect .gguf quantizations, sizes, and Cluster RAM Fit for a Hugging Face repo
  llamamesh pull <target>         Pull preset, owner/repo[:Q4_K_M], or direct Hugging Face .gguf URL (resumable)
  llamamesh import-dirs           Zero-copy link existing GGUF folders (LM Studio, Downloads, F:\llms, etc.)
  llamamesh export-catalog        Export GGUF catalog (--format txt|csv|md|json)
  llamamesh plan [--mesh] [-m f]  Check if a model fits in pooled RAM and preview exact CLI flags
  llamamesh bench                 Benchmark active cluster tokens/sec and latency
  llamamesh doctor [--fix]        Run 8 pre-flight checks and auto-fix firewall / missing binaries
  llamamesh install-llama         Auto-download latest official llama.cpp (--from-peer <ip> for offline LAN)
  llamamesh preload-binaries      Pre-cache all Windows/macOS/Linux binaries for offline LAN peer sharing
  llamamesh self-update           Check github.com/r0bledas/LlamaMesh for newer LlamaMesh releases
  llamamesh prompt "<text>"       Send a completion prompt to the active Coordinator
  llamamesh status [--json]       Show local node hardware, IPs, and binary status
`, models.Version)
}

func stripDaemonFlags(args []string) []string {
	var out []string
	for _, a := range args {
		if !strings.EqualFold(a, "--daemon") && !strings.EqualFold(a, "--background") {
			out = append(out, a)
		}
	}
	return out
}

func spawnBackgroundDaemon(subcmd string, args []string, logName string) {
	exe, err := os.Executable()
	if err != nil {
		fatalf("Cannot resolve executable path: %v", err)
	}
	root := models.PortableRoot()
	logPath := filepath.Join(root, logName)
	fullArgs := append([]string{subcmd}, args...)

	if goruntime.GOOS == "windows" {
		var quoted []string
		for _, a := range fullArgs {
			if strings.ContainsAny(a, " \t\"") {
				quoted = append(quoted, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
			} else {
				quoted = append(quoted, a)
			}
		}
		cmdStr := fmt.Sprintf(`cmd.exe /c ""%s" %s > "%s" 2>&1"`, exe, strings.Join(quoted, " "), logPath)
		escapedCmd := strings.ReplaceAll(cmdStr, `'`, `''`)
		escapedDir := strings.ReplaceAll(root, `'`, `''`)
		ps := fmt.Sprintf(`$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = '%s'; CurrentDirectory = '%s' }; if ($r.ReturnValue -ne 0) { exit 1 }; Write-Output $r.ProcessId`, escapedCmd, escapedDir)
		out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput()
		if err != nil {
			fatalf("Failed starting detached Windows daemon: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		fmt.Printf("Started detached LlamaMesh %s daemon (PID %s).\n  Log file : %s\n  Stop cmd : llamamesh stop\n", subcmd, strings.TrimSpace(string(out)), logPath)
		return
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		fatalf("Cannot open log file %s: %v", logPath, err)
	}
	cmd := exec.Command(exe, fullArgs...)
	cmd.Dir = root
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		fatalf("Failed starting background daemon: %v", err)
	}
	fmt.Printf("Started background LlamaMesh %s daemon (PID %d).\n  Log file : %s\n  Stop cmd : llamamesh stop\n", subcmd, cmd.Process.Pid, logPath)
}

func writePidFile(path string, pid int) {
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0644)
}

func readPidFile(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func removePidFile(path string) {
	_ = os.Remove(path)
}

func runStopDaemons() {
	myPid := os.Getpid()
	root := models.PortableRoot()
	var stopped []string

	// 1. Kill tracked daemon PIDs first so wrappers cannot respawn child servers.
	for _, name := range []string{"coordinator.pid", "worker.pid"} {
		pPath := filepath.Join(root, name)
		pid := readPidFile(pPath)
		removePidFile(pPath)
		if pid > 0 && pid != myPid {
			if proc, err := os.FindProcess(pid); err == nil {
				if err := proc.Kill(); err == nil {
					stopped = append(stopped, fmt.Sprintf("Stopped %s (PID %d)", strings.TrimSuffix(name, ".pid"), pid))
				}
			}
		}
	}

	if goruntime.GOOS == "windows" {
		// Kill any llamamesh* CLI/daemon binaries first (handles release names like llamamesh-v1.0.6-windows-amd64.exe),
		// excluding this process and the desktop launcher, then kill llama.cpp child processes.
		ps := fmt.Sprintf(`
$me = %d
$daemons = Get-Process -Name 'llamamesh*' -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne $me -and $_.ProcessName -notlike '*Desktop*' }
foreach ($p in $daemons) {
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
  Write-Output ("Stopped " + $p.ProcessName + " (PID " + $p.Id + ")")
}
if ($daemons) { Start-Sleep -Milliseconds 250 }
$children = Get-Process -Name ggml-rpc-server,rpc-server,llama-server -ErrorAction SilentlyContinue
foreach ($c in $children) {
  Stop-Process -Id $c.Id -Force -ErrorAction SilentlyContinue
  Write-Output ("Stopped " + $c.ProcessName + " (PID " + $c.Id + ")")
}
`, myPid)
		out, _ := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput()
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				stopped = append(stopped, line)
			}
		}
		if len(stopped) == 0 {
			fmt.Println("No running LlamaMesh background processes found.")
		} else {
			for _, line := range stopped {
				fmt.Println(line)
			}
		}
		return
	}

	// Unix/macOS: stop sibling llamamesh daemons first, then llama.cpp child processes.
	out, _ := exec.Command("pgrep", "-f", "llamamesh.*(up|join|worker|serve)").Output()
	for _, tok := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(tok); err == nil && pid > 0 && pid != myPid {
			if proc, err := os.FindProcess(pid); err == nil {
				if proc.Kill() == nil {
					stopped = append(stopped, fmt.Sprintf("Stopped llamamesh daemon (PID %d)", pid))
				}
			}
		}
	}
	time.Sleep(200 * time.Millisecond)
	for _, name := range []string{"ggml-rpc-server", "rpc-server", "llama-server"} {
		_ = exec.Command("pkill", "-f", name).Run()
	}
	if len(stopped) > 0 {
		for _, line := range stopped {
			fmt.Println(line)
		}
	}
	fmt.Println("Stopped LlamaMesh worker/coordinator processes.")
}

func isInteractiveStdin() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if strings.EqualFold(a, flag) {
			return true
		}
	}
	return false
}

func flagValue(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if strings.EqualFold(args[i], flag) {
			return args[i+1]
		}
	}
	return ""
}

func printJson(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func emptyDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func runSelfUpdateCheck() {
	fmt.Printf("Current version: LlamaMesh v%s (%s)\n", models.Version, sysinfo.PlatformTag())
	fmt.Println("Checking https://api.github.com/repos/r0bledas/LlamaMesh/releases/latest ...")
	client := &http.Client{Timeout: 10 * time.Second}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/r0bledas/LlamaMesh/releases/latest", nil)
	req.Header.Set("User-Agent", "LlamaMesh/"+models.Version)
	resp, err := client.Do(req)
	if err != nil {
		fatalf("Could not reach GitHub API: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		fmt.Println("You are running the latest build (no newer release published yet).")
		return
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if json.NewDecoder(resp.Body).Decode(&rel) != nil || rel.TagName == "" {
		fmt.Println("You are up to date.")
		return
	}
	cleanTag := strings.TrimPrefix(rel.TagName, "v")
	if cleanTag == models.Version {
		fmt.Printf("Up to date (v%s).\n", models.Version)
	} else {
		fmt.Printf("New release available: %s -> %s\n", rel.TagName, rel.HTMLURL)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ERROR: "+format+"\n", args...)
	os.Exit(1)
}
