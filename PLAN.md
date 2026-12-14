# eLlama-RPC — Extensive Architecture & Implementation Plan

Repository: `https://github.com/r0bledas/eLlama-RPC`
License: MIT
Inspiration: [`r0bledas/eLlama`](https://github.com/r0bledas/eLlama) & [`r0bledas/Offline-AI-Cluster`](https://github.com/r0bledas/Offline-AI-Cluster)

## 1. Mission & Design Philosophy

Make distributed `llama.cpp` (`ggml-rpc`) multi-machine LLM clustering genuinely effortless for complete beginners while preserving deep, transparent controls for power users:
- **Zero-Runtime Self-Contained Binaries** across all 6 desktop/server targets:
  - `win-x64` (`eLlama-RPC.exe` Native WinForms Desktop GUI + `ellama-rpc.exe` Universal CLI/TUI/WebGUI)
  - `win-arm64` (`ellama-rpc.exe`)
  - `osx-arm64` (`ellama-rpc` + `eLlama-RPC.app` bundle wrapper for Apple Silicon M1–M4)
  - `osx-x64` (`ellama-rpc` for Intel Mac)
  - `linux-x64` (`ellama-rpc` for Ubuntu/Debian/Fedora/Arch/Kali/Proxmox)
  - `linux-arm64` (`ellama-rpc` for Raspberry Pi 4/5, Jetson, ARM64 servers)
- **Strict `eLlama` Brand Discipline**:
  - Zero emojis anywhere in UI, CLI output, code, logs, or documentation.
  - 100% portable folder layout (`settings.json`, `models/`, `llama.cpp/`, `logs/` alongside the executable).
  - Zero-copy in-place `.gguf` execution (never duplicates multi-GB weights into opaque blob stores).
  - Transparent orchestration (always shows the exact resolved `rpc-server` and `llama-server --rpc ...` command lines).

## 2. Beginner Hiccup Elimination Matrix

1. **Missing or Mismatched `llama.cpp` Binaries** -> `LlamaBinaryManager` queries `ggml-org/llama.cpp` GitHub Releases, auto-selects the right asset for the host OS/arch/GPU (Vulkan/Metal/CPU), downloads with progress, extracts `rpc-server` + `llama-server` + `llama-cli` + shared libraries, sets POSIX `+x` permissions, and verifies `--rpc` support. Also supports offline `.zip`/`.tar.gz` or folder import.
2. **Manual IP Configuration & DHCP Drift** -> `ClusterDiscoveryService` combines:
   - UDP LAN Broadcast Beacon (`port 50051`, 2s heartbeat with node telemetry).
   - Active LAN `/24` fast async TCP probe (`port 50050`) when UDP broadcast is filtered by routers.
   - Tailscale Mesh Auto-Discovery (parses `tailscale status --json` if Tailscale is installed, discovering remote nodes across Tailscale automatically).
3. **Firewall Silent Hangs** -> `ClusterDoctor` runs 10 automated pre-flight checks (binaries, `ggml-rpc` capability, port conflicts, Windows Firewall / Linux UFW / macOS socket reachability, free RAM cushion, worker RPC TCP handshake, version alignment, sleep-inhibitor availability) and provides 1-click / 1-command auto-remediation (`ellama-rpc doctor --fix`).
4. **Laptop OOM / Freeze from Over-Sharing RAM** -> `HardwareProbe` detects exact Total & Available physical RAM across Windows, macOS, and Linux, defaulting worker allocation to 70% of currently available RAM with a hard OS safety floor.
5. **Guessing Whether a Model Fits & Calculating `--tensor-split`** -> `GgufInspector` parses `.gguf` binary headers directly (architecture, layer count, context length, quantization, auto-hiding `mmproj` files) and `ClusterPlanner` computes exact Model + KV Cache memory requirements across selected workers, auto-generating proportional `--tensor-split` weights and warning before launch if memory is insufficient.
6. **SSHing into Multiple Machines to Start Workers** -> `WorkerAgentServer` (`port 50050`) exposes a lightweight local HTTP JSON control API (protected by optional pairing PIN/token) allowing the Coordinator GUI/CLI to start, stop, restart, configure RAM caps, stream logs, and benchmark `rpc-server` remotely.
7. **Laptop Sleep Killing Inference Mid-Prompt** -> `SleepInhibitor` prevents idle sleep while a Worker or Coordinator is actively serving (`SetThreadExecutionState` on Windows, `caffeinate -i` on macOS, `systemd-inhibit` on Linux).

## 3. Solution Structure (`C:\Users\T450\Utilities\Projects\eLlama-RPC`)

```text
eLlama-RPC/
├── eLlama-RPC.sln
├── PRODUCT.md
├── PLAN.md
├── README.md
├── LICENSE
├── THIRD-PARTY-NOTICES.md
├── docs/
│   ├── GETTING_STARTED.md       # Complete beginner 3-minute step-by-step guide
│   ├── ARCHITECTURE.md          # How llama.cpp GGML RPC & auto-discovery work
│   ├── CLI_REFERENCE.md         # Every CLI command, flag, and exit code
│   ├── TROUBLESHOOTING_FAQ.md   # Every common hiccup (firewalls, Wi-Fi vs Ethernet, VRAM, Tailscale)
│   └── OFFLINE_AIRGAPPED.md     # Running 100% offline from USB / external HDD
├── src/
│   ├── eLlamaRpc.Core/          # Cross-platform .NET 10 library
│   │   ├── Models/              # ClusterConfig, NodeInfo, GgufModelInfo, DoctorReport
│   │   ├── System/              # HardwareProbe, SleepInhibitor, FirewallHelper
│   │   ├── Binaries/            # LlamaBinaryManager (auto-download, update, offline import)
│   │   ├── Gguf/                # GgufInspector & ClusterPlanner (memory fit + tensor split)
│   │   ├── Discovery/           # ClusterDiscoveryService (UDP beacon + LAN scan + Tailscale)
│   │   ├── Runtime/             # RpcWorkerProcess, CoordinatorProcess, WorkerAgentServer
│   │   ├── Diagnostics/         # ClusterDoctor & ClusterBenchmark
│   │   └── WebUi/               # Embedded air-gapped /raudesign Web Studio + Built-in Chat UI
│   ├── eLlamaRpc.Cli/           # Cross-platform single-file binary (CLI + Interactive TUI + Web GUI)
│   └── eLlamaRpc.WinForms/      # Native Windows Desktop GUI (eLlama-RPC.exe)
├── packaging/
│   ├── build-all.ps1            # Builds self-contained binaries + portable ZIPs for all 6 targets
│   ├── build-all.sh             # POSIX build & macOS .app packager
│   ├── install.sh               # One-liner Linux/macOS installer
│   ├── install.ps1              # One-liner Windows per-user installer
│   └── macos/                   # macOS .app bundle template (Info.plist + launcher)
├── tests/
│   └── eLlamaRpc.Tests/         # Automated unit & integration tests (GGUF parser, discovery, agent, planner)
└── .github/workflows/
    └── release.yml              # GitHub Actions matrix building Windows, macOS, and Linux binaries + GitHub Release
```
