import os
import time
from playwright.sync_api import sync_playwright

DOCS_DIR = r"C:\Users\T450\Utilities\Projects\LlamaMesh\docs"
STUDIO_URL = "http://127.0.0.1:5050"

def main():
    os.makedirs(DOCS_DIR, exist_ok=True)
    with sync_playwright() as p:
        browser = p.chromium.launch(args=["--no-sandbox", "--disable-gpu"])
        page = browser.new_page(viewport={"width": 1440, "height": 940}, device_scale_factor=2)
        page.goto(STUDIO_URL, wait_until="domcontentloaded", timeout=15000)
        page.wait_for_selector("#topNodeLabel", timeout=10000)
        page.wait_for_timeout(1800)

        # Trigger an active LAN + Tailscale scan and wait until T470 worker card renders
        page.click("#scanNowBtn")
        try:
            page.wait_for_selector("#workersGrid .node-card", timeout=12000)
        except Exception:
            pass
        page.wait_for_timeout(1200)

        # 1. CLUSTER DASHBOARD (main hero preview + cluster screenshot)
        page.screenshot(path=os.path.join(DOCS_DIR, "studio-preview.png"), full_page=True)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-cluster.png"), full_page=True)
        print("Captured studio-preview.png & screenshot-cluster.png")

        # 2. MODELS HUB (Live Hugging Face Search + Repo Quantization Fit Browser)
        page.click('button[data-tab="hub"]')
        page.wait_for_timeout(400)
        page.fill("#hfSearchInp", "Qwen2.5-7B-Instruct-GGUF")
        page.click("#hfSearchBtn")
        page.wait_for_timeout(3000)
        # Expand quantizations on the first matching repo so both FITS POOL and NEEDS +MB badges appear!
        browse_btns = page.locator("#hfResultsGrid button:has-text('BROWSE QUANTS')")
        if browse_btns.count() > 0:
            browse_btns.first.click()
            page.wait_for_timeout(3000)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-hub.png"), full_page=True)
        print("Captured screenshot-hub.png")

        # 3. BUILT-IN CLUSTER CHAT (real live inference across T450 + T470!)
        page.click('button[data-tab="chat"]')
        page.wait_for_timeout(400)
        page.fill("#chatInput", "In two concise sentences, explain what LlamaMesh is doing across our ThinkPad T450 and T470 right now.")
        page.click("#chatSendBtn")
        # Wait until assistant reply finishes ("Generating across mesh..." disappears)
        for _ in range(45):
            txt = page.locator("#chatMessages").inner_text()
            if page.locator("#chatMessages .msg").count() >= 3 and "Generating across mesh" not in txt:
                break
            page.wait_for_timeout(1000)
        page.wait_for_timeout(600)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-chat.png"), full_page=True)
        print("Captured screenshot-chat.png")

        # 4. PRE-FLIGHT CLUSTER DOCTOR
        page.click('button[data-tab="doctor"]')
        page.wait_for_timeout(400)
        page.click("#runDoctorBtn")
        try:
            page.wait_for_selector("#doctorList .node-card", timeout=15000)
        except Exception:
            pass
        page.wait_for_timeout(800)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-doctor.png"), full_page=True)
        print("Captured screenshot-doctor.png")

        # 5. CLUSTER & INFERENCE SETTINGS
        page.click('button[data-tab="settings"]')
        page.wait_for_timeout(500)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-settings.png"), full_page=True)
        print("Captured screenshot-settings.png")

        # 6. LIVE ENGINE LOGS (llama-server GGML_RPC logs)
        page.click('button[data-tab="logs"]')
        page.wait_for_timeout(1500)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-logs.png"), full_page=True)
        print("Captured screenshot-logs.png")

        # 7. ZERO-INTERNET LAN BINARY SHARING DEPOT PORTAL (/depot on LAN IP)
        page.goto("http://192.168.1.18:50050/depot", wait_until="domcontentloaded", timeout=10000)
        page.wait_for_timeout(600)
        page.screenshot(path=os.path.join(DOCS_DIR, "screenshot-depot.png"), full_page=True)
        print("Captured screenshot-depot.png")

        browser.close()

if __name__ == "__main__":
    main()
