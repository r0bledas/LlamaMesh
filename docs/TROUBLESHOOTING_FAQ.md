# Troubleshooting & Frequently Asked Questions (FAQ)

## 1. Does adding more computers make a small model generate tokens faster?
**Usually no — `llama.cpp` RPC is built for memory CAPACITY, not speed over home Wi-Fi.**
Every generated token requires synchronizing intermediate tensor activations across your network cable or Wi-Fi.
- If a **2 GB or 4 GB model already fits** inside your main computer's RAM/VRAM, running it on that single computer is **3x to 5x faster** than splitting it across two Wi-Fi laptops.
- That is why LlamaMesh defaults to **SMART ROUTING (`routingMode: "smart"`)**: if a model fits comfortably on your Coordinator alone, LlamaMesh runs it locally at full speed automatically, and only engages remote RPC workers when a large model (such as a 14B, 32B, or 70B GGUF) actually needs pooled RAM — or when you switch Routing Policy to **FORCE DISTRIBUTED MESH**.

## 2. Wi-Fi vs. Gigabit Ethernet: How much does it matter?
**A lot.** Wi-Fi adds 3–25 ms of jitter per round-trip, whereas a cheap 5-port Gigabit Ethernet switch drops latency below **0.4 ms** and sustains ~110 MB/s during model weight loading. Whenever possible, wire your Coordinator and Workers into Ethernet.

## 3. My Worker is running `llamamesh join`, so why doesn't my Coordinator see it?
Run `llamamesh doctor --fix` on both machines. The three most common causes are:
1. **Windows Firewall / Linux UFW**: Incoming TCP ports `50050` and `50052` or UDP `50051` are blocked (on Windows, ensure your network profile is set to **Private**, not Public, or run `llamamesh doctor --fix` in an Administrator terminal once).
2. **Guest Wi-Fi / AP Client Isolation**: Hotel, campus, and guest Wi-Fi networks block peer-to-peer traffic between laptops. Install **Tailscale** on both machines — LlamaMesh automatically scans Tailscale peers even across isolated networks!
3. **Different Subnets**: If one PC is on `192.168.1.x` and another is on `192.168.0.x`, UDP broadcast won't cross routers. Pin the worker IP manually in the GUI (`+ PIN WORKER`).

## 4. Why does LlamaMesh only share 70% of my Worker's free RAM by default?
If `rpc-server` allocates 100% of free RAM on Windows or macOS, the operating system immediately starts thrashing swap/pagefile and can freeze the entire desktop. Leaving a 30% / >= 1 GB OS cushion keeps helper laptops responsive. Power users can adjust `workerShareRatio` (up to `0.90`) or `workerMaxMemoryMb` in **SETTINGS**.

## 5. A large model is 1–3 GB too big for my cluster. How can I make it fit without adding another PC?
Open the **SETTINGS** tab (or pass `--kv q8_0` / `--kv q4_0` to `llamamesh up`):
1. Change **KV Cache Quantization (`-ctk` / `-ctv`)** from `f16` to **`q8_0`** (cuts context memory in half with near-zero quality loss) or **`q4_0`**.
2. Lower **Context Size (`-c`)** from `8192` to `4096`.

## 6. macOS says `"llamamesh cannot be opened because the developer cannot be verified"`
Run once in Terminal on macOS to clear the Gatekeeper quarantine attribute:
```sh
xattr -cr ./LlamaMesh.app
# or for the CLI binary:
xattr -d com.apple.quarantine ./llamamesh-macos-arm64 && chmod +x ./llamamesh-macos-arm64
```

## 7. Linux says `error while loading shared libraries: libggml-rpc.so` when running `rpc-server` manually
LlamaMesh sets `LD_LIBRARY_PATH` (Linux) and `DYLD_LIBRARY_PATH` (macOS) to the `llama.cpp/` directory automatically whenever it launches `rpc-server` or `llama-server`. Always launch via `llamamesh join` / `llamamesh up` rather than invoking `rpc-server` without `LD_LIBRARY_PATH`.

## 8. Can I run LlamaMesh 100% offline / air-gapped from a USB drive?
**Yes.**
1. Pre-download an official `llama.cpp` `.zip` or `.tar.gz` release once (or run `llamamesh install-llama` while online).
2. On any air-gapped machine, import the local archive with:
   ```sh
   llamamesh install-llama --from-archive ./llama-bXXXX-bin-win-vulkan-x64.zip
   ```
3. Copy the entire `LlamaMesh` folder (containing `llamamesh`, `settings.json`, `llama.cpp/`, and `models/`) onto a USB drive — all paths resolve relatively and the Web Studio GUI has zero external CDN requests.

## 9. Do Coordinator and Workers need the exact same `llama.cpp` version?
They should use compatible `ggml-rpc` protocol versions. Using LlamaMesh's built-in **AUTO-INSTALL LLAMA.CPP** (or clicking **INSTALL LLAMA.CPP** on remote worker cards) ensures every machine pulls the aligned official `ggml-org/llama.cpp` release.

## 10. Can I connect Cursor, Continue.dev, Open WebUI, AnythingLLM, or Python OpenAI SDK?
Yes. Once the Coordinator is serving, point any OpenAI-compatible app to:
- **Base URL**: `http://<coordinator-ip>:8080/v1` (or whichever free port LlamaMesh auto-selected if `:8080` was occupied)
- **API Key**: `llamamesh-local` (any non-empty string)

## 11. I started `llamamesh join` over SSH on Windows and it stopped when I closed my SSH terminal!
Windows OpenSSH runs SSH commands inside a Job Object with `KILL_ON_JOB_CLOSE`. Use the built-in detached daemon flag so the worker survives closing your SSH session:
```sh
llamamesh join --daemon
# To stop it later:
llamamesh stop
```

## 12. Why did my folder with LM Studio models have embedding files (`bge-small`, `nomic-embed`), and how does LlamaMesh handle them?
LlamaMesh inspects binary GGUF `general.architecture` headers in place. Non-chat architectures (`bert`, `nomic-bert`, `jina-bert`, `clip`, `whisper`, `flux`, `qwen_image*`) are tagged `non-chat` and automatically sorted below chat LLMs so `llamamesh up` never accidentally picks an embedding model as your default chat assistant.
