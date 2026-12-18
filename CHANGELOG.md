# Changelog

All notable changes to **LlamaMesh** are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/).

## [1.0.6] - 2026-12-17

### Added
- **Separate `PRELOAD LLAMAMESH` & `PRELOAD LLAMA.CPP` Controls**: Split binary preloading into independent buttons across Web Studio, Windows Desktop, and the TUI wizard (`POST /api/preload-depot` accepts `{"target": "llamamesh" | "llama.cpp" | "all"}`).
- **Concurrent Per-File Cancellable Download Manager (`runtime`, `binaries`, `webui`)**:
  - Replaced the single monolithic sequential preload with up to 3 parallel per-file downloads (`DownloadFileWithContext`), real-time byte progress (`bytesDone` / `bytesTotal` / `percent`), and a **60-second idle/stall watchdog** so a stuck GitHub CDN connection aborts cleanly instead of hanging other files.
  - Added `POST /api/downloads/cancel` (single item or Cancel All) and `POST /api/downloads/clear` endpoints.
- **Bottom-Right `/raudesign` Download Popup Card & Downloaded Files Viewer**:
  - Floating bottom-right monochrome download manager card in Web Studio showing every file with its own progress bar, uniform status badge, MB transferred, per-file cancel button (`X`), `CANCEL ALL`, `CLEAR`, `FILES`, and minimize/restore toggle.
  - Searchable `VIEW DOWNLOADED` modal (`Esc` to close, `/` to filter) listing every cached LlamaMesh binary, `llama.cpp` engine archive, and local GGUF model, plus matching `DOWNLOADS` tab in Windows Desktop.

## [1.0.5] - 2026-12-17

### Changed
- **Preload ALL `llama.cpp` Engine Backends & CUDA Runtimes (`preload-binaries` / `/api/preload-depot`)**: `PreloadAllPlatforms` now caches every official `llama-*-bin-*` and `cudart-llama-*` archive from the latest `ggml-org/llama.cpp` release — covering CPU, Vulkan, Metal, CUDA, ROCm/HIP, SYCL, OpenVINO, OpenCL, Snapdragon, and Android across Windows, macOS, and Linux (while skipping `-ui.tar.gz`, `xcframework`, and checksum files).
- **Explicit Backend Selection (`binaries`)**: `SelectBestAssetWithCaps` now allows `opencl` and `snapdragon` when explicitly requested via `preferBackend`.

## [1.0.4] - 2026-12-17

### Fixed
- **Unified macOS Releases (Single Apple Silicon & Single Intel `.app` Bundle)**: Removed duplicate standalone `llamamesh-macos-arm64` / `llamamesh-macos-amd64` release files. Releases now publish only two unified macOS packages — `LlamaMesh-macos-arm64.zip` (Apple Silicon) and `LlamaMesh-macos-amd64.zip` (Intel) — each containing a properly built `LlamaMesh.app` (with the `llamamesh` CLI inside `Contents/MacOS/llamamesh`).
- **Fixed macOS `.app` Launch, Permissions, & Code Signing**:
  - Built and archived macOS `.app` bundles on a native `macos-latest` GitHub Actions runner with `chmod 755`, ad-hoc `codesign --force --deep --sign -` (required for Apple Silicon execution), `codesign --verify --deep --strict`, and `ditto -c -k --sequesterRsrc --keepParent` to preserve Unix executable bits and signatures.
  - Filtered macOS LaunchServices `-psn_*` arguments in `cmd/llamamesh/main.go` and auto-launched Web Studio GUI when double-clicked from `.app/Contents/MacOS`.
  - Updated `PortableRoot()` in `internal/models/models.go` to store config/models/depot in `~/Library/Application Support/LlamaMesh` when running inside a `.app` bundle so macOS code signatures are never invalidated at runtime.
  - Updated `packaging/install.sh` and LAN `/depot/install.sh` to extract `LlamaMesh.app` into `/Applications` (or `~/Applications`), clear `com.apple.quarantine`, and symlink `~/.local/bin/llamamesh`.

## [1.0.3] - 2026-12-17

### Added
- **Full Cross-Interface Feature Parity (Desktop, Web Studio, TUI Wizard & CLI)**:
  - **Native Windows Desktop (`LlamaMesh-Desktop.exe`)**: Upgraded to a full 6-tab interface matching Web Studio (`CLUSTER`, `MODELS HUB`, `CHAT`, `SETTINGS`, `DOCTOR`, `LOGS`), adding `PRELOAD ALL OS BINARIES`, live transfer progress bar, LAN Binary Sharing Depot portal/one-liners, live Hugging Face GGUF search & quantization picker with Cluster RAM Fit status, zero-copy external folder linking, built-in Cluster Chat, unrestricted engine/memory settings, `BENCHMARK`, remote worker Start/Stop/Provision, and manual IP/LlamaNX worker pinning.
  - **Interactive Terminal Wizard (`llamamesh`)**: Expanded to include `Preload All OS Binaries (Offline LAN Depot)`, `Hugging Face GGUF Hub` (search, pull, auto-link), `Cluster Memory Plan / Benchmark / Prompt`, and `Engine & Memory Settings`, plus live LAN Depot cache status in the wizard header.

### Changed
- **Prominent LAN Binary Sharing Depot & Preload Discovery in Web Studio**: Surfaced `PRELOAD ALL OS BINARIES` and the `LAN BINARY SHARING DEPOT` panel directly on the main **CLUSTER** tab (with quick-action buttons and dynamic `OPEN /DEPOT` link) as well as in **SETTINGS**, and updated the active transfer progress banner to display preload progress even when local `llama.cpp` binaries are already installed.

## [1.0.2] - 2026-12-14

### Added
- **Cross-OS Binary Preloader & Zero-Internet LAN Sharing Protocol (`llamamesh preload-binaries` & `/depot`)**: One click or command pre-caches Windows, macOS, and Linux executables (both `LlamaMesh` and official `llama.cpp` CPU/Vulkan/Metal archives) into `depot/` and serves a zero-internet LAN Onboarding Portal (`http://<host-ip>:50050/depot`), 1-line LAN peer installers (`/depot/install.ps1`, `/depot/install.sh`), and automatic LAN peer worker provisioning (`--from-peer`).
- **Unrestricted Power-User Overrides (Zero Locked Controls)**: Replaced locked parameter dropdowns with free inputs + `<datalist>` presets and removed hard clamps when users specify custom memory/ratios. Added `--no-mem-cap` / `unrestrictedMemory` (passes no `-m` limit to `ggml-rpc-server`), verbatim `--mem <MB>` honoring, `--ratio <any>`, `--device <Vulkan0/CUDA0>`, `--ts <custom tensor split>`, arbitrary context sizes (`0` = native max or any integer), any KV cache quantization type (`f16`, `bf16`, `q8_0`, `q5_1`, `q4_0`, `iq4_nl`, etc.), and verbatim raw CLI flag passthrough (`--extra` / `extraServerArgs` / `extraWorkerArgs`).
- **Live Hugging Face GGUF Hub Search & Quantization Picker**: Search live Hugging Face GGUF repositories from Web Studio (**MODELS HUB**) or CLI (`llamamesh search <query>`), inspect every `.gguf` quantization with exact file sizes and live `[FITS POOL]` cluster RAM badges (`llamamesh files <owner/repo>`), and pull via `owner/repo[:Q4_K_M]` shorthand (`llamamesh pull bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M`).
- **Detached Headless Daemon Mode (`--daemon` & `llamamesh stop`)**: `llamamesh join --daemon` and `llamamesh up --daemon` run detached in the background (using WMI `Win32_Process.Create` on Windows so headless workers survive Windows OpenSSH `KILL_ON_JOB_CLOSE` disconnects).
- **Direct CLI Routing & Port Overrides**: Added `--mesh` (`always-mesh`), `--local` (`local-only`), `--mode <policy>`, and `--port <N>` flags directly to `llamamesh up` and `llamamesh plan`.
- **Per-Node Tensor Split Breakdown in Web Studio**: Visual slice breakdown on the Cluster Dashboard showing exact MB and percentage allocated to each Worker and Coordinator.
- **Two-Machine Beginner Field Test Report**: Full transparent dogfooding log published in `docs/BEGINNER_FIELD_TEST.md`.

### Fixed
- **Embedding & Diffusion GGUF Auto-Selection (`gguf`)**: Non-chat GGUFs (`bert`, `nomic-bert`, `jina-bert`, `clip`, `whisper`, `flux`, `qwen_image*`, `bge-`, `embed`, `rerank`) are now flagged `non-chat` and sorted below chat LLMs so `llamamesh up` never auto-picks an embedding model over a chat LLM.
- **LAN-Over-Tailscale Endpoint Priority (`discovery`)**: When a worker is reachable via both direct Gigabit LAN (`192.168.x.x`, `<0.5 ms`) and Tailscale (`100.x.y.z`, `~3 ms` WireGuard), `Upsert` now preserves the faster physical LAN IP for `--rpc` tensor streaming while keeping Tailscale as off-LAN fallback.
- **Real Windows Firewall Verification & UAC Elevation (`sysinfo`, `doctor`)**: `llamamesh doctor` now verifies actual `netsh advfirewall` rules instead of assuming pass, warns during `llamamesh join` if inbound ports are blocked, and triggers a Windows UAC `RunAs` prompt during `llamamesh doctor --fix` from non-admin shells.
- **Windows `0.0.0.0:8080` Port Collision Detection & Auto-Shift (`sysinfo`, `runtime`)**: `IsTcpPortFree` now probes active listeners before testing `0.0.0.0` and `127.0.0.1` binds on Windows, and `StartCoordinator` automatically shifts to the next free port (`8081+`) if `8080` is occupied.
- **Zero-Copy `ExtraModelDirectories` in `doctor` and `plan`**: Both commands now scan all linked external folders (`LM Studio`, `Downloads`, `F:\llms`) alongside `models/`.
- **Cross-Terminal `llamamesh bench` (`runtime`)**: Probes the live Coordinator HTTP `/health` endpoint so `llamamesh bench` works from any second terminal window.
- **Windows PowerShell 5.1 Console Encoding**: Replaced UTF-8 em-dashes in CLI output with clean ASCII `--` separators to prevent CP1252 mojibake (`â€”`).

## [1.0.1] - 2026-12-14

### Fixed
- **`llama.cpp` Release Resolution (`binaries`)**: Scans `/releases?per_page=10` instead of `/releases/latest` to skip metadata-only tags (such as `v1.1.1`) and find real `bXXXX` binary archives.
- **Automatic Host Vulkan Runtime Verification (`binaries`)**: Checks for `vulkan-1.dll` (Windows) and `libvulkan.so.1` (Linux) before downloading Vulkan archives, falling back cleanly to `cpu-x64` on systems without Vulkan drivers.
- **Modern `ggml-rpc-server` Support (`binaries`, `runtime`)**: Detects `ggml-rpc-server(.exe)` alongside `rpc-server(.exe)`, parses stderr/stdout `--help` flags, and configures optimal worker CPU thread counts (`-t`).
- **Windows One-Liner Installer (`packaging/install.ps1`)**: Refreshes `$env:Path` immediately in the active PowerShell session and disables PowerShell 5.1's slow download progress bar.

## [1.0.0] - 2026-12-14

### Added
- **Zero-Dependency Cross-Platform Go Engine (`CGO_ENABLED=0`)**: Single standalone native executables for Windows (`x64`, `arm64`), macOS (`arm64` Apple Silicon, `x64` Intel), and Linux (`x64`, `arm64`) plus macOS `LlamaMesh.app` bundle.
- **Native Windows WinForms Desktop Application (`LlamaMesh-Desktop.exe`)**: Native `.NET 10` Windows desktop manager inspired by `eLlama` with native GGUF file pickers, 1-click Worker/Coordinator controls, live discovered nodes table, and real-time logs.
- **Embedded Air-Gapped Web Studio GUI (`llamamesh gui`)**: Monochrome zero-CDN visual dashboard with 1-click Worker/Coordinator controls, live Cluster Memory Fit bar, Models Hub, built-in OpenAI-compatible Chat client, Pre-Flight Doctor, and live logs.
- **Interactive Beginner Terminal Wizard (`llamamesh`)**: Numbered zero-flag console menu for SSH, headless servers, and terminal beginners.
- **Triple-Layer Zero-Config Auto-Discovery**:
  - UDP LAN broadcast & subnet-directed (`x.y.z.255`) beacons on port `50051`.
  - Parallel 64-goroutine active `/24` LAN scanner on port `50050`.
  - Automatic Tailscale mesh peer discovery via `tailscale status --json`.
  - Automatic fallback detection for standalone raw `rpc-server` and Nintendo Switch `LlamaNX` nodes (`:50052`).
- **Smart Local-First vs. Distributed Mesh Routing**: Prevents beginners from accidentally splitting small models across slow Wi-Fi when the model already fits comfortably in Coordinator memory (`smart`, `always-mesh`, and `local-only` policies).
- **Binary GGUF v2/v3 Header Inspector & Memory Planner**: Zero-copy in-place metadata parsing (architecture, layers, context length, embedding dimension, quantization, automatic `mmproj` filtering) with exact Weights + KV Cache (`f16`, `q8_0`, `q4_0`) RAM budgeting and proportional `--tensor-split` calculation.
- **1-Click `llama.cpp` Installer, Offline Importer & Remote Worker Provisioning**: Auto-downloads official `ggml-org/llama.cpp` Vulkan/Metal/CPU releases, configures `LD_LIBRARY_PATH` / `DYLD_LIBRARY_PATH` / `PATH` automatically, supports offline `.zip`/`.tar.gz` imports, and provisions remote workers over HTTP without SSH.
- **Built-in Models Hub & Zero-Copy Folder Linker**: Resumable downloader for 5 curated GGUF presets (`1.5B` to `32B`) plus any Hugging Face `.gguf` URL (auto-normalizing `/blob/` to `/resolve/`), and 1-click zero-copy linking of existing LM Studio and Downloads GGUF directories.
- **Pre-Flight Cluster Doctor & Auto-Fix (`llamamesh doctor --fix`)**: Automated diagnostics and remediation for firewall rules, port conflicts, `--rpc` capability, OS RAM safety cushion (70% default cap), and worker TCP latency.
- **Built-in Cluster Benchmark (`llamamesh bench`) & Self-Updater (`llamamesh self-update`)**.
