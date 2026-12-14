# CLI, Ports & Configuration Reference

## Command-Line Interface (`llamamesh`)

Running `llamamesh` with **no arguments** in a terminal opens the **Interactive Beginner Terminal Wizard**. Double-clicking the executable in Windows Explorer or macOS Finder opens the **Visual Web Studio GUI**.

| Command | Options | Description |
| :--- | :--- | :--- |
| `llamamesh` | *(none)* | Interactive numbered Beginner Wizard (or GUI when double-clicked). |
| `llamamesh gui` | `[--bind-all] [--no-open]` | Starts Web Studio GUI on `http://127.0.0.1:5050` (`--bind-all` exposes on LAN). |
| `llamamesh join` | `[--daemon] [--mem MB] [--no-mem-cap] [--ratio R] [--device DEV] [--extra "..."] [--pin PIN]` | One-command Worker: honors exact `--mem` MB or `--no-mem-cap` (uncapped), optional `-d` GPU device, and raw `--extra` `ggml-rpc-server` flags (`--daemon` survives SSH exit). |
| `llamamesh up` | `[--mesh\|--local] [--port N] [--daemon] [-m f.gguf] [--ctx N] [--kv TYPE] [--ts W1,W2] [-ngl N] [--extra "..."]` | One-command Coordinator: auto-discovers workers, computes or overrides `--tensor-split`, auto-shifts port if `:8080` is busy, and passes any raw `--extra` `llama-server` flags. |
| `llamamesh stop` | *(none)* | Stops any running background LlamaMesh Worker or Coordinator processes cleanly. |
| `llamamesh discover` | `[--json]` | Performs active parallel `/24` LAN + Tailscale mesh scan (preferring direct Gigabit LAN IPs over WireGuard when both reach the same node). |
| `llamamesh models` | `[--json]` | Lists all valid `.gguf` models across `models/` and zero-copy linked directories (chat LLMs sorted ahead of `non-chat` embedding/diffusion GGUFs). |
| `llamamesh search` | `[query]` | Live search across Hugging Face GGUF repositories sorted by downloads. |
| `llamamesh files` | `<owner/repo>` | Lists `.gguf` quantizations inside a Hugging Face repository with exact GB sizes and `[FITS POOL]` cluster memory badges. |
| `llamamesh pull` | `[--list \| preset \| owner/repo[:Q4_K_M] \| url]` | Downloads a curated preset, Hugging Face `owner/repo[:quant]` shorthand, or direct `.gguf` URL with HTTP Range resume. |
| `llamamesh import-dirs` | *(none)* | Detects and links existing LM Studio / Downloads GGUF directories without copying files. |
| `llamamesh export-catalog` | `[--format txt\|csv\|md\|json]` | Exports local GGUF model metadata catalog. |
| `llamamesh plan` | `[--mesh\|--local] [-m file.gguf] [--json]` | Calculates required Weights + KV Cache RAM vs. pooled cluster RAM across all linked model folders and prints exact `llama-server` command. |
| `llamamesh bench` | *(none)* | Runs a deterministic completion benchmark against the active Coordinator and reports `tokensPerSec`. |
| `llamamesh doctor` | `[--fix] [--json]` | Runs 8 pre-flight health checks and optionally auto-fixes firewall rules and missing binaries. |
| `llamamesh install-llama` | `[--backend vulkan\|cpu] [--from-peer IP] [--from-archive f.zip]` | Downloads latest official `ggml-org/llama.cpp` release, pulls from a LAN peer's preloaded `/depot` (`--from-peer`), or imports an offline archive. |
| `llamamesh preload-binaries` | `[--llamamesh-only \| --llama-only]` | Pre-caches all Windows, macOS, and Linux `LlamaMesh` + `llama.cpp` binaries into `depot/` and activates zero-internet LAN peer sharing on `http://<ip>:50050/depot`. |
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
