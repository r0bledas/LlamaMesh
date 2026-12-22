package webui

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/binaries"
	"github.com/r0bledas/LlamaMesh/internal/doctor"
	"github.com/r0bledas/LlamaMesh/internal/gguf"
	"github.com/r0bledas/LlamaMesh/internal/hub"
	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/runtime"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

//go:embed ui.html
var embeddedHtml []byte

func StartServer(mgr *runtime.Manager, bindAll bool) (string, error) {
	s := mgr.GetSettings()
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(embeddedHtml)
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJson(w, 200, mgr.StatusSummary())
	})

	mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
		writeJson(w, 200, map[string]any{
			"coordinator": mgr.CoordLogs.Snapshot(),
			"worker":      mgr.WorkerLogs.Snapshot(),
		})
	})

	mux.HandleFunc("/api/logs/clear", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch strings.ToLower(strings.TrimSpace(req.Target)) {
		case "coordinator":
			mgr.CoordLogs.Clear()
		case "worker":
			mgr.WorkerLogs.Clear()
		default:
			mgr.CoordLogs.Clear()
			mgr.WorkerLogs.Clear()
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/models/rescan", func(w http.ResponseWriter, r *http.Request) {
		gguf.InvalidateInspectCache()
		cur := mgr.GetSettings()
		list := gguf.ScanDirectories(runtime.AllModelDirs(&cur), false)
		writeJson(w, 200, map[string]any{"ok": true, "count": len(list)})
	})

	mux.HandleFunc("/api/role", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		var req struct {
			Role        string `json:"role"`
			TargetHost  string `json:"targetHost"`
			StartEngine bool   `json:"startEngine"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if err := mgr.SetRole(req.Role, req.TargetHost, req.StartEngine); err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true, "role": mgr.GetSettings().EffectiveRole()})
	})

	mux.HandleFunc("/api/portable-mode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		var req struct {
			Enable bool `json:"enable"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		root, err := models.SetExePortableMode(req.Enable, mgr.GetSettings())
		if err != nil {
			writeJson(w, 400, map[string]string{"error": "Portable folder next to binary is unavailable when running from Downloads, Desktop, Temp, or inside a macOS .app bundle — move the binary to a dedicated folder first."})
			return
		}
		binaries.InvalidateInspectCache()
		gguf.InvalidateInspectCache()
		writeJson(w, 200, map[string]any{
			"ok":                true,
			"activeRoot":        root,
			"exePortableActive": models.IsExePortableActive(),
		})
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 200, mgr.GetSettings())
			return
		}
		var next models.ClusterSettings
		if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if err := mgr.UpdateSettings(next); err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	handleInstallLlama := func(w http.ResponseWriter, r *http.Request) {
		if err := mgr.TriggerAsyncDownload(""); err != nil {
			writeJson(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	}
	mux.HandleFunc("/api/install-llama", handleInstallLlama)
	mux.HandleFunc("/api/download-llama", handleInstallLlama)

	mux.HandleFunc("/api/preload-depot", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"` // "llamamesh", "llama.cpp", or "all"
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		incMesh, incLlama := true, true
		switch req.Target {
		case "llamamesh":
			incMesh, incLlama = true, false
		case "llama.cpp", "llama":
			incMesh, incLlama = false, true
		}
		if err := mgr.TriggerAsyncDepotPreloadTarget(incMesh, incLlama); err != nil {
			writeJson(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/downloads/cancel", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		n := mgr.CancelDownload(req.ID)
		writeJson(w, 200, map[string]any{"ok": true, "cancelled": n})
	})

	mux.HandleFunc("/api/downloads/clear", func(w http.ResponseWriter, r *http.Request) {
		mgr.ClearFinishedDownloads()
		writeJson(w, 200, map[string]any{"ok": true})
	})

	binaries.RegisterDepotRoutes(mux, s.ResolveDepotDir())

	mux.HandleFunc("/api/pull-model", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Target == "" {
			writeJson(w, 400, map[string]string{"error": "Specify preset ID, owner/repo[:quant], or .gguf URL"})
			return
		}
		if err := mgr.TriggerAsyncModelPull(req.Target); err != nil {
			writeJson(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/hf/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		sortBy := r.URL.Query().Get("sort")
		res, err := hub.SearchHuggingFaceGgufSorted(q, sortBy, 24)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"results": res})
	})

	mux.HandleFunc("/api/hf/repo", func(w http.ResponseWriter, r *http.Request) {
		repo := r.URL.Query().Get("repo")
		if repo == "" {
			writeJson(w, 400, map[string]string{"error": "Missing repo query parameter (owner/repo)"})
			return
		}
		details, err := hub.FetchRepoDetails(repo)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, details)
	})

	mux.HandleFunc("/api/hf/files", func(w http.ResponseWriter, r *http.Request) {
		repo := r.URL.Query().Get("repo")
		if repo == "" {
			writeJson(w, 400, map[string]string{"error": "Missing repo query parameter (owner/repo)"})
			return
		}
		files, err := hub.ListRepoGgufFiles(repo)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"repo": repo, "files": files})
	})

	mux.HandleFunc("/api/import-external-dirs", func(w http.ResponseWriter, r *http.Request) {
		added, err := mgr.AutoImportExternalModelDirs()
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true, "added": added})
	})

	mux.HandleFunc("/api/provision-worker", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Host      string `json:"host"`
			AgentPort int    `json:"agentPort"`
			Source    string `json:"source"` // "depot" (default) or "github"
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if err := mgr.ProvisionRemoteWorker(req.Host, req.AgentPort, mgr.GetSettings().AuthPin, req.Source); err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/benchmark", func(w http.ResponseWriter, r *http.Request) {
		res, err := mgr.RunBenchmark()
		if err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, res)
	})

	startLocalWorker := func(w http.ResponseWriter, r *http.Request) {
		installing, err := mgr.StartWorkerFromUI()
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{
			"ok":               true,
			"installingEngine": installing,
			"rpcPort":          mgr.GetSettings().RpcPort,
		})
	}
	stopLocalWorker := func(w http.ResponseWriter, r *http.Request) {
		mgr.StopWorker()
		writeJson(w, 200, map[string]any{"ok": true})
	}
	mux.HandleFunc("/api/local-worker/start", startLocalWorker)
	mux.HandleFunc("/api/local-worker/stop", stopLocalWorker)
	mux.HandleFunc("/api/worker/start", startLocalWorker)
	mux.HandleFunc("/api/worker/stop", stopLocalWorker)

	mux.HandleFunc("/api/remote-worker", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Host      string `json:"host"`
			AgentPort int    `json:"agentPort"`
			Start     bool   `json:"start"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if err := mgr.WakeRemoteWorker(req.Host, req.AgentPort, mgr.GetSettings().AuthPin, req.Start); err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/coordinator/start", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ModelPath string `json:"modelPath"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := mgr.StartCoordinator(req.ModelPath); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/coordinator/stop", func(w http.ResponseWriter, r *http.Request) {
		mgr.StopCoordinator()
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		cur := mgr.GetSettings()
		nodes := mgr.Discovery.ActiveScan(&cur)
		writeJson(w, 200, nodes)
	})

	mux.HandleFunc("/api/network/direct-cable", func(w http.ResponseWriter, r *http.Request) {
		cur := mgr.GetSettings()
		directIP := sysinfo.GetDirectEthernetIP()
		arpAll := sysinfo.GetArpNeighborIPs()
		var linkLocalPeers []string
		for _, ip := range arpAll {
			if sysinfo.IsLinkLocalIPString(ip) && ip != directIP {
				linkLocalPeers = append(linkLocalPeers, ip)
			}
		}

		type wiredAdapter struct {
			Name  string   `json:"name"`
			IPv4s []string `json:"ipv4s"`
		}
		var wiredAdapters []wiredAdapter
		if ifaces, err := net.Interfaces(); err == nil {
			for _, iface := range ifaces {
				if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
					continue
				}
				if !sysinfo.IsDirectEthernetInterfaceName(iface.Name) {
					continue
				}
				addrs, err := iface.Addrs()
				if err != nil {
					continue
				}
				var ips []string
				for _, addr := range addrs {
					var ip net.IP
					switch v := addr.(type) {
					case *net.IPNet:
						ip = v.IP
					case *net.IPAddr:
						ip = v.IP
					}
					if v4 := ip.To4(); v4 != nil && !v4.IsLoopback() {
						ips = append(ips, v4.String())
					}
				}
				wiredAdapters = append(wiredAdapters, wiredAdapter{Name: iface.Name, IPv4s: ips})
			}
		}

		workers := mgr.Discovery.ListNodes(&cur)
		var directWorkers []map[string]any
		for _, n := range workers {
			if n.LinkType == "direct-ethernet" || sysinfo.IsLinkLocalIPString(n.PrimaryIP) {
				directWorkers = append(directWorkers, map[string]any{
					"nodeName":  n.NodeName,
					"ip":        n.PrimaryIP,
					"rpcPort":   n.RpcPort,
					"latencyMs": n.LatencyMs,
					"ready":     n.RpcPortReachable,
				})
			}
		}

		writeJson(w, 200, map[string]any{
			"zeroConfigReady":     directIP != "",
			"directEthernetIp":    directIP,
			"linkLocalPeers":      linkLocalPeers,
			"wiredAdapters":       wiredAdapters,
			"activeDirectWorkers": directWorkers,
			"priorityOrder":       []string{"direct-ethernet (169.254.x.y)", "lan (router)", "tailscale (100.x)"},
			"staticFallback": map[string]string{
				"windowsNodeA": `netsh interface ip set address name="Ethernet" static 10.77.0.1 255.255.255.0`,
				"windowsNodeB": `netsh interface ip set address name="Ethernet" static 10.77.0.2 255.255.255.0`,
				"macNodeB":     `sudo networksetup -setmanual "USB 10/100/1000 LAN" 10.77.0.2 255.255.255.0`,
				"linuxNodeB":   `sudo ip addr add 10.77.0.2/24 dev eth0`,
			},
		})
	})

	mux.HandleFunc("/api/doctor", func(w http.ResponseWriter, r *http.Request) {
		fix := r.URL.Query().Get("fix") == "1"
		writeJson(w, 200, doctor.Run(mgr, fix))
	})

	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		cur := mgr.GetSettings()
		baseURL, _, err := mgr.ResolveActiveChatBackend()
		if err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		var req struct {
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		payload := map[string]any{
			"messages":    req.Messages,
			"temperature": cur.Inference.Temperature,
			"top_p":       cur.Inference.TopP,
			"stream":      false,
		}
		if cur.Inference.MaxTokens > 0 {
			payload["max_tokens"] = cur.Inference.MaxTokens
		}
		bodyBytes, _ := json.Marshal(payload)

		t0 := time.Now()
		httpReq, err := http.NewRequestWithContext(r.Context(), "POST", baseURL+"/v1/chat/completions", bytes.NewReader(bodyBytes))
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		client := &http.Client{Timeout: 5 * time.Minute}
		resp, err := client.Do(httpReq)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": "llama-server is still loading weights or unreachable: " + err.Error()})
			return
		}
		defer resp.Body.Close()

		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			writeJson(w, resp.StatusCode, map[string]string{"error": fmt.Sprintf("llama-server HTTP %d: %s", resp.StatusCode, string(raw))})
			return
		}

		var parsed struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage struct {
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
			writeJson(w, 500, map[string]string{"error": "Unexpected response from llama-server"})
			return
		}
		elapsed := time.Since(t0).Seconds()
		var tps float64
		if parsed.Usage.CompletionTokens > 0 && elapsed > 0 {
			tps = math.Round((float64(parsed.Usage.CompletionTokens)/elapsed)*10) / 10
		}
		writeJson(w, 200, map[string]any{
			"reply": parsed.Choices[0].Message.Content,
			"tps":   tps,
		})
	})

	mux.HandleFunc("/api/chat/stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		cur := mgr.GetSettings()
		baseURL, _, err := mgr.ResolveActiveChatBackend()
		if err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		var req struct {
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJson(w, 400, map[string]string{"error": err.Error()})
			return
		}
		payload := map[string]any{
			"messages":       req.Messages,
			"temperature":    cur.Inference.Temperature,
			"top_p":          cur.Inference.TopP,
			"stream":         true,
			"stream_options": map[string]any{"include_usage": true},
		}
		if cur.Inference.MaxTokens > 0 {
			payload["max_tokens"] = cur.Inference.MaxTokens
		}
		bodyBytes, _ := json.Marshal(payload)

		httpReq, err := http.NewRequestWithContext(r.Context(), "POST", baseURL+"/v1/chat/completions", bytes.NewReader(bodyBytes))
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "text/event-stream")

		client := &http.Client{}
		resp, err := client.Do(httpReq)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": "llama-server unreachable: " + err.Error()})
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			raw, _ := io.ReadAll(resp.Body)
			writeJson(w, resp.StatusCode, map[string]string{"error": fmt.Sprintf("llama-server HTTP %d: %s", resp.StatusCode, string(raw))})
			return
		}

		flusher, canFlush := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(200)
		if canFlush {
			flusher.Flush()
		}

		reader := bufio.NewReaderSize(resp.Body, 4096)
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 {
				if _, wErr := w.Write(line); wErr != nil {
					return
				}
				if canFlush {
					flusher.Flush()
				}
			}
			if readErr != nil {
				return
			}
		}
	})

	mux.HandleFunc("/api/update/check", func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1"
		st, err := binaries.CheckLlamaMeshUpdate(models.Version, force)
		if err != nil {
			writeJson(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, st)
	})

	mux.HandleFunc("/api/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true, "message": "Shutting down LlamaMesh and all child engines..."})
		go func() {
			time.Sleep(250 * time.Millisecond)
			mgr.Shutdown()
			os.Exit(0)
		}()
	})

	mux.HandleFunc("/api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		st, err := binaries.ApplySelfUpdate(models.Version)
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{
			"ok":            true,
			"latestVersion": st.LatestVersion,
			"relaunching":   true,
			"message":       fmt.Sprintf("Updated to v%s -- relaunching LlamaMesh...", st.LatestVersion),
		})
		go func() {
			time.Sleep(450 * time.Millisecond)
			mgr.Shutdown()
			os.Exit(0)
		}()
	})

	host := "127.0.0.1"
	if bindAll {
		host = "0.0.0.0"
	}
	port := s.WebGuiPort
	var ln net.Listener
	var err error
	for tryPort := port; tryPort < port+15; tryPort++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("%s:%d", host, tryPort))
		if err == nil {
			port = tryPort
			break
		}
	}
	if ln == nil {
		return "", fmt.Errorf("failed binding Web Studio port: %w", err)
	}

	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()
	return fmt.Sprintf("http://127.0.0.1:%d", port), nil
}

func writeJson(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
