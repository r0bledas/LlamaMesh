# Product — eLlama-RPC

## Purpose

eLlama-RPC is the cross-platform, beginner-friendly distributed cluster manager for `llama.cpp` (`ggml-rpc`). Inspired directly by `eLlama`, it eliminates manual IP hunting, terminal flag guesswork, firewall hangs, binary hunting, and out-of-memory crashes when pooling laptops, desktops, Macs, and Linux machines into a unified local LLM inference cluster.

## Core Principles

1. **Zero-Hiccup Onboarding**: A first-time user can run one binary on Machine A (`Join as Worker`) and one binary on Machine B (`Start Coordinator`), see Machine A appear automatically within 2 seconds, pick a `.gguf` file, verify the memory-fit bar, and start chatting immediately.
2. **True Cross-Platform Parity**: Standalone zero-dependency native executables for Windows (`x64`, `arm64`), macOS (`arm64` Apple Silicon, `x64` Intel), and Linux (`x64`, `arm64`), offering Native WinForms on Windows, an embedded air-gapped monochrome Web Studio GUI across all OSes, an interactive Terminal Wizard, and a scriptable CLI.
3. **Zero-Copy & 100% Portable**: Reads `.gguf` files directly in place and stores `settings.json`, `models/`, and `llama.cpp/` cleanly alongside the binary for USB/SSD portability.
4. **Transparent Orchestration**: Always exposes exact resolved `rpc-server` and `llama-server` flags, ports, memory budgets, and live logs.
5. **Aesthetic Discipline**: Strictly zero emojis anywhere in code, UI, CLI output, or docs; crisp utilitarian layouts.
