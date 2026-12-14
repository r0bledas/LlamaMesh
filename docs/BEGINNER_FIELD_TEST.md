# Beginner Two-Machine Field Test Log (T450 + T470)

This document records a live, zero-shortcuts beginner dogfooding test of **LlamaMesh** across two real ThinkPad laptops on the same home network (Ethernet LAN + Tailscale mesh), installing exclusively from the public GitHub repository (`https://github.com/r0bledas/LlamaMesh`).

Every point of friction encountered by a first-time user was logged honestly, traced to its root cause, and fixed in `v1.0.1` and `v1.0.2`.

---

## Test Hardware & Network Topology

| Node | Role Tested | Hardware & OS | Network Interfaces | `llama.cpp` Backend Selected |
| :--- | :--- | :--- | :--- | :--- |
| **ThinkPad T450** | Coordinator & Worker | Intel Core i5-5300U, 16 GB RAM, Windows 10 IoT Enterprise LTSC (no `vulkan-1.dll` installed) | Gigabit LAN `192.168.1.18`, Tailscale `100.79.207.24` | `b13171` (`win-cpu-x64`) |
| **ThinkPad T470** | Worker & Model Host | Intel Core i5 (7th Gen), 8 GB RAM, Windows 10/11 (`vulkan-1.dll` present), existing GGUFs in `F:\llms` & LM Studio | Gigabit LAN `192.168.1.2`, Tailscale `100.77.73.92` | `b13171` (`win-vulkan-x64`) |

- **Test Model**: `qwen2.5-0.5b-instruct-q4_k_m.gguf` (`0.46 GB`, `Q4_K_M`, `24` layers, `32768` max context), discovered zero-copy from `F:\llms`.
- **Pooled Cluster Safe Memory**: `6,074 MB` (`3,219 MB` on T450 Coordinator + `2,855 MB` on T470 RPC Worker, leaving >= 1 GB OS safety cushion on both machines).
- **Distributed Tensor Split**: `47.0%` (`T470` RPC Worker) / `53.0%` (`T450` Coordinator) -> `--rpc 192.168.1.2:50052 -ngl 999 -ts 11.2,12.6`.

---

## Live Distributed Inference Verification

Using only public release binaries (`irm https://raw.githubusercontent.com/r0bledas/LlamaMesh/main/packaging/install.ps1 | iex`), T470 ran `llamamesh join --daemon` and T450 ran `llamamesh up --mesh --ctx 2048` with **zero manual IP entry**:

```text
LLAMAMESH DISCOVERY // 1 REMOTE NODE(S) FOUND
  1. T470                 | 192.168.1.2:50052   | RPC READY  | Safe RAM: 2855 MB | 0.4 ms

CLUSTER MEMORY PLAN // qwen2.5-0.5b-instruct-q4_k_m.gguf (0.46 GB)
  Required   : 1225 MB (Weights 468 MB + KV 336 MB + Overhead 421 MB)
  Safe Pool  : 6074 MB (Fits: true)
  Slice      : T470                       | 192.168.1.2:50052    |  2855 MB (47.0%)
  Slice      : T450 (Coordinator)         | local                |  3219 MB (53.0%)

> llamamesh prompt "Say hello from a distributed two-ThinkPad cluster in one short sentence."
Hello to you, colleagues! And welcome to our distributed two-ThinkPad cluster.
[Completed in 5.53s]
```

---

## Complete Beginner Friction Log & Resolutions

### Phase 1: Public One-Liner Install & Binary Provisioning (Fixed in `v1.0.1`)

1. **Friction #1 -- Windows PowerShell `PATH` Not Active Until Reopening Terminal + Slow `Invoke-WebRequest` Progress Bar**
   - **Symptom**: Immediately after running `irm .../install.ps1 | iex`, typing `llamamesh` in the same PowerShell window returned `CommandNotFoundException` until opening a new window, and Windows PowerShell 5.1's default progress renderer slowed binary downloads.
   - **Fix**: `packaging/install.ps1` now sets `$ProgressPreference = 'SilentlyContinue'` and updates both persistent `[Environment]::SetEnvironmentVariable(..., 'User')` and active `$env:Path` in the running session.

2. **Friction #2 -- Upstream `llama.cpp` `/releases/latest` Metadata-Only Tag Trap**
   - **Symptom**: `ggml-org/llama.cpp` published a metadata tag (`v1.1.1`) containing only `nightly-tag.txt` and zero compiled binaries, causing `/releases/latest` downloaders to fail with "no matching binary asset".
   - **Fix**: `internal/binaries/binaries.go` scans `/releases?per_page=10` and picks the newest release containing actual platform archives (e.g., `b13171`).

3. **Friction #3 -- Missing `vulkan-1.dll` Crash on Older Intel iGPUs / Windows LTSC**
   - **Symptom**: T470 had `C:\Windows\System32\vulkan-1.dll`, so `win-vulkan-x64.zip` worked out of the box. T450 (i5-5300U running Windows 10 IoT LTSC) did not have `vulkan-1.dll`, so a Vulkan build failed at process launch.
   - **Fix**: `HasLocalVulkanRuntime()` checks for `vulkan-1.dll` (Windows) and `libvulkan.so.1` (Linux) before choosing Vulkan, automatically selecting the universal `cpu-x64` archive when no Vulkan runtime loader exists.

4. **Friction #4 -- Upstream `rpc-server` Renamed to `ggml-rpc-server` + Default 2-Thread Throttle**
   - **Symptom**: Modern `llama.cpp` (`b13171+`) ships `ggml-rpc-server(.exe)`, prints `--help` across stderr/stdout, and defaults worker compute to 2 threads unless `-t <N>` is passed.
   - **Fix**: `binaries.Inspect()` detects both `ggml-rpc-server` and `rpc-server`, parses `CombinedOutput()` for `-t`, `-c`, and `-m` capability flags, and passes optimal thread counts automatically.

---

### Phase 2: Multi-Machine Discovery, Firewalls & Real User Model Folders (Fixed in `v1.0.2`)

5. **Friction #5 -- Embedding & Image GGUFs Auto-Picked Ahead of Chat LLMs**
   - **Symptom**: Zero-copy linking T470's `F:\llms` and `.lmstudio\models` folders found 7 GGUFs, including `bge-small-en-v1.5-q8_0.gguf` (`0.03 GB`, `arch=bert`), `nomic-embed-text-v1.5.Q8_0.gguf` (`0.14 GB`, `arch=nomic-bert`), and `qwen-image-2.1-UC-Q8_0.gguf` (`arch=qwen_image21`). Sorting strictly smallest-first caused `llamamesh up` (with no `-m` flag) to pick the 30 MB BERT embedding model instead of `qwen2.5-0.5b-instruct`!
   - **Fix**: `gguf.IsNonChatModel()` detects embedding, reranker, vision-projector, audio, and diffusion GGUF architectures/filenames (`bert`, `nomic-bert`, `jina-bert`, `clip`, `whisper`, `flux`, `qwen_image*`, `bge-`, `embed`, `rerank`), flags them as `non-chat` in CLI/UI, sorts chat LLMs first, and selects default chat models via `PickDefaultChatModel()`.

6. **Friction #6 -- UTF-8 Em-Dash Mojibake (`â€”`) in Default Windows PowerShell 5.1 Consoles**
   - **Symptom**: Legacy Windows CP1252/OEM terminals rendered UTF-8 em-dashes (`—`) in CLI status banners as `â€”`.
   - **Fix**: Standardized all CLI banners and hints on clean ASCII `--` separators so output renders identically across PowerShell 5.1, `cmd.exe`, SSH, macOS Terminal, and Linux TTYs.

7. **Friction #7 -- Silent Windows Defender Firewall Block + False `[PASS]` in `llamamesh doctor`**
   - **Symptom**: Running `llamamesh join` in a non-elevated user shell on Windows started ports `50050` and `50052`, but Windows Defender Firewall silently dropped inbound probes from the second laptop while `llamamesh doctor` falsely printed `[PASS] OS Firewall Readiness`.
   - **Fix**: `sysinfo.HasWindowsFirewallRules()` now queries `netsh advfirewall firewall show rule name="LlamaMesh TCP"` directly. `llamamesh doctor` and `llamamesh join` warn clearly when rules are missing, and `llamamesh doctor --fix` automatically triggers a Windows UAC `RunAs` elevation prompt when invoked from a non-admin shell.

8. **Friction #8 -- Zero-Copy Linked Folders (`ExtraModelDirectories`) Ignored by `doctor` and `plan`**
   - **Symptom**: After `llamamesh import-dirs` linked `F:\llms` and `.lmstudio\models`, `llamamesh models` showed 7 models, yet `llamamesh doctor` and `llamamesh plan` scanned only the default `models/` subfolder and reported `0 .gguf models`.
   - **Fix**: `doctor.Run()` and `runPlan()` now scan `runtime.AllModelDirs(&s)` across both `models/` and all zero-copy linked directories.

9. **Friction #9 -- Windows OpenSSH Session `KILL_ON_JOB_CLOSE` Terminated Headless Workers**
   - **Symptom**: Starting a headless worker over SSH on Windows (`Start-Process llamamesh join`) and disconnecting SSH immediately killed the worker because Windows OpenSSH places child processes inside a Job Object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.
   - **Fix**: Added `llamamesh join --daemon` and `llamamesh up --daemon` (spawning via WMI `Win32_Process.Create` on Windows outside the SSH Job Object, and detached background execution on Linux/macOS) plus `llamamesh stop`.

10. **Friction #10 -- Tailscale IP Overwriting Faster Direct Gigabit LAN IP**
    - **Symptom**: Because both ThinkPads were reachable over physical Gigabit Ethernet (`192.168.1.2`, `0.4 ms`) and Tailscale (`100.77.73.92`, `3.0 ms`), the Tailscale probe completed slightly after the `/24` LAN scan and overwrote `PrimaryIP` with the encrypted WireGuard address.
    - **Fix**: `discovery.Service.Upsert()` now prefers direct physical RFC1918 LAN endpoints over `100.x.y.z` Tailscale CGNAT addresses whenever both reach the same `NodeID`, keeping `TailscaleIP` recorded as fallback for off-LAN nodes.

11. **Friction #11 -- Missing CLI Flags for `--mesh` Routing Policy and `--port` Override**
    - **Symptom**: Testing forced distributed RPC splitting on a small starter model from CLI required editing `settings.json` or opening Web Studio because `llamamesh up` and `llamamesh plan` lacked `--mesh` / `--mode` and `--port` flags.
    - **Fix**: Added `--mesh` (`always-mesh`), `--local` (`local-only`), `--mode <policy>`, and `--port <N>` directly to `llamamesh up` and `llamamesh plan`.

12. **Friction #12 -- Windows `0.0.0.0:8080` Port Collision False-Free Detection**
    - **Symptom**: T450 already had a background Python HTTP server bound to `0.0.0.0:8080` without `SO_EXCLUSIVEADDRUSE`. On Windows, `net.Listen("tcp", "127.0.0.1:8080")` still succeeded, causing `IsTcpPortFree(8080)` to report port 8080 free while `llama-server` collided with the Python server.
    - **Fix**: `sysinfo.IsTcpPortFree()` now probes active TCP listeners on `127.0.0.1:<port>` before testing both `0.0.0.0:<port>` and `127.0.0.1:<port>` binds, and `StartCoordinator()` automatically shifts to the next free port (`8081`, `8082`, ...) when `8080` is occupied.

13. **Friction #13 -- Running `llamamesh bench` from a Second Terminal Window**
    - **Symptom**: Running `llamamesh up` in Terminal 1 and `llamamesh bench` in Terminal 2 failed with `start the Coordinator first` because `RunBenchmark()` checked only the in-process `m.coordRunning` boolean.
    - **Fix**: `RunBenchmark()` and `WaitForCoordinatorReady()` now probe the live Coordinator HTTP `/health` endpoint on `127.0.0.1:<coordinatorPort>`, working seamlessly across separate terminal sessions.

14. **Friction #14 -- Full Live Hugging Face GGUF Hub Search & Quantization Picker**
    - **Symptom**: Beginners who did not already have a `.gguf` file or a direct `.gguf` URL had to open a browser, hunt for GGUF conversions on Hugging Face, and guess which quantization (`Q4_K_M`, `Q5_K_M`, `Q8_0`) would fit in their pooled cluster RAM.
    - **Fix**: Added live Hugging Face Hub search (`llamamesh search <query>` and Web Studio **MODELS HUB** search bar), repository quantization inspection (`llamamesh files <owner/repo>`), live `[FITS POOL]` badges comparing each quantization's estimated RAM against pooled cluster memory, and `llamamesh pull <owner/repo>[:Q4_K_M]` shorthand downloads.
