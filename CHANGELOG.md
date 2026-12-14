# Changelog

All notable changes to **LlamaMesh** are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/).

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
