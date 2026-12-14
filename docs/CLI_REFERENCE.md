# CLI, Ports & Configuration Reference

## Command-Line Interface (`llamamesh`)

Running `llamamesh` with **no arguments** in a terminal opens the **Interactive Beginner Terminal Wizard**. Double-clicking the executable in Windows Explorer or macOS Finder opens the **Visual Web Studio GUI**.

| Command | Options | Description |
| :--- | :--- | :--- |
| `llamamesh` | *(none)* | Interactive numbered Beginner Wizard (or GUI when double-clicked). |
| `llamamesh gui` | `[--bind-all] [--no-open]` | Starts Web Studio GUI on `http://127.0.0.1:5050` (`--bind-all` exposes on LAN). |
| `llamamesh join` | `[--mem MB] [--pin PIN]` | One-command Worker: auto-installs `llama.cpp`, starts Agent `:50050`, UDP beacon `:50051`, and `rpc-server` `:50052`. |
| `llamamesh up` | `[-m file.gguf] [--ctx N] [--kv q8_0]` | One-command Coordinator: auto-discovers workers, auto-wakes idle workers, computes `--tensor-split`, and starts `llama-server` on `:8080`. |
| `llamamesh discover` | `[--json]` | Performs active parallel `/24` LAN + Tailscale mesh scan and prints discovered nodes. |
| `llamamesh models` | `[--json]` | Lists all valid `.gguf` models across `models/` and zero-copy linked directories (`mmproj` auto-filtered). |
| `llamamesh pull` | `[--list \| preset \| url]` | Lists curated presets or downloads a preset / Hugging Face `.gguf` URL with HTTP Range resume. |
| `llamamesh import-dirs` | *(none)* | Detects and links existing LM Studio / Downloads GGUF directories without copying files. |
| `llamamesh export-catalog` | `[--format txt\|csv\|md\|json]` | Exports local GGUF model metadata catalog. |
| `llamamesh plan` | `[-m file.gguf] [--json]` | Calculates required Weights + KV Cache RAM vs. pooled cluster RAM and prints exact `llama-server` command. |
| `llamamesh bench` | *(none)* | Runs a deterministic completion benchmark against the active Coordinator and reports `tokensPerSec`. |
| `llamamesh doctor` | `[--fix] [--json]` | Runs 8 pre-flight health checks and optionally auto-fixes firewall rules and missing binaries. |
| `llamamesh install-llama` | `[--backend vulkan\|cpu] [--from-archive f.zip]` | Downloads latest official `ggml-org/llama.cpp` release or imports an offline `.zip`/`.tar.gz`. |
| `llamamesh self-update` | *(none)* | Checks `github.com/r0bledas/LlamaMesh/releases/latest` for newer versions. |
| `llamamesh prompt` | `"<question>"` | Sends a chat prompt to `http://127.0.0.1:8080/v1/chat/completions` and prints the answer. |
| `llamamesh status` | `[--json]` | Prints local node hardware, LAN/Tailscale IPs, safe RAM budget, and binary status. |

---

## Default Network Ports

| Port | Protocol | Purpose |
| :--- | :--- | :--- |
| `5050` | TCP (HTTP) | Local Web Studio GUI (`127.0.0.1:5050` by default). |
| `8080` | TCP (HTTP) | Coordinator `llama-server` OpenAI-compatible API (`/v1/chat/completions`, `/v1/models`, `/health`). |
| `50050` | TCP (HTTP) | LlamaMesh Worker Control Agent (`/api/node/status`, `/api/worker/start`, `/api/worker/install-llama`). |
| `50051` | UDP | Zero-config LAN broadcast discovery heartbeat (`LLAMAMESH_V1`, every 2 seconds). |
| `50052` | TCP | Native `llama.cpp` `rpc-server` tensor transport port. |

---

## Portable Directory Layout

LlamaMesh follows `eLlama`'s 100% portable layout when placed in any writable folder or USB SSD:

```text
LlamaMesh/
├── llamamesh(.exe)          # Universal CLI + TUI + Web Studio binary
├── LlamaMesh-Desktop.exe    # Native Windows WinForms GUI (Windows x64)
├── settings.json            # Portable cluster & inference settings
├── models/                  # Drop .gguf files here (or zero-copy link external folders)
└── llama.cpp/               # Auto-managed official llama.cpp binaries (rpc-server, llama-server)
```
