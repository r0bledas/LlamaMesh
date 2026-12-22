package models

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const Version = "1.0.11"

type ClusterSettings struct {
	NodeID                    string             `json:"nodeId"`
	NodeName                  string             `json:"nodeName"`
	NodeRole                  string             `json:"nodeRole"` // "coordinator" or "worker"
	RoleEpochUnix             int64              `json:"roleEpochUnix"`
	ModelsDirectory           string             `json:"modelsDirectory"`
	ExtraModelDirectories     []string           `json:"extraModelDirectories"`
	LlamaBinDirectory         string             `json:"llamaBinDirectory"`
	RoutingMode               string             `json:"routingMode"` // "smart", "always-mesh", "local-only"
	CoordinatorHost           string             `json:"coordinatorHost"`
	CoordinatorPort           int                `json:"coordinatorPort"`
	AgentPort                 int                `json:"agentPort"`
	DiscoveryPort             int                `json:"discoveryPort"`
	RpcPort                   int                `json:"rpcPort"`
	WebGuiPort                int                `json:"webGuiPort"`
	AuthPin                   string             `json:"authPin"`
	WorkerShareRatio          float64            `json:"workerShareRatio"`
	WorkerMaxMemoryMb         int64              `json:"workerMaxMemoryMb"`
	UnrestrictedMemory        bool               `json:"unrestrictedMemory"`
	RpcDevice                 string             `json:"rpcDevice"`
	CustomTensorSplit         string             `json:"customTensorSplit"`
	ExtraServerArgs           string             `json:"extraServerArgs"`
	ExtraWorkerArgs           string             `json:"extraWorkerArgs"`
	WorkerEnableDiskCache     bool               `json:"workerEnableDiskCache"`
	PreventSleep              bool               `json:"preventSleep"`
	IncludeCoordinatorCompute bool               `json:"includeCoordinatorCompute"`
	AllowTailscale            bool               `json:"allowTailscale"`
	SelectedModelPath         string             `json:"selectedModelPath"`
	Inference                 InferenceSettings  `json:"inference"`
	SavedWorkers              []SavedWorkerEntry `json:"savedWorkers"`
}

type InferenceSettings struct {
	Threads        int     `json:"threads"`
	GpuLayers      int     `json:"gpuLayers"`
	ContextSize    int     `json:"contextSize"`
	BatchSize      int     `json:"batchSize"`
	UBatchSize     int     `json:"uBatchSize"`
	KvCacheTypeK   string  `json:"kvCacheTypeK"`
	KvCacheTypeV   string  `json:"kvCacheTypeV"`
	FlashAttention string  `json:"flashAttention"`
	Mlock          bool    `json:"mlock"`
	NoMmap         bool    `json:"noMmap"`
	Temperature    float64 `json:"temperature"`
	TopP           float64 `json:"topP"`
	TopK           int     `json:"topK"`
	MinP           float64 `json:"minP"`
	RepeatPenalty  float64 `json:"repeatPenalty"`
	RepeatLastN    int     `json:"repeatLastN"`
	MaxTokens      int     `json:"maxTokens"`
}

type SavedWorkerEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Host           string `json:"host"`
	RpcPort        int    `json:"rpcPort"`
	AgentPort      int    `json:"agentPort"`
	IsRawRpcOnly   bool   `json:"isRawRpcOnly"`
	Enabled        bool   `json:"enabled"`
	ManualMemoryMb int64  `json:"manualMemoryMb"`
}

type TransportLink struct {
	Type      string  `json:"type"` // "direct-ethernet", "lan", "tailscale"
	IP        string  `json:"ip"`
	LatencyMs float64 `json:"latencyMs"`
	Reachable bool    `json:"reachable"`
}

type NodeTelemetry struct {
	Protocol         string   `json:"protocol"`
	NodeID           string   `json:"nodeId"`
	NodeName         string   `json:"nodeName"`
	OsDescription    string   `json:"osDescription"`
	PlatformTag      string   `json:"platformTag"`
	PrimaryIP          string                `json:"primaryIp"`
	DirectEthernetIP   string                `json:"directEthernetIp,omitempty"`
	TailscaleIP        string                `json:"tailscaleIp"`
	LinkType           string                `json:"linkType,omitempty"` // "direct-ethernet", "lan", "tailscale"
	AvailableLinks     []TransportLink       `json:"availableLinks,omitempty"`
	AllIPs             []string              `json:"allIps"`
	CpuCores         int      `json:"cpuCores"`
	TotalRamMb       int64    `json:"totalRamMb"`
	AvailableRamMb   int64    `json:"availableRamMb"`
	SafeRpcMemoryMb  int64    `json:"safeRpcMemoryMb"`
	GpuSummary       string   `json:"gpuSummary"`
	AgentPort        int      `json:"agentPort"`
	RpcPort          int      `json:"rpcPort"`
	RpcRunning       bool     `json:"rpcRunning"`
	RpcPortReachable bool     `json:"rpcPortReachable"`
	AuthRequired     bool     `json:"authRequired"`
	IsRawRpcOnly       bool                  `json:"isRawRpcOnly"`
	LlamaVersion       string                `json:"llamaVersion"`
	LatencyMs          float64               `json:"latencyMs"`
	LastSeenUnix       int64                 `json:"lastSeenUnix"`
	NodeRole           string                `json:"nodeRole,omitempty"`
	RoleEpochUnix      int64                 `json:"roleEpochUnix,omitempty"`
	CoordinatorRunning bool                  `json:"coordinatorRunning"`
	CoordinatorPort    int                   `json:"coordinatorPort,omitempty"`
	WebGuiPort         int                   `json:"webGuiPort,omitempty"`
	ActiveModelName    string                `json:"activeModelName,omitempty"`
	ActiveAllocations  []NodeAllocationSlice `json:"activeAllocations,omitempty"`
}

type GgufModelInfo struct {
	FilePath        string  `json:"filePath"`
	FileName        string  `json:"fileName"`
	SizeBytes       int64   `json:"sizeBytes"`
	SizeMb          int64   `json:"sizeMb"`
	SizeGb          float64 `json:"sizeGb"`
	GgufVersion     uint32  `json:"ggufVersion"`
	TensorCount     uint64  `json:"tensorCount"`
	Architecture    string  `json:"architecture"`
	ModelName       string  `json:"modelName"`
	Quantization    string  `json:"quantization"`
	BlockCount      int     `json:"blockCount"`
	ContextLength   int     `json:"contextLength"`
	EmbeddingLength int     `json:"embeddingLength"`
	ExpertCount     int     `json:"expertCount,omitempty"`
	ExpertUsedCount int     `json:"expertUsedCount,omitempty"`
	IsMmproj        bool    `json:"isMmproj"`
	IsNonChat       bool    `json:"isNonChat"`
}

type ClusterFitPlan struct {
	Fits                   bool                  `json:"fits"`
	FitLevel               string                `json:"fitLevel"`
	FitScore               int                   `json:"fitScore"`
	MemUtilizationPct      float64               `json:"memUtilizationPct"`
	EstimatedTps           float64               `json:"estimatedTps"`
	IsMoE                  bool                  `json:"isMoE,omitempty"`
	WeightsMb              int64                 `json:"weightsMb"`
	KvCacheMb              int64                 `json:"kvCacheMb"`
	ComputeOverheadMb      int64                 `json:"computeOverheadMb"`
	RequiredTotalMb        int64                 `json:"requiredTotalMb"`
	CoordinatorAvailableMb int64                 `json:"coordinatorAvailableMb"`
	WorkersPooledMb        int64                 `json:"workersPooledMb"`
	TotalClusterMb         int64                 `json:"totalClusterMb"`
	RoutingUsed            string                `json:"routingUsed"`
	ResolvedPort           int                   `json:"resolvedPort"`
	RpcEndpointsArg        string                `json:"rpcEndpointsArg"`
	TensorSplitArg         string                `json:"tensorSplitArg"`
	ResolvedCommandLine    string                `json:"resolvedCommandLine"`
	CliArgs                []string              `json:"cliArgs"`
	Allocations            []NodeAllocationSlice `json:"allocations"`
	Warnings               []string              `json:"warnings"`
	Suggestions            []string              `json:"suggestions"`
}

type NodeAllocationSlice struct {
	Name          string  `json:"name"`
	Endpoint      string  `json:"endpoint"`
	ContributedMb int64   `json:"contributedMb"`
	SplitPercent  float64 `json:"splitPercent"`
}

type DoctorCheckItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"` // PASS, WARN, FAIL
	Detail    string `json:"detail"`
	FixHint   string `json:"fixHint"`
	AutoFixed bool   `json:"autoFixed"`
}

func DefaultSettings() ClusterSettings {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "llamamesh-node"
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	threads := runtime.NumCPU() - 1
	if threads < 1 {
		threads = 1
	}
	return ClusterSettings{
		NodeID:                    hex.EncodeToString(b),
		NodeName:                  host,
		NodeRole:                  "coordinator",
		RoleEpochUnix:             0,
		ModelsDirectory:           "models",
		ExtraModelDirectories:     []string{},
		LlamaBinDirectory:         "llama.cpp",
		RoutingMode:               "smart",
		CoordinatorHost:           "0.0.0.0",
		CoordinatorPort:           8080,
		AgentPort:                 50050,
		DiscoveryPort:             50051,
		RpcPort:                   50052,
		WebGuiPort:                5050,
		AuthPin:                   "",
		WorkerShareRatio:          0.70,
		WorkerMaxMemoryMb:         0,
		WorkerEnableDiskCache:     true,
		PreventSleep:              true,
		IncludeCoordinatorCompute: true,
		SelectedModelPath:         "",
		Inference: InferenceSettings{
			Threads:        threads,
			GpuLayers:      999,
			ContextSize:    8192,
			BatchSize:      2048,
			UBatchSize:     512,
			KvCacheTypeK:   "f16",
			KvCacheTypeV:   "f16",
			FlashAttention: "auto",
			Mlock:          false,
			NoMmap:         false,
			Temperature:    0.70,
			TopP:           0.90,
			TopK:           40,
			MinP:           0.05,
			RepeatPenalty:  1.10,
			RepeatLastN:    64,
			MaxTokens:      -1,
		},
		SavedWorkers: []SavedWorkerEntry{},
	}
}

func (s ClusterSettings) EffectiveRole() string {
	if strings.EqualFold(strings.TrimSpace(s.NodeRole), "worker") {
		return "worker"
	}
	return "coordinator"
}

func isMessyHostDir(dir string) bool {
	base := strings.ToLower(filepath.Base(filepath.Clean(dir)))
	return base == "downloads" || base == "desktop" || base == "tmp" || base == "temp"
}

func ExecutableDir() (string, bool) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "", false
	}
	dir := filepath.Dir(exe)
	inMacAppBundle := runtime.GOOS == "darwin" && (strings.Contains(exe, ".app/Contents/") || strings.Contains(exe, "AppTranslocation"))
	if inMacAppBundle || isMessyHostDir(dir) {
		return dir, false
	}
	probe := filepath.Join(dir, ".llamamesh_probe")
	if err := os.WriteFile(probe, []byte("ok"), 0644); err != nil {
		return dir, false
	}
	_ = os.Remove(probe)
	return dir, true
}

func IsExePortableActive() bool {
	dir, ok := ExecutableDir()
	if !ok {
		return false
	}
	_, hasMarker := os.Stat(filepath.Join(dir, "portable.txt"))
	_, hasSettings := os.Stat(filepath.Join(dir, "settings.json"))
	return hasMarker == nil || hasSettings == nil
}

func SetExePortableMode(enable bool, current ClusterSettings) (string, error) {
	dir, ok := ExecutableDir()
	if enable {
		if !ok {
			return PortableRoot(), os.ErrPermission
		}
		marker := filepath.Join(dir, "portable.txt")
		if err := os.WriteFile(marker, []byte("LlamaMesh portable mode enabled\n"), 0644); err != nil {
			return PortableRoot(), err
		}
		_ = current.Save()
		return PortableRoot(), nil
	}
	if dir != "" {
		_ = os.Remove(filepath.Join(dir, "portable.txt"))
		oldSet := filepath.Join(dir, "settings.json")
		if _, err := os.Stat(oldSet); err == nil {
			_ = os.Rename(oldSet, filepath.Join(dir, "settings.portable.bak"))
		}
	}
	_ = current.Save()
	return PortableRoot(), nil
}

func PortableRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("LLAMAMESH_HOME")); envRoot != "" {
		_ = os.MkdirAll(envRoot, 0755)
		return envRoot
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		// Never write mutable data inside a macOS .app bundle, AppTranslocation, Downloads, Desktop, or Temp.
		inMacAppBundle := runtime.GOOS == "darwin" && (strings.Contains(exe, ".app/Contents/") || strings.Contains(exe, "AppTranslocation"))
		if !inMacAppBundle && !isMessyHostDir(dir) {
			// Opt-in portable mode: only store data beside the binary if portable.txt or settings.json already exists there.
			_, hasPortableMarker := os.Stat(filepath.Join(dir, "portable.txt"))
			_, hasExistingSettings := os.Stat(filepath.Join(dir, "settings.json"))
			if hasPortableMarker == nil || hasExistingSettings == nil {
				probe := filepath.Join(dir, ".llamamesh_probe")
				if err := os.WriteFile(probe, []byte("ok"), 0644); err == nil {
					_ = os.Remove(probe)
					return dir
				}
			}
		}
	}
	if runtime.GOOS == "windows" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			dir := filepath.Join(localApp, "LlamaMesh")
			_ = os.MkdirAll(dir, 0755)
			return dir
		}
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		cfgDir = "."
	}
	dir := filepath.Join(cfgDir, "LlamaMesh")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func SettingsPath() string {
	return filepath.Join(PortableRoot(), "settings.json")
}

func LoadSettings() ClusterSettings {
	p := SettingsPath()
	if raw, err := os.ReadFile(p); err == nil {
		s := DefaultSettings()
		if json.Unmarshal(raw, &s) == nil {
			if s.SavedWorkers == nil {
				s.SavedWorkers = []SavedWorkerEntry{}
			}
			if s.ExtraModelDirectories == nil {
				s.ExtraModelDirectories = []string{}
			}
			if s.RoutingMode == "" {
				s.RoutingMode = "smart"
			}
			if s.NodeRole == "" {
				s.NodeRole = "coordinator"
			}
			return s
		}
	}
	fresh := DefaultSettings()
	_ = fresh.Save()
	return fresh
}

func (s *ClusterSettings) Save() error {
	p := SettingsPath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0644)
}

func (s *ClusterSettings) ResolveModelsDir() string {
	dir := s.ModelsDirectory
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(PortableRoot(), dir)
	}
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func (s *ClusterSettings) ResolveLlamaBinDir() string {
	dir := s.LlamaBinDirectory
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(PortableRoot(), dir)
	}
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func (s *ClusterSettings) ResolveDepotDir() string {
	dir := filepath.Join(PortableRoot(), "depot")
	_ = os.MkdirAll(dir, 0755)
	return dir
}
