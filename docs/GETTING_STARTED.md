# Getting Started with LlamaMesh (3-Minute Beginner Guide)

## What LlamaMesh Does (Plain English)

Large AI models (such as 14B, 32B, or 70B GGUF models) often require more memory (RAM or VRAM) than a single laptop or PC has available. Raw `llama.cpp` includes a powerful distributed feature called **GGML RPC (`rpc-server`)** that splits one model across multiple computers on your network — but setting it up by hand normally means hunting for the right binaries, looking up changing LAN IPs, opening firewall ports, calculating `--tensor-split` ratios, and typing long terminal commands on every machine.

**LlamaMesh makes `llama.cpp` RPC clustering completely automatic:**
- **Helper Computers (Workers)** run one click or one command (`llamamesh join`) to donate 70% of their free RAM safely.
- **Your Main Computer (Coordinator)** discovers all Workers automatically over Wi-Fi, Ethernet, or Tailscale, checks whether your `.gguf` model fits in pooled RAM, wakes up every Worker, and serves a built-in Chat UI + standard OpenAI API (`http://localhost:8080/v1`).

---

## Step 1: Download or Run LlamaMesh on Each Computer

No Python, no Docker, no Node.js, and no runtime installation required. Grab the single binary for each machine from [GitHub Releases](https://github.com/r0bledas/LlamaMesh/releases/latest):

- **Windows (x64)**: `LlamaMesh-Portable-v1.0.2-win-x64.zip` (includes both `LlamaMesh-Desktop.exe` Native WinForms GUI and `llamamesh.exe` CLI/Web Studio)
- **macOS (Apple Silicon M1/M2/M3/M4)**: `LlamaMesh-v1.0.2-macos-arm64-app.zip` or `llamamesh-macos-arm64`
- **macOS (Intel)**: `llamamesh-macos-amd64`
- **Linux (x64 / ARM64 Raspberry Pi)**: `llamamesh-linux-amd64` / `llamamesh-linux-arm64`

Or install on macOS / Linux in one line:
```sh
curl -fsSL https://raw.githubusercontent.com/r0bledas/LlamaMesh/main/packaging/install.sh | sh
```

---

## Step 2: Turn Any Helper Laptop/PC into a Worker (30 Seconds)

On your second (or third) computer:

- **Visual GUI Way**: Double-click `LlamaMesh-Desktop.exe` (Windows) or run `llamamesh gui`, then click **JOIN MESH AS WORKER**.
- **Terminal Way**:
  ```sh
  llamamesh join
  ```

What happens automatically:
1. If `llama.cpp` (`rpc-server`) is not installed yet, LlamaMesh downloads and extracts the official release for that computer's OS and GPU (Vulkan, Metal, or CPU).
2. It calculates **70% of currently free RAM** (always leaving at least 1 GB for your operating system so your laptop never freezes).
3. It broadcasts its presence on your LAN and listens on port `50052`.

---

## Step 3: Start the Cluster on Your Main Computer (60 Seconds)

On your main computer:

1. Open the GUI (`LlamaMesh-Desktop.exe` or `llamamesh gui`).
2. If you see the **INSTALL LLAMA.CPP** banner at the top, click **AUTO-INSTALL LLAMA.CPP (1-CLICK)**.
3. Need a model?
   - Already have `.gguf` files in **LM Studio** or **Downloads**? Go to **MODELS HUB** -> click **AUTO-LINK EXISTING FOLDERS** (zero file copying!).
   - Search live **Hugging Face GGUF Hub** right inside **MODELS HUB** (or `llamamesh search <query>`), click **BROWSE QUANTS** to see exact `[FITS POOL]` badges for your cluster's combined RAM, and click **PULL**!
   - Or click **DOWNLOAD PRESET** on `Qwen 2.5 1.5B` (fast test) or `Qwen 2.5 14B` (2-laptop cluster), or drop any `.gguf` file into `models/`.
4. Setting up an **offline / air-gapped Ethernet switch** with Windows, macOS, and Linux machines?
   - Click **PRELOAD ALL OS BINARIES** on **MODELS HUB** (or run `llamamesh preload-binaries`) while online once.
   - Then any offline machine on your LAN can install both `llamamesh` and `llama.cpp` directly from your host at Gigabit LAN speed via `http://<your-ip>:50050/depot`!
4. Check the **CLUSTER MEMORY FIT** bar on the `CLUSTER` tab — it confirms `READY` and shows your discovered Workers.
5. Click **START CLUSTER & SERVE**, then switch to the **CHAT** tab and say hello!

Or from the terminal in a single command:
```sh
llamamesh up
```

---

## Optional: Using Tailscale or Nintendo Switch (`LlamaNX`)

- **Tailscale (Computers on Different Wi-Fi Networks)**: If Tailscale is running on your machines, LlamaMesh automatically reads `tailscale status --json` and discovers your remote machines across the internet with zero port-forwarding.
- **Standalone `rpc-server` / Nintendo Switch (`LlamaNX`)**: On the `CLUSTER` tab, enter the device's IP under **ADD MANUAL IP / LLAMANX SWITCH**, check `Raw RPC only`, and click **+ PIN WORKER**.
