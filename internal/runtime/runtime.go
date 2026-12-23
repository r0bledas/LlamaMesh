package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/r0bledas/LlamaMesh/internal/binaries"
	"github.com/r0bledas/LlamaMesh/internal/discovery"
	"github.com/r0bledas/LlamaMesh/internal/gguf"
	"github.com/r0bledas/LlamaMesh/internal/hub"
	"github.com/r0bledas/LlamaMesh/internal/models"
	"github.com/r0bledas/LlamaMesh/internal/sysinfo"
)

type RingLog struct {
	mu    sync.Mutex
	lines []string
	cap   int
}

func NewRingLog(capacity int) *RingLog {
	return &RingLog{cap: capacity, lines: make([]string, 0, capacity)}
}

func (r *RingLog) Append(prefix, line string) {
	ts := time.Now().Format("15:04:05")
	entry := fmt.Sprintf("[%s] %s%s", ts, prefix, line)
	r.mu.Lock()
	if len(r.lines) >= r.cap {
		r.lines = r.lines[1:]
	}
	r.lines = append(r.lines, entry)
	r.mu.Unlock()
}

func (r *RingLog) Snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make([]string, len(r.lines))
	copy(cp, r.lines)
	return cp
}

func (r *RingLog) Clear() {
	r.mu.Lock()
	r.lines = r.lines[:0]
	r.mu.Unlock()
}

type DownloadItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Category   string `json:"category"` // "llamamesh", "llama.cpp", "model", "engine"
	Status     string `json:"status"`   // "queued", "downloading", "done", "cached", "failed", "cancelled"
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	Percent    int    `json:"percent"`
	Error      string `json:"error,omitempty"`
}

type Manager struct {
	mu               sync.Mutex
	Settings         models.ClusterSettings
	Discovery        *discovery.Service
	WorkerLogs       *RingLog
	CoordLogs        *RingLog
	workerCmd        *exec.Cmd
	workerRunning    bool
	workerReady      bool
	workerInstalling bool
	workerCmdLine    string
	coordCmd         *exec.Cmd
	coordRunning     bool
	coordCmdLine     string
	coordStartTime   time.Time
	coordLoadPct     int
	coordModelSizeMb int64
	activeCoordPort  int
	activeModelName  string
	activeAllocs     []models.NodeAllocationSlice
	agentServer      *http.Server
	sleepGuard       *sysinfo.SleepGuard
	DownloadActive   bool
	DownloadStage    string
	DownloadProgress int
	DownloadError    string
	downloads        []*DownloadItem
	dlCancels        map[string]context.CancelFunc
	dlSem            chan struct{}
	dlSeq            int
}

func NewManager(s models.ClusterSettings) *Manager {
	mgr := &Manager{
		Settings:   s,
		Discovery:  discovery.NewService(s.NodeID),
		WorkerLogs: NewRingLog(500),
		CoordLogs:  NewRingLog(500),
		dlCancels:  make(map[string]context.CancelFunc),
		dlSem:      make(chan struct{}, 3),
	}
	mgr.Discovery.SetOnPeerSeen(mgr.onPeerTelemetry)
	return mgr
}

func (m *Manager) onPeerTelemetry(peer models.NodeTelemetry) {
	if peer.IsRawRpcOnly || peer.NodeID == "" {
		return
	}
	peerIsCoord := peer.CoordinatorRunning || strings.EqualFold(peer.NodeRole, "coordinator")
	if !peerIsCoord {
		return
	}
	m.mu.Lock()
	localServing := m.coordRunning
	localRole := m.Settings.EffectiveRole()
	localEpoch := m.Settings.RoleEpochUnix
	localID := m.Settings.NodeID
	shouldStepDown := false
	if !localServing && localRole == "coordinator" {
		if peer.CoordinatorRunning {
			shouldStepDown = true
		} else if peer.RoleEpochUnix > localEpoch {
			shouldStepDown = true
		} else if peer.RoleEpochUnix == localEpoch && peer.RoleEpochUnix > 0 && peer.NodeID < localID {
			shouldStepDown = true
		}
	}
	if shouldStepDown {
		m.Settings.NodeRole = "worker"
		_ = m.Settings.Save()
	}
	m.mu.Unlock()
	if shouldStepDown {
		m.Discovery.BroadcastNow()
	}
}

func (m *Manager) GetSettings() models.ClusterSettings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Settings
}

func (m *Manager) UpdateSettings(next models.ClusterSettings) error {
	m.mu.Lock()
	if next.NodeID == "" {
		next.NodeID = m.Settings.NodeID
	}
	if next.NodeRole == "" {
		next.NodeRole = m.Settings.EffectiveRole()
	}
	if next.RoleEpochUnix == 0 {
		next.RoleEpochUnix = m.Settings.RoleEpochUnix
	}
	dirChanged := next.ModelsDirectory != m.Settings.ModelsDirectory || next.LlamaBinDirectory != m.Settings.LlamaBinDirectory
	m.Settings = next
	err := m.Settings.Save()
	m.mu.Unlock()
	if dirChanged {
		binaries.InvalidateInspectCache()
		gguf.InvalidateInspectCache()
	}
	m.Discovery.BroadcastNow()
	return err
}

func (m *Manager) ActiveCoordinatorPort() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.coordRunning && m.activeCoordPort > 0 {
		return m.activeCoordPort
	}
	if m.Settings.CoordinatorPort > 0 {
		return m.Settings.CoordinatorPort
	}
	return 8080
}

func (m *Manager) IsWorkerReady() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.workerRunning && m.workerReady
}

func (m *Manager) BuildTelemetry() models.NodeTelemetry {
	s := m.GetSettings()
	bins := binaries.Inspect(s.ResolveLlamaBinDir())
	wRun := m.IsWorkerRunning()
	wReady := m.IsWorkerReady()
	tele := sysinfo.BuildLocalTelemetry(&s, wRun, bins.VersionTag)
	tele.RpcPortReachable = wReady

	m.mu.Lock()
	cRun := m.coordRunning
	aPort := m.activeCoordPort
	aModel := m.activeModelName
	aAllocs := make([]models.NodeAllocationSlice, len(m.activeAllocs))
	copy(aAllocs, m.activeAllocs)
	m.mu.Unlock()

	tele.CoordinatorRunning = cRun
	if cRun && aPort > 0 {
		tele.CoordinatorPort = aPort
		tele.ActiveModelName = aModel
		tele.ActiveAllocations = aAllocs
	} else if s.EffectiveRole() == "coordinator" {
		modelsList := gguf.ScanDirectories(AllModelDirs(&s), false)
		var sel *models.GgufModelInfo
		for i := range modelsList {
			if modelsList[i].FilePath == s.SelectedModelPath {
				sel = &modelsList[i]
				break
			}
		}
		if sel == nil && len(modelsList) > 0 {
			sel = gguf.PickDefaultChatModel(modelsList)
		}
		if sel != nil {
			tele.ActiveModelName = sel.FileName
			nodes := m.Discovery.ListNodes(&s)
			plan := gguf.BuildPlan(sel, &s, tele, nodes, "llama-server")
			tele.ActiveAllocations = plan.Allocations
		}
	}
	return tele
}

func (m *Manager) IsWorkerRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.workerRunning
}

func (m *Manager) IsCoordinatorRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.coordRunning
}

func (m *Manager) StatusSummary() map[string]any {
	s := m.GetSettings()
	rawModelsDir := s.ModelsDirectory
	if !filepath.IsAbs(rawModelsDir) {
		rawModelsDir = filepath.Join(models.PortableRoot(), rawModelsDir)
	}
	rawBinDir := s.LlamaBinDirectory
	if !filepath.IsAbs(rawBinDir) {
		rawBinDir = filepath.Join(models.PortableRoot(), rawBinDir)
	}
	_, modelsDirErr := os.Stat(rawModelsDir)
	_, binDirErr := os.Stat(rawBinDir)

	bins := binaries.Inspect(s.ResolveLlamaBinDir())
	local := m.BuildTelemetry()
	nodes := m.Discovery.ListNodes(&s)
	modelsList := gguf.ScanDirectories(AllModelDirs(&s), false)

	var selected *models.GgufModelInfo
	for i := range modelsList {
		if modelsList[i].FilePath == s.SelectedModelPath {
			selected = &modelsList[i]
			break
		}
	}
	if selected == nil && len(modelsList) > 0 {
		selected = gguf.PickDefaultChatModel(modelsList)
	}

	exeName := bins.LlamaServerPath
	if exeName == "" {
		exeName = "llama-server"
	}
	plan := gguf.BuildPlan(selected, &s, local, nodes, exeName)
	clusterCoord := discovery.ElectClusterCoordinator(local, nodes)

	m.mu.Lock()
	wRun := m.workerRunning
	wInst := m.workerInstalling
	wCmd := m.workerCmdLine
	cRun := m.coordRunning
	cCmd := m.coordCmdLine
	dlAct := m.DownloadActive
	dlStg := m.DownloadStage
	dlPct := m.DownloadProgress
	dlErr := m.DownloadError
	m.mu.Unlock()

	activePort := m.ActiveCoordinatorPort()
	coordHealthy := false
	loadPct := 0
	if cRun {
		hc := &http.Client{Timeout: 350 * time.Millisecond}
		if hr, err := hc.Get(fmt.Sprintf("http://127.0.0.1:%d/health", activePort)); err == nil {
			coordHealthy = hr.StatusCode == 200
			_ = hr.Body.Close()
		}
		if coordHealthy {
			loadPct = 100
		} else {
			m.mu.Lock()
			lp := m.coordLoadPct
			st := m.coordStartTime
			szMb := m.coordModelSizeMb
			m.mu.Unlock()
			estSec := float64(szMb) / 95.0
			if estSec < 4.0 {
				estSec = 4.0
			}
			timePct := int((time.Since(st).Seconds() / estSec) * 92.0)
			if timePct > 94 {
				timePct = 94
			}
			if lp > timePct {
				loadPct = lp
			} else {
				loadPct = timePct
			}
			if loadPct < 3 {
				loadPct = 3
			}
		}
	}

	exeDir, canExePortable := models.ExecutableDir()

	return map[string]any{
		"version":               models.Version,
		"settings":              s,
		"binaries":              bins,
		"depot":                 binaries.InspectDepot(s.ResolveDepotDir()),
		"localNode":             local,
		"workers":               nodes,
		"clusterCoordinator":    clusterCoord,
		"activeCoordinatorPort": activePort,
		"models":                modelsList,
		"presets":               hub.Presets(),
		"detectedExternal":      hub.DiscoverExternalModelDirs(),
		"selectedModel":         selected,
		"plan":                  plan,
		"workerRunning":         wRun,
		"workerInstalling":      wInst,
		"workerCommand":         wCmd,
		"coordinatorRunning":    cRun,
		"coordinatorHealthy":    coordHealthy,
		"coordinatorLoadPct":    loadPct,
		"coordinatorCommand":    cCmd,
		"portable": map[string]any{
			"activeRoot":        models.PortableRoot(),
			"settingsPath":      models.SettingsPath(),
			"modelsDir":         rawModelsDir,
			"modelsDirExists":   modelsDirErr == nil,
			"llamaBinDir":       rawBinDir,
			"llamaBinDirExists": binDirErr == nil,
			"exeDir":            exeDir,
			"canUseExePortable": canExePortable,
			"exePortableActive": models.IsExePortableActive(),
		},
		"download": map[string]any{
			"active":   dlAct,
			"stage":    dlStg,
			"progress": dlPct,
			"error":    dlErr,
		},
		"downloads": m.ListDownloads(),
	}
}

func (m *Manager) StartAgentServer() error {
	s := m.GetSettings()
	_ = m.Discovery.StartListener(s.DiscoveryPort)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/node/status", func(w http.ResponseWriter, r *http.Request) {
		writeJson(w, 200, m.BuildTelemetry())
	})

	mux.HandleFunc("/api/node/claim-coordinator", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		epoch := time.Now().UnixMilli()
		m.mu.Lock()
		m.Settings.NodeRole = "coordinator"
		m.Settings.RoleEpochUnix = epoch
		_ = m.Settings.Save()
		m.mu.Unlock()
		m.CoordLogs.Append("[MESH] ", "Promoted to Cluster Coordinator by peer request.")
		m.Discovery.BroadcastNow()
		writeJson(w, 200, map[string]any{"ok": true, "nodeRole": "coordinator", "roleEpochUnix": epoch})
	})

	mux.HandleFunc("/api/node/step-down", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		var req struct {
			NewCoordinator string `json:"newCoordinator"`
			RoleEpochUnix  int64  `json:"roleEpochUnix"`
			StartWorker    bool   `json:"startWorker"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if m.IsCoordinatorRunning() {
			m.StopCoordinator()
			m.CoordLogs.Append("[MESH] ", fmt.Sprintf("Stopped local Coordinator — %s took over Coordinator role.", req.NewCoordinator))
		}
		m.mu.Lock()
		m.Settings.NodeRole = "worker"
		_ = m.Settings.Save()
		m.mu.Unlock()
		if req.StartWorker {
			_, _ = m.StartWorkerFromUI()
		}
		m.Discovery.BroadcastNow()
		writeJson(w, 200, map[string]any{"ok": true, "nodeRole": "worker"})
	})

	mux.HandleFunc("/api/worker/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		installing, err := m.StartWorkerFromUI()
		if err != nil {
			writeJson(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true, "installingEngine": installing, "rpcPort": m.GetSettings().RpcPort})
	})

	mux.HandleFunc("/api/worker/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		m.StopWorker()
		writeJson(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/worker/logs", func(w http.ResponseWriter, r *http.Request) {
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		writeJson(w, 200, map[string]any{"lines": m.WorkerLogs.Snapshot()})
	})

	mux.HandleFunc("/api/worker/install-llama", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJson(w, 405, map[string]string{"error": "POST required"})
			return
		}
		if !m.checkPin(r) {
			writeJson(w, 401, map[string]string{"error": "Invalid X-LlamaMesh-Pin"})
			return
		}
		var req struct {
			PeerDepotUrl string `json:"peerDepotUrl"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := m.TriggerAsyncDownloadWithPeer("", req.PeerDepotUrl); err != nil {
			writeJson(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJson(w, 200, map[string]any{"ok": true, "message": "Remote worker started installing llama.cpp"})
	})

	binaries.RegisterDepotRoutes(mux, s.ResolveDepotDir())

	addr := fmt.Sprintf("0.0.0.0:%d", s.AgentPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("agent port %d is already in use: %w", s.AgentPort, err)
	}
	srv := &http.Server{Handler: mux}
	m.mu.Lock()
	m.agentServer = srv
	m.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	m.Discovery.StartBroadcaster(s.DiscoveryPort, func() models.NodeTelemetry {
		return m.BuildTelemetry()
	})
	return nil
}

// StartWorkerFromUI starts rpc-server immediately if binaries exist, or queues a visible async engine
// download in Downloads Manager and auto-starts rpc-server on completion without freezing HTTP callers.
func (m *Manager) StartWorkerFromUI() (bool, error) {
	m.mu.Lock()
	if m.workerRunning {
		m.mu.Unlock()
		return false, nil
	}
	if m.workerInstalling {
		m.mu.Unlock()
		return true, nil
	}
	s := m.Settings
	m.mu.Unlock()

	bins := binaries.Inspect(s.ResolveLlamaBinDir())
	if bins.RpcServerPath != "" {
		return false, m.StartWorker(false)
	}

	// Check if a discovered peer has a LAN depot we can pull from first
	peerDepot := ""
	for _, w := range m.Discovery.ListNodes(&s) {
		if !w.IsRawRpcOnly && w.AgentPort > 0 {
			host := w.PrimaryIP
			if host == "" {
				host = w.TailscaleIP
			}
			if host != "" {
				peerDepot = fmt.Sprintf("http://%s:%d", host, w.AgentPort)
				break
			}
		}
	}

	m.mu.Lock()
	m.workerInstalling = true
	m.mu.Unlock()
	m.WorkerLogs.Append("[SETUP] ", "rpc-server not installed yet — downloading official llama.cpp engine in background...")

	err := m.TriggerAsyncDownloadWithCallback("", peerDepot, func(dlErr error) {
		m.mu.Lock()
		m.workerInstalling = false
		m.mu.Unlock()
		if dlErr != nil {
			m.WorkerLogs.Append("[ERROR] ", "Engine auto-install failed: "+dlErr.Error())
			return
		}
		if startErr := m.StartWorker(false); startErr != nil {
			m.WorkerLogs.Append("[ERROR] ", "Auto-start after install failed: "+startErr.Error())
		}
	})
	if err != nil {
		m.mu.Lock()
		m.workerInstalling = false
		m.mu.Unlock()
		return false, err
	}
	return true, nil
}

func (m *Manager) StartWorker(autoDownloadIfMissing bool) error {
	m.mu.Lock()
	if m.workerRunning {
		m.mu.Unlock()
		return nil
	}
	s := m.Settings
	m.mu.Unlock()

	binDir := s.ResolveLlamaBinDir()
	bins := binaries.Inspect(binDir)
	if bins.RpcServerPath == "" {
		if !autoDownloadIfMissing {
			return fmt.Errorf("rpc-server binary not found in %s (run 'llamamesh install-llama' or click Auto-Install)", binDir)
		}
		m.WorkerLogs.Append("[SETUP] ", "rpc-server missing — downloading official llama.cpp release...")
		downloaded, err := binaries.DownloadAndInstall(binDir, "", func(stage string, pct int) {
			m.WorkerLogs.Append("[SETUP] ", fmt.Sprintf("%s (%d%%)", stage, pct))
		})
		if err != nil {
			return err
		}
		bins = *downloaded
		if bins.RpcServerPath == "" {
			return fmt.Errorf("downloaded llama.cpp archive did not include rpc-server")
		}
	}

	_, availMb := sysinfo.GetMemoryMb()
	safeMb := sysinfo.ComputeSafeRpcMemoryMb(availMb, &s)

	args := []string{"-H", "0.0.0.0", "-p", strconv.Itoa(s.RpcPort)}
	if strings.TrimSpace(s.RpcDevice) != "" {
		args = append(args, "-d", strings.TrimSpace(s.RpcDevice))
	}
	if bins.RpcSupportsThreads && s.Inference.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(s.Inference.Threads))
	}
	if bins.RpcSupportsCache && s.WorkerEnableDiskCache {
		args = append(args, "-c")
	}
	if !s.UnrestrictedMemory && bins.RpcSupportsMem && safeMb > 0 {
		args = append(args, "-m", strconv.FormatInt(safeMb, 10))
	}
	if extra := sysinfo.SplitCliArgs(s.ExtraWorkerArgs); len(extra) > 0 {
		args = append(args, extra...)
	}

	cmd := buildSharedLibCommand(bins.RpcServerPath, args)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed starting rpc-server: %w", err)
	}

	cmdLine := bins.RpcServerPath + " " + strings.Join(args, " ")
	m.mu.Lock()
	m.workerCmd = cmd
	m.workerRunning = true
	m.workerReady = false
	m.workerCmdLine = cmdLine
	if m.sleepGuard == nil && s.PreventSleep {
		m.sleepGuard = sysinfo.AcquireSleepGuard(true)
	}
	m.mu.Unlock()

	memLabel := fmt.Sprintf("RAM cap: %d MB", safeMb)
	if s.UnrestrictedMemory {
		memLabel = "RAM cap: UNRESTRICTED (no -m limit)"
	}
	m.WorkerLogs.Append("[START] ", fmt.Sprintf("Launched %s (%s)", cmdLine, memLabel))
	markReady := func(line string) {
		low := strings.ToLower(line)
		if strings.Contains(low, "starting rpc server") || strings.Contains(low, "endpoint") || strings.Contains(low, "listening") {
			m.mu.Lock()
			wasReady := m.workerReady
			if m.workerRunning {
				m.workerReady = true
			}
			m.mu.Unlock()
			if !wasReady {
				m.Discovery.BroadcastNow()
			}
		}
	}
	go streamPipeWithHook(stdout, m.WorkerLogs, "", markReady)
	go streamPipeWithHook(stderr, m.WorkerLogs, "", markReady)
	go func() {
		// Fallback for custom/quiet rpc-server builds that do not print a startup banner:
		// if still alive after 650ms without exiting, mark ready once without probing :50052 repeatedly.
		time.Sleep(650 * time.Millisecond)
		m.mu.Lock()
		aliveAndUnready := m.workerRunning && !m.workerReady
		if aliveAndUnready {
			m.workerReady = true
		}
		m.mu.Unlock()
		if aliveAndUnready {
			m.Discovery.BroadcastNow()
		}
	}()

	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		m.workerRunning = false
		m.workerReady = false
		m.workerCmd = nil
		m.mu.Unlock()
		m.Discovery.BroadcastNow()
		if err != nil {
			m.WorkerLogs.Append("[EXIT] ", fmt.Sprintf("rpc-server stopped (%v). Check if port %d is already in use or shared libraries are missing.", err, s.RpcPort))
		} else {
			m.WorkerLogs.Append("[STOP] ", "rpc-server stopped cleanly.")
		}
	}()

	return nil
}

func (m *Manager) StopWorker() {
	m.mu.Lock()
	cmd := m.workerCmd
	m.workerRunning = false
	m.workerReady = false
	m.workerInstalling = false
	m.workerCmd = nil
	m.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	m.Discovery.BroadcastNow()
}

func (m *Manager) SetRole(role string, promotePeerHost string, autoStartEngine bool) error {
	s := m.GetSettings()
	cleanRole := "coordinator"
	if strings.EqualFold(strings.TrimSpace(role), "worker") || strings.TrimSpace(promotePeerHost) != "" {
		cleanRole = "worker"
	}

	// Hand Coordinator role to a specific remote peer in-place
	if target := strings.TrimSpace(promotePeerHost); target != "" && target != "local" {
		agentPort := s.AgentPort
		rpcPort := s.RpcPort
		for _, w := range m.Discovery.ListNodes(&s) {
			if w.PrimaryIP == target || w.TailscaleIP == target {
				if w.AgentPort > 0 {
					agentPort = w.AgentPort
				}
				if w.RpcPort > 0 {
					rpcPort = w.RpcPort
				}
				break
			}
		}
		client := &http.Client{Timeout: 4 * time.Second}
		req, err := http.NewRequest("POST", fmt.Sprintf("http://%s:%d/api/node/claim-coordinator", target, agentPort), bytes.NewReader([]byte("{}")))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if s.AuthPin != "" {
			req.Header.Set("X-LlamaMesh-Pin", s.AuthPin)
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("could not reach %s:%d to promote Coordinator: %w", target, agentPort, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("peer %s returned HTTP %d on claim-coordinator", target, resp.StatusCode)
		}
		if m.IsCoordinatorRunning() {
			m.StopCoordinator()
		}
		m.mu.Lock()
		m.Settings.NodeRole = "worker"
		_ = m.Settings.Save()
		m.mu.Unlock()
		if autoStartEngine {
			_, _ = m.StartWorkerFromUI()
		}
		if refreshed, ok := discovery.ProbeRemoteNode(target, agentPort, rpcPort, s.AuthPin); ok {
			m.Discovery.Upsert(refreshed)
		}
		m.Discovery.BroadcastNow()
		return nil
	}

	if cleanRole == "coordinator" {
		epoch := time.Now().UnixMilli()
		m.mu.Lock()
		m.Settings.NodeRole = "coordinator"
		m.Settings.RoleEpochUnix = epoch
		localName := m.Settings.NodeName
		_ = m.Settings.Save()
		m.mu.Unlock()

		// Politely ask any remote peers claiming Coordinator to step down so all screens stay in sync
		peers := m.Discovery.ListNodes(&s)
		for _, p := range peers {
			if p.IsRawRpcOnly || p.AgentPort <= 0 {
				continue
			}
			if p.CoordinatorRunning || strings.EqualFold(p.NodeRole, "coordinator") {
				host := p.PrimaryIP
				if host == "" {
					host = p.TailscaleIP
				}
				if host == "" {
					continue
				}
				go func(h string, ap, rp int) {
					body, _ := json.Marshal(map[string]any{
						"newCoordinator": localName,
						"roleEpochUnix":  epoch,
						"startWorker":    false,
					})
					client := &http.Client{Timeout: 3 * time.Second}
					req, err := http.NewRequest("POST", fmt.Sprintf("http://%s:%d/api/node/step-down", h, ap), bytes.NewReader(body))
					if err == nil {
						req.Header.Set("Content-Type", "application/json")
						if s.AuthPin != "" {
							req.Header.Set("X-LlamaMesh-Pin", s.AuthPin)
						}
						if resp, err := client.Do(req); err == nil {
							_ = resp.Body.Close()
						}
					}
					if refreshed, ok := discovery.ProbeRemoteNode(h, ap, rp, s.AuthPin); ok {
						m.Discovery.Upsert(refreshed)
					}
				}(host, p.AgentPort, p.RpcPort)
			}
		}
		m.Discovery.BroadcastNow()
		return nil
	}

	// Switching this device locally to "worker"
	if m.IsCoordinatorRunning() {
		m.StopCoordinator()
	}
	m.mu.Lock()
	m.Settings.NodeRole = "worker"
	_ = m.Settings.Save()
	m.mu.Unlock()
	if autoStartEngine {
		_, _ = m.StartWorkerFromUI()
	}
	m.Discovery.BroadcastNow()
	return nil
}

func (m *Manager) ResolveActiveChatBackend() (string, bool, error) {
	if m.IsCoordinatorRunning() {
		if err := m.WaitForCoordinatorReady(90 * time.Second); err != nil {
			return "", true, err
		}
		return fmt.Sprintf("http://127.0.0.1:%d", m.ActiveCoordinatorPort()), true, nil
	}
	s := m.GetSettings()
	var remoteCoord *models.NodeTelemetry
	for _, p := range m.Discovery.ListNodes(&s) {
		if p.CoordinatorRunning {
			if remoteCoord == nil || p.RoleEpochUnix > remoteCoord.RoleEpochUnix {
				cp := p
				remoteCoord = &cp
			}
		}
	}
	if remoteCoord != nil {
		host := remoteCoord.PrimaryIP
		if host == "" {
			host = remoteCoord.TailscaleIP
		}
		cPort := remoteCoord.CoordinatorPort
		if cPort <= 0 {
			cPort = 8080
		}
		return fmt.Sprintf("http://%s:%d", host, cPort), false, nil
	}
	return "", false, fmt.Errorf("no Coordinator is currently serving a model. Start a model on the Cluster tab first")
}

func (m *Manager) WakeRemoteWorker(host string, agentPort int, pin string, start bool) error {
	action := "stop"
	if start {
		action = "start"
	}
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://%s:%d/api/worker/%s", host, agentPort, action), bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if pin != "" {
		req.Header.Set("X-LlamaMesh-Pin", pin)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("worker %s returned HTTP %d: %s", host, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (m *Manager) StartCoordinator(modelPathOverride string) error {
	m.mu.Lock()
	if m.coordRunning {
		m.mu.Unlock()
		return fmt.Errorf("coordinator is already running (stop it first to switch models)")
	}
	s := m.Settings
	m.mu.Unlock()

	binDir := s.ResolveLlamaBinDir()
	bins := binaries.Inspect(binDir)
	if bins.LlamaServerPath == "" {
		return fmt.Errorf("llama-server not found in %s (click Auto-Install llama.cpp or run 'llamamesh install-llama')", binDir)
	}

	modelsList := gguf.ScanDirectories(AllModelDirs(&s), false)
	targetPath := modelPathOverride
	if targetPath == "" {
		targetPath = s.SelectedModelPath
	}
	var chosen *models.GgufModelInfo
	if targetPath != "" {
		if info, ok := gguf.InspectFile(targetPath); ok {
			chosen = &info
		}
	}
	if chosen == nil && len(modelsList) > 0 {
		chosen = gguf.PickDefaultChatModel(modelsList)
	}
	if chosen == nil {
		return fmt.Errorf("no .gguf model found in %s (drop a .gguf file into your models folder)", s.ResolveModelsDir())
	}

	// Auto-wake any discovered LlamaMesh workers whose rpc-server isn't started yet
	discovered := m.Discovery.ListNodes(&s)
	for i := range discovered {
		w := &discovered[i]
		if !w.IsRawRpcOnly && !w.RpcRunning && w.AgentPort > 0 {
			host := w.PrimaryIP
			if host == "" {
				host = w.TailscaleIP
			}
			m.CoordLogs.Append("[MESH] ", fmt.Sprintf("Auto-starting rpc-server on worker %s (%s:%d)...", w.NodeName, host, w.AgentPort))
			if err := m.WakeRemoteWorker(host, w.AgentPort, s.AuthPin, true); err == nil {
				time.Sleep(450 * time.Millisecond)
				if refreshed, ok := discovery.ProbeRemoteNode(host, w.AgentPort, w.RpcPort, s.AuthPin); ok {
					m.Discovery.Upsert(refreshed)
				}
			} else {
				m.CoordLogs.Append("[WARN] ", fmt.Sprintf("Could not auto-wake %s: %v", w.NodeName, err))
			}
		}
	}

	nodes := m.Discovery.ListNodes(&s)
	local := sysinfo.BuildLocalTelemetry(&s, m.IsWorkerRunning(), bins.VersionTag)
	plan := gguf.BuildPlan(chosen, &s, local, nodes, bins.LlamaServerPath)
	if plan.ResolvedPort > 0 && plan.ResolvedPort != s.CoordinatorPort {
		m.CoordLogs.Append("[PORT] ", fmt.Sprintf("Configured port %d was busy — serving this session on free port %d.", s.CoordinatorPort, plan.ResolvedPort))
	}

	if len(nodes) > 0 && plan.RpcEndpointsArg != "" && !bins.SupportsRpcFlag {
		return fmt.Errorf("installed llama-server (%s) was compiled without GGML_RPC (--rpc flag missing). Reinstall via 'llamamesh install-llama'", bins.LlamaServerPath)
	}

	cmd := buildSharedLibCommand(bins.LlamaServerPath, plan.CliArgs)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed launching llama-server: %w", err)
	}

	runPort := plan.ResolvedPort
	if runPort <= 0 {
		runPort = s.CoordinatorPort
	}
	m.mu.Lock()
	m.coordCmd = cmd
	m.coordRunning = true
	m.coordCmdLine = plan.ResolvedCommandLine
	m.coordStartTime = time.Now()
	m.coordLoadPct = 5
	m.coordModelSizeMb = chosen.SizeMb
	m.activeCoordPort = runPort
	m.activeModelName = chosen.FileName
	m.activeAllocs = plan.Allocations
	m.Settings.SelectedModelPath = chosen.FilePath
	m.Settings.NodeRole = "coordinator"
	m.Settings.RoleEpochUnix = time.Now().UnixMilli()
	_ = m.Settings.Save()
	if m.sleepGuard == nil && s.PreventSleep {
		m.sleepGuard = sysinfo.AcquireSleepGuard(true)
	}
	m.mu.Unlock()

	m.CoordLogs.Append("[START] ", plan.ResolvedCommandLine)
	trackLoad := func(line string) {
		low := strings.ToLower(line)
		var next int
		switch {
		case strings.Contains(low, "model loaded") || strings.Contains(low, "listening on http"):
			next = 100
		case strings.Contains(low, "initializing, n_slots") || strings.Contains(low, "prompt sharing"):
			next = 96
		case strings.Contains(low, "llama threadpool init"):
			next = 88
		case strings.Contains(low, "llm_load_tensors") || strings.Contains(low, "offloaded"):
			next = 65
		case strings.Contains(low, "loading model"):
			next = 12
		}
		if next > 0 {
			m.mu.Lock()
			if next > m.coordLoadPct {
				m.coordLoadPct = next
			}
			m.mu.Unlock()
		}
	}
	go streamPipeWithHook(stdout, m.CoordLogs, "", trackLoad)
	go streamPipeWithHook(stderr, m.CoordLogs, "", trackLoad)
	m.Discovery.BroadcastNow()

	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		m.coordRunning = false
		m.coordCmd = nil
		m.activeCoordPort = 0
		m.activeModelName = ""
		m.activeAllocs = nil
		m.mu.Unlock()
		m.Discovery.BroadcastNow()
		if err != nil {
			m.CoordLogs.Append("[EXIT] ", fmt.Sprintf("llama-server exited (%v). Common causes: worker disconnected mid-load, port %d busy, or model exceeds RAM.", err, runPort))
		} else {
			m.CoordLogs.Append("[STOP] ", "llama-server stopped cleanly.")
		}
	}()

	return nil
}

func (m *Manager) StopCoordinator() {
	m.mu.Lock()
	cmd := m.coordCmd
	m.coordRunning = false
	m.coordCmd = nil
	m.activeCoordPort = 0
	m.activeModelName = ""
	m.activeAllocs = nil
	m.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	m.Discovery.BroadcastNow()
}

func (m *Manager) TriggerAsyncDownload(preferBackend string) error {
	return m.TriggerAsyncDownloadWithPeer(preferBackend, "")
}

func (m *Manager) TriggerAsyncDownloadWithPeer(preferBackend string, peerDepotUrl string) error {
	return m.TriggerAsyncDownloadWithCallback(preferBackend, peerDepotUrl, nil)
}

func (m *Manager) TriggerAsyncDownloadWithCallback(preferBackend string, peerDepotUrl string, onDone func(error)) error {
	m.mu.Lock()
	if m.DownloadActive {
		m.mu.Unlock()
		return fmt.Errorf("engine download already in progress")
	}
	m.DownloadActive = true
	m.DownloadStage = "Starting..."
	m.DownloadProgress = 1
	m.DownloadError = ""
	binDir := m.Settings.ResolveLlamaBinDir()
	m.dlSeq++
	dlID := fmt.Sprintf("engine-%d", m.dlSeq)
	dlItem := &DownloadItem{
		ID:       dlID,
		Name:     fmt.Sprintf("llama.cpp Engine (%s)", sysinfo.PlatformTag()),
		Category: "engine",
		Status:   "downloading",
		Percent:  1,
	}
	m.downloads = append(m.downloads, dlItem)
	m.mu.Unlock()

	go func() {
		progressCb := func(stage string, pct int) {
			m.mu.Lock()
			m.DownloadStage = stage
			m.DownloadProgress = pct
			dlItem.Percent = pct
			if strings.HasPrefix(stage, "Downloading ") {
				rest := strings.TrimPrefix(stage, "Downloading ")
				if sp := strings.Index(rest, " "); sp > 0 {
					dlItem.Name = rest[:sp]
				}
			}
			m.mu.Unlock()
		}
		var err error
		if strings.TrimSpace(peerDepotUrl) != "" {
			_, err = binaries.DownloadFromPeerDepot(peerDepotUrl, binDir, progressCb)
		}
		if strings.TrimSpace(peerDepotUrl) == "" || err != nil {
			_, err = binaries.DownloadAndInstall(binDir, preferBackend, progressCb)
		}
		binaries.InvalidateInspectCache()

		m.mu.Lock()
		m.DownloadActive = false
		if err != nil {
			m.DownloadError = err.Error()
			m.DownloadStage = "Failed: " + err.Error()
			dlItem.Status = "failed"
			dlItem.Error = err.Error()
		} else {
			m.DownloadStage = "Installed"
			m.DownloadProgress = 100
			dlItem.Status = "done"
			dlItem.Percent = 100
			dlItem.Error = ""
		}
		m.mu.Unlock()
		m.Discovery.BroadcastNow()
		if onDone != nil {
			onDone(err)
		}
	}()
	return nil
}

func (m *Manager) ListDownloads() []DownloadItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DownloadItem, 0, len(m.downloads))
	for _, it := range m.downloads {
		out = append(out, *it)
	}
	return out
}

func (m *Manager) CancelDownload(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	cancelled := 0
	for _, it := range m.downloads {
		if id != "" && it.ID != id {
			continue
		}
		if it.Status == "queued" || it.Status == "downloading" {
			it.Status = "cancelled"
			it.Error = "Cancelled by user"
			if cf, ok := m.dlCancels[it.ID]; ok {
				cf()
				delete(m.dlCancels, it.ID)
			}
			cancelled++
		}
	}
	return cancelled
}

func (m *Manager) ClearFinishedDownloads() {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := make([]*DownloadItem, 0, len(m.downloads))
	for _, it := range m.downloads {
		if it.Status == "queued" || it.Status == "downloading" {
			kept = append(kept, it)
		}
	}
	m.downloads = kept
}

func (m *Manager) TriggerAsyncDepotPreload() error {
	return m.TriggerAsyncDepotPreloadTarget(true, true)
}

func (m *Manager) TriggerAsyncDepotPreloadTarget(includeMesh bool, includeLlama bool) error {
	if !includeMesh && !includeLlama {
		return fmt.Errorf("select llamamesh or llama.cpp target")
	}
	m.mu.Lock()
	depotDir := m.Settings.ResolveDepotDir()
	m.dlSeq++
	manifestID := fmt.Sprintf("manifest-%d", m.dlSeq)
	label := "Querying LlamaMesh & llama.cpp releases..."
	cat := "depot"
	if includeMesh && !includeLlama {
		label = "Querying r0bledas/LlamaMesh release..."
		cat = "llamamesh"
	} else if !includeMesh && includeLlama {
		label = "Querying ggml-org/llama.cpp release..."
		cat = "llama.cpp"
	}
	ctx, cancel := context.WithCancel(context.Background())
	mItem := &DownloadItem{
		ID:       manifestID,
		Name:     label,
		Category: cat,
		Status:   "downloading",
		Percent:  0,
	}
	m.downloads = append(m.downloads, mItem)
	m.dlCancels[manifestID] = cancel
	m.mu.Unlock()

	go func() {
		jobs, err := binaries.ResolvePreloadJobs(ctx, depotDir, includeMesh, includeLlama)
		m.mu.Lock()
		delete(m.dlCancels, manifestID)
		if err != nil {
			if ctx.Err() != nil {
				mItem.Status = "cancelled"
				mItem.Error = "Cancelled by user"
			} else {
				mItem.Status = "failed"
				mItem.Error = err.Error()
			}
			m.mu.Unlock()
			return
		}
		// Remove temporary manifest lookup row once concrete file jobs are queued
		kept := make([]*DownloadItem, 0, len(m.downloads))
		for _, it := range m.downloads {
			if it.ID != manifestID {
				kept = append(kept, it)
			}
		}
		m.downloads = kept

		// Avoid queuing duplicate active files with the same name
		activeNames := map[string]bool{}
		for _, it := range m.downloads {
			if it.Status == "queued" || it.Status == "downloading" {
				activeNames[it.Name] = true
			}
		}

		type queuedRun struct {
			item *DownloadItem
			job  binaries.PreloadJob
			ctx  context.Context
		}
		var toRun []queuedRun

		for _, j := range jobs {
			if activeNames[j.Name] {
				continue
			}
			m.dlSeq++
			id := fmt.Sprintf("dl-%d", m.dlSeq)
			if st, stErr := os.Stat(j.Dest); stErr == nil && st.Size() > 1024*100 && (j.Size <= 0 || st.Size() == j.Size) {
				m.downloads = append(m.downloads, &DownloadItem{
					ID:         id,
					Name:       j.Name,
					Category:   j.Category,
					Status:     "cached",
					BytesDone:  st.Size(),
					BytesTotal: st.Size(),
					Percent:    100,
				})
				continue
			}
			jCtx, jCancel := context.WithCancel(context.Background())
			it := &DownloadItem{
				ID:         id,
				Name:       j.Name,
				Category:   j.Category,
				Status:     "queued",
				BytesTotal: j.Size,
				Percent:    0,
			}
			m.downloads = append(m.downloads, it)
			m.dlCancels[id] = jCancel
			activeNames[j.Name] = true
			toRun = append(toRun, queuedRun{item: it, job: j, ctx: jCtx})
		}
		m.mu.Unlock()

		// Launch each file concurrently, bounded by m.dlSem (max 3 parallel downloads)
		for _, qr := range toRun {
			qr := qr
			go func() {
				select {
				case m.dlSem <- struct{}{}:
				case <-qr.ctx.Done():
					return
				}
				defer func() { <-m.dlSem }()

				m.mu.Lock()
				if qr.item.Status == "cancelled" || qr.ctx.Err() != nil {
					delete(m.dlCancels, qr.item.ID)
					m.mu.Unlock()
					return
				}
				qr.item.Status = "downloading"
				m.mu.Unlock()

				dlErr := binaries.DownloadFileWithContext(qr.ctx, qr.job.URL, qr.job.Dest, func(done, total int64) {
					m.mu.Lock()
					qr.item.BytesDone = done
					if total > 0 {
						qr.item.BytesTotal = total
						qr.item.Percent = int((done * 100) / total)
					} else if qr.item.BytesTotal > 0 {
						qr.item.Percent = int((done * 100) / qr.item.BytesTotal)
					}
					m.mu.Unlock()
				})

				m.mu.Lock()
				delete(m.dlCancels, qr.item.ID)
				if dlErr != nil {
					if qr.ctx.Err() != nil || qr.item.Status == "cancelled" {
						qr.item.Status = "cancelled"
						qr.item.Error = "Cancelled"
					} else {
						qr.item.Status = "failed"
						qr.item.Error = dlErr.Error()
					}
				} else {
					qr.item.Status = "done"
					qr.item.Percent = 100
					if qr.item.BytesTotal > 0 {
						qr.item.BytesDone = qr.item.BytesTotal
					}
				}
				m.mu.Unlock()
			}()
		}
	}()
	return nil
}

func (m *Manager) Shutdown() {
	s := m.GetSettings()
	_, _, allIPs := sysinfo.GetLocalIPv4s()
	m.Discovery.BroadcastGoodbye(s.DiscoveryPort, allIPs)
	m.StopCoordinator()
	m.StopWorker()
	m.Discovery.Stop()
	m.mu.Lock()
	if m.agentServer != nil {
		_ = m.agentServer.Close()
	}
	if m.sleepGuard != nil {
		m.sleepGuard.Release()
	}
	m.mu.Unlock()
}

func AllModelDirs(s *models.ClusterSettings) []string {
	dirs := []string{s.ResolveModelsDir()}
	dirs = append(dirs, s.ExtraModelDirectories...)
	return dirs
}

func (m *Manager) AutoImportExternalModelDirs() ([]string, error) {
	found := hub.DiscoverExternalModelDirs()
	s := m.GetSettings()
	var added []string
	for _, d := range found {
		exists := false
		for _, cur := range s.ExtraModelDirectories {
			if strings.EqualFold(cur, d) {
				exists = true
				break
			}
		}
		if !exists && !strings.EqualFold(d, s.ResolveModelsDir()) {
			s.ExtraModelDirectories = append(s.ExtraModelDirectories, d)
			added = append(added, d)
		}
	}
	if len(added) > 0 {
		_ = m.UpdateSettings(s)
	}
	return added, nil
}

func (m *Manager) ProvisionRemoteWorker(host string, agentPort int, pin string, source string) error {
	s := m.GetSettings()
	bodyMap := map[string]string{}
	if !strings.EqualFold(strings.TrimSpace(source), "github") {
		depot := binaries.InspectDepot(s.ResolveDepotDir())
		if len(depot.LlamaCppFiles) > 0 {
			prim, _, _ := sysinfo.GetLocalIPv4s()
			if prim != "" && prim != "127.0.0.1" {
				bodyMap["peerDepotUrl"] = fmt.Sprintf("http://%s:%d", prim, s.AgentPort)
			}
		}
	}
	rawBody, _ := json.Marshal(bodyMap)
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://%s:%d/api/worker/install-llama", host, agentPort), bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if pin != "" {
		req.Header.Set("X-LlamaMesh-Pin", pin)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("worker %s HTTP %d: %s", host, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (m *Manager) TriggerAsyncModelPull(target string) error {
	m.mu.Lock()
	destDir := m.Settings.ResolveModelsDir()
	m.dlSeq++
	itemID := fmt.Sprintf("model-%d", m.dlSeq)
	displayName := filepath.Base(strings.Split(target, "?")[0])
	if displayName == "" || displayName == "." || displayName == "/" {
		displayName = target
	}
	item := &DownloadItem{
		ID:       itemID,
		Name:     displayName,
		Category: "model",
		Status:   "downloading",
		Percent:  1,
	}
	m.downloads = append(m.downloads, item)
	m.mu.Unlock()

	go func() {
		savedPath, err := hub.DownloadGguf(target, destDir, func(stage string, pct int) {
			m.mu.Lock()
			item.Percent = pct
			if strings.Contains(stage, "@") {
				if idx := strings.Index(stage, "("); idx >= 0 {
					item.Error = strings.TrimSuffix(stage[idx+1:], ")")
				}
			}
			m.mu.Unlock()
		})
		m.mu.Lock()
		if err != nil {
			item.Status = "failed"
			item.Error = err.Error()
		} else {
			item.Status = "done"
			item.Percent = 100
			item.Name = filepath.Base(savedPath)
			item.Error = ""
			m.Settings.SelectedModelPath = savedPath
			_ = m.Settings.Save()
		}
		m.mu.Unlock()
	}()
	return nil
}

func IsCoordinatorHttpAlive(port int) bool {
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == 200 || resp.StatusCode == 503
}

func (m *Manager) WaitForCoordinatorReady(maxWait time.Duration) error {
	deadline := time.Now().Add(maxWait)
	port := m.ActiveCoordinatorPort()
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	inProcess := m.IsCoordinatorRunning()
	for time.Now().Before(deadline) {
		if inProcess && !m.IsCoordinatorRunning() {
			return fmt.Errorf("coordinator stopped during model load -- check Logs tab for details")
		}
		port = m.ActiveCoordinatorPort()
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
			if resp.StatusCode != 503 && !inProcess {
				return fmt.Errorf("port %d responded with HTTP %d (not a llama-server /health endpoint)", port, resp.StatusCode)
			}
		} else if !inProcess {
			return fmt.Errorf("no active Coordinator reachable on 127.0.0.1:%d (start 'llamamesh up' first)", port)
		}
		time.Sleep(750 * time.Millisecond)
	}
	return fmt.Errorf("coordinator is still loading weights after %v -- try again in a few seconds", maxWait)
}

func (m *Manager) RunBenchmark() (map[string]any, error) {
	port := m.ActiveCoordinatorPort()
	if !m.IsCoordinatorRunning() && !IsCoordinatorHttpAlive(port) {
		return nil, fmt.Errorf("start the Coordinator first before running a benchmark (no llama-server on 127.0.0.1:%d)", port)
	}
	if err := m.WaitForCoordinatorReady(90 * time.Second); err != nil {
		return nil, err
	}
	s := m.GetSettings()
	payload, _ := json.Marshal(map[string]any{
		"messages":    []map[string]string{{"role": "user", "content": "Count from 1 to 20 separated by spaces and nothing else."}},
		"max_tokens":  48,
		"temperature": 0.0,
	})
	t0 := time.Now()
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", m.ActiveCoordinatorPort()), "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	elapsed := time.Since(t0).Seconds()
	var parsed struct {
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(raw, &parsed)
	toks := parsed.Usage.CompletionTokens
	if toks <= 0 {
		toks = 25
	}
	tps := 0.0
	if elapsed > 0 {
		tps = float64(int((float64(toks)/elapsed)*10)) / 10.0
	}
	workers := m.Discovery.ListNodes(&s)
	activeWorkers := 0
	for _, w := range workers {
		if w.RpcPortReachable {
			activeWorkers++
		}
	}
	return map[string]any{
		"tokensGenerated": toks,
		"elapsedSec":      float64(int(elapsed*100)) / 100.0,
		"tokensPerSec":    tps,
		"activeWorkers":   activeWorkers,
	}, nil
}

func (m *Manager) checkPin(r *http.Request) bool {
	pin := m.GetSettings().AuthPin
	if pin == "" {
		return true
	}
	got := r.Header.Get("X-LlamaMesh-Pin")
	if got == "" {
		got = r.URL.Query().Get("pin")
	}
	return got == pin
}

func buildSharedLibCommand(exePath string, args []string) *exec.Cmd {
	cmd := exec.Command(exePath, args...)
	exeDir := filepath.Dir(exePath)
	cmd.Dir = exeDir

	envList := os.Environ()
	switch goruntime.GOOS {
	case "linux":
		cur := os.Getenv("LD_LIBRARY_PATH")
		envList = append(envList, "LD_LIBRARY_PATH="+exeDir+string(os.PathListSeparator)+cur)
	case "darwin":
		cur := os.Getenv("DYLD_LIBRARY_PATH")
		envList = append(envList, "DYLD_LIBRARY_PATH="+exeDir+string(os.PathListSeparator)+cur)
	case "windows":
		cur := os.Getenv("PATH")
		envList = append(envList, "PATH="+exeDir+string(os.PathListSeparator)+cur)
	}
	cmd.Env = envList
	return cmd
}

func streamPipe(r io.ReadCloser, log *RingLog, prefix string) {
	streamPipeWithHook(r, log, prefix, nil)
}

func streamPipeWithHook(r io.ReadCloser, log *RingLog, prefix string, onLine func(string)) {
	if r == nil {
		return
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 512*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if line != "" {
			log.Append(prefix, line)
			if onLine != nil {
				onLine(line)
			}
		}
	}
}

func writeJson(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
