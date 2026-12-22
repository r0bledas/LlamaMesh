<h1 align="center">LlamaMesh</h1>

<p align="center">
  <strong>Zero-config, cross-platform distributed RPC cluster orchestrator for llama.cpp</strong><br>
  <em>Pool RAM &amp; GPUs across Windows, macOS, Linux, and Tailscale in 60 seconds — Native WinForms GUI, Embedded Web Studio, Interactive Wizard &amp; CLI</em>
</p>

<p align="center">
  <a href="https://github.com/r0bledas/LlamaMesh/releases/latest"><img src="https://img.shields.io/github/v/release/r0bledas/LlamaMesh?style=flat-square&color=ffffff" alt="Latest Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square" alt="License: MIT" /></a>
  <img src="https://img.shields.io/badge/Windows-x64%20%7C%20ARM64-0078D6?style=flat-square&logo=windows" alt="Windows" />
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20Intel-000000?style=flat-square&logo=apple" alt="macOS" />
  <img src="https://img.shields.io/badge/Linux-x64%20%7C%20ARM64-333333?style=flat-square&logo=linux" alt="Linux" />
</p>

Raw `llama.cpp` includes a native distributed backend (`rpc-server`) capable of pooling memory across heterogeneous machines (Vulkan, Metal, CUDA, and CPU) to run large GGUF models that exceed a single computer's RAM. Setting it up manually, however, requires hunting down compatible binaries, tracking changing LAN IP addresses, fixing silent firewall blocks, setting `LD_LIBRARY_PATH`, and hand-calculating `--tensor-split` weights.

**LlamaMesh** brings the **"It Just Works"** philosophy of [eLlama](https://github.com/r0bledas/eLlama) to distributed `llama.cpp` RPC clustering — packaged as a tiny (~5 MB), zero-dependency native executable across every desktop and server platform, paired with a native Windows Forms desktop app (`LlamaMesh-Desktop.exe`).

<p align="center">
  <img src="docs/studio-preview.png?v=1.0.12" alt="LlamaMesh Web Studio Preview" width="94%" />
</p>

---

## Key Features

- **Zero-Config Triple-Layer Auto-Discovery**: Automatically finds worker nodes via UDP subnet broadcasts (`:50051`), parallel 64-worker `/24` LAN probing (`:50050`), and **Tailscale** mesh peer inspection (`tailscale status --json`), plus standalone raw `rpc-server` / Nintendo Switch [LlamaNX](https://github.com/r0bledas/LlamaNX) (`:50052`) detection.
- **1-Click `llama.cpp` Installer, Cross-OS Preload Depot & Zero-Internet LAN Sharing**: Auto-detects host OS, CPU architecture, and GPU (Vulkan on Windows/Linux, Metal on macOS) to download official `ggml-org/llama.cpp` releases — plus `llamamesh preload-binaries` pre-caches **all Windows, macOS, and Linux binaries** into a built-in HTTP LAN Sharing Depot (`http://<host-ip>:50050/depot`) so air-gapped peers on an offline Ethernet switch can install and join in 2 seconds with zero internet.
- **Smart Local-First vs. Distributed Mesh Routing**: Automatically runs small models locally for 3–5x faster token generation when they already fit comfortably on your Coordinator, engaging network RPC splitting only when a model needs pooled cluster RAM (or when **Force Distributed Mesh** is selected).
- **Binary GGUF Header Inspector & Memory-Fit Planner**: Parses `.gguf` v2/v3 metadata directly in place (zero file copying, auto-filtering `mmproj` vision projectors) to calculate exact Model Weights + KV Cache (`f16`, `q8_0`, `q4_0`) RAM requirements and proportional `--tensor-split` flags before launch.
- **Sensible Defaults, Zero Handcuffs (Full Power-User Override)**: Defaults worker contributions to 70% of free RAM for out-of-the-box safety, while giving power users 100% unrestricted overrides: exact MB (`--mem 15360`), completely uncapped memory (`--no-mem-cap`), arbitrary context lengths (`0` for native max or any integer), any KV cache quantization (`f16`, `bf16`, `q8_0`, `q5_1`, `q4_0`, `iq4_nl`), custom `--ts` tensor-split weights, `-d` GPU device selection, and verbatim raw CLI flag passthrough (`--extra`) to `llama-server` and `ggml-rpc-server`.
- **Live Hugging Face GGUF Hub Search & Quantization Picker**: Search Hugging Face GGUF repositories live from Web Studio or CLI (`llamamesh search`), inspect every `.gguf` quantization with exact GB sizes and live `[FITS POOL]` cluster RAM badges (`llamamesh files <owner/repo>`), pull via `owner/repo[:Q4_K_M]` shorthand (`llamamesh pull`), or zero-copy link existing **LM Studio** and **Downloads** GGUF folders.
- **Four Interfaces in Every Distribution**:
  1. **Native Windows Desktop GUI** (`LlamaMesh-Desktop.exe`, .NET 10 WinForms)
  2. **Embedded Air-Gapped Web Studio GUI + Built-in Chat** (`llamamesh gui`, zero CDNs)
  3. **Interactive Beginner Terminal Wizard** (`llamamesh` with no arguments)
  4. **Scriptable CLI & Detached SSH Daemon** (`join --daemon`, `up --mesh`, `stop`, `discover`, `search`, `files`, `pull`, `plan`, `doctor --fix`, `bench`, `prompt`)
- **Pre-Flight Cluster Doctor (`llamamesh doctor --fix`)**: Diagnoses and auto-remediates firewall rules, missing binaries, `--rpc` build support, port conflicts, and high-latency Wi-Fi links.

---

## 60-Second Quick Start

### 1. On Any Helper Computer (Worker)
Double-click `LlamaMesh-Desktop.exe` (or run `llamamesh gui`) and click **JOIN MESH AS WORKER** — or run one command in a terminal:
```sh
llamamesh join
```

### 2. On Your Main Computer (Coordinator)
Open `LlamaMesh-Desktop.exe` or `llamamesh gui`, select (or download) a `.gguf` model, verify the **CLUSTER MEMORY FIT** bar, and click **START CLUSTER & SERVE** — or run:
```sh
llamamesh up
```

Your cluster immediately serves both the built-in **Web Studio Chat** (`http://127.0.0.1:5050`) and a standard **OpenAI-compatible API** (`http://<coordinator-ip>:8080/v1`) ready for Cursor, Continue, Open WebUI, AnythingLLM, or Python.

---

## Visual Studio Gallery (Live Two-Machine Cluster)

### 1. Cluster Mesh Dashboard & Per-Node Tensor Split
<p align="center">
  <img src="docs/screenshot-cluster.png?v=1.0.12" alt="LlamaMesh Cluster Mesh Dashboard" width="94%" />
</p>

### 2. Live Hugging Face GGUF Hub Search & Cluster RAM-Fit Quantization Picker
<p align="center">
  <img src="docs/screenshot-hub.png?v=1.0.12" alt="LlamaMesh Hugging Face Models Hub" width="94%" />
</p>

### 3. Built-in Distributed Cluster Chat & OpenAI API Endpoint
<p align="center">
  <img src="docs/screenshot-chat.png?v=1.0.12" alt="LlamaMesh Built-in Cluster Chat" width="94%" />
</p>

### 4. Unrestricted Engine & Memory Controls (Zero Locked Dropdowns)
<p align="center">
  <img src="docs/screenshot-settings.png?v=1.0.12" alt="LlamaMesh Unrestricted Engine Settings" width="94%" />
</p>

### 5. Pre-Flight Cluster Doctor & Zero-Internet LAN Binary Sharing Depot
| Pre-Flight Cluster Doctor | Offline LAN Binary Sharing Portal (`/depot`) |
| :---: | :---: |
| <img src="docs/screenshot-doctor.png?v=1.0.12" alt="LlamaMesh Pre-Flight Doctor" width="100%" /> | <img src="docs/screenshot-depot.png?v=1.0.12" alt="LlamaMesh LAN Binary Sharing Depot" width="100%" /> |

### 6. Live Distributed `llama-server` & `ggml-rpc` Engine Logs
<p align="center">
  <img src="docs/screenshot-logs.png?v=1.0.12" alt="LlamaMesh Engine Logs" width="94%" />
</p>

---

## Supported Platforms & Release Binaries

| Platform | Release Artifact | Contents |
| :--- | :--- | :--- |
| **Windows x64 (Desktop + CLI)** | `LlamaMesh-Desktop.exe` & `llamamesh-windows-amd64.exe` | Native WinForms Desktop GUI + standalone CLI/Web Studio |
| **Windows ARM64** | `llamamesh-windows-arm64.exe` | Single-file CLI + TUI Wizard + Web Studio GUI |
| **macOS Apple Silicon (M1–M4)** | `LlamaMesh-macos-arm64.zip` | Unified ad-hoc signed `LlamaMesh.app` (double-click GUI + embedded `llamamesh` CLI) |
| **macOS Intel (x64)** | `LlamaMesh-macos-amd64.zip` | Unified ad-hoc signed `LlamaMesh.app` (double-click GUI + embedded `llamamesh` CLI) |
| **Linux x64** | `llamamesh-linux-amd64` | Static zero-dependency binary (`CGO_ENABLED=0`) |
| **Linux ARM64 (RPi 4/5, Jetson)** | `llamamesh-linux-arm64` | Static zero-dependency binary (`CGO_ENABLED=0`) |

### One-Line Installers
- **macOS / Linux**:
  ```sh
  curl -fsSL https://raw.githubusercontent.com/r0bledas/LlamaMesh/main/packaging/install.sh | sh
  ```
- **Windows PowerShell (Per-User, No Admin UAC Required)**:
  ```powershell
  irm https://raw.githubusercontent.com/r0bledas/LlamaMesh/main/packaging/install.ps1 | iex
  ```

---

## Portable Directory Layout

Like `eLlama`, LlamaMesh runs 100% portably from any folder, external SSD, or air-gapped USB flash drive:

```text
LlamaMesh-Portable/
├── LlamaMesh-Desktop.exe    # Native Windows WinForms launcher (win-x64)
├── llamamesh(.exe)          # Cross-platform CLI + Wizard + Embedded Web Studio
├── settings.json            # Portable cluster & inference configuration
├── models/                  # Drop .gguf files here (executed zero-copy in place)
└── llama.cpp/               # Auto-downloaded official llama.cpp binaries (rpc-server, llama-server)
```

---

## Documentation

- [**Beginner 3-Minute Setup Guide**](docs/GETTING_STARTED.md)
- [**Two-Machine Live Beginner Field Test & Friction Log**](docs/BEGINNER_FIELD_TEST.md)
- [**CLI, Ports & Settings Reference**](docs/CLI_REFERENCE.md)
- [**Troubleshooting & FAQ (Firewalls, Wi-Fi vs. Ethernet, KV Cache, Air-Gapped USB)**](docs/TROUBLESHOOTING_FAQ.md)
- [**Competitive Ecosystem Research**](docs/COMPETITIVE_RESEARCH.md)
- [**Changelog**](CHANGELOG.md)

---

## Building from Source

Requires Go 1.22+ (and .NET 10 SDK on Windows if building `LlamaMesh-Desktop.exe`):

```bash
git clone https://github.com/r0bledas/LlamaMesh.git
cd LlamaMesh
go test -v ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o llamamesh ./cmd/llamamesh
```

To build all 6 cross-platform binaries, the Windows Portable ZIP, the macOS `.app` bundle, and `SHA256SUMS.txt`:
```powershell
powershell -ExecutionPolicy Bypass -File .\packaging\build-all.ps1
```

---

## Credits & License

- Built by **Raudel ([r0bledas](https://github.com/r0bledas))** as the distributed cluster counterpart to [**eLlama**](https://github.com/r0bledas/eLlama) and [**LlamaNX**](https://github.com/r0bledas/LlamaNX).
- Powered by [**Georgi Gerganov & the llama.cpp community**](https://github.com/ggml-org/llama.cpp).
- Licensed under the [MIT License](LICENSE). See [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
