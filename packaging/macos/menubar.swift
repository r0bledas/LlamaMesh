import Cocoa

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private var backendProcess: Process?
    private let webURL = URL(string: "http://127.0.0.1:5050")!
    private var isQuitting = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let button = statusItem.button {
            button.title = "LM"
            button.toolTip = "LlamaMesh"
        }

        let menu = NSMenu()
        let openItem = NSMenuItem(title: "Open Web Studio", action: #selector(openStudio), keyEquivalent: "o")
        openItem.target = self
        menu.addItem(openItem)

        let updateItem = NSMenuItem(title: "Update from GitHub...", action: #selector(updateFromGitHub), keyEquivalent: "u")
        updateItem.target = self
        menu.addItem(updateItem)

        menu.addItem(NSMenuItem.separator())

        let statusLine = NSMenuItem(title: "LlamaMesh Running (:5050)", action: nil, keyEquivalent: "")
        statusLine.isEnabled = false
        menu.addItem(statusLine)

        menu.addItem(NSMenuItem.separator())

        let quitItem = NSMenuItem(title: "Quit LlamaMesh", action: #selector(quitApp), keyEquivalent: "q")
        quitItem.target = self
        menu.addItem(quitItem)

        statusItem.menu = menu

        startBackend()
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.0) {
            NSWorkspace.shared.open(self.webURL)
        }
    }

    private func startBackend() {
        let macosDir = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS")
        let cliURL = macosDir.appendingPathComponent("llamamesh")
        guard FileManager.default.isExecutableFile(atPath: cliURL.path) else {
            return
        }

        let proc = Process()
        proc.executableURL = cliURL
        proc.arguments = ["gui", "--no-open"]
        proc.currentDirectoryURL = macosDir
        proc.standardOutput = FileHandle.nullDevice
        proc.standardError = FileHandle.nullDevice
        proc.terminationHandler = { _ in
            // If backend exited cleanly (e.g. triggered self-update), exit the menubar wrapper too so the relaunched .app takes over cleanly.
            DispatchQueue.main.async {
                if !self.isQuitting {
                    NSApplication.shared.terminate(nil)
                }
            }
        }
        do {
            try proc.run()
            backendProcess = proc
        } catch {
            NSLog("LlamaMesh backend failed to start: \(error)")
        }
    }

    @objc private func openStudio() {
        NSWorkspace.shared.open(webURL)
    }

    @objc private func updateFromGitHub() {
        guard let url = URL(string: "http://127.0.0.1:5050/api/update/apply") else { return }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.timeoutInterval = 180
        URLSession.shared.dataTask(with: req) { _, _, _ in }.resume()
    }

    @objc private func quitApp() {
        isQuitting = true
        if let proc = backendProcess, proc.isRunning {
            proc.terminate()
            proc.waitUntilExit()
        }
        NSApplication.shared.terminate(nil)
    }

    func applicationWillTerminate(_ notification: Notification) {
        isQuitting = true
        if let proc = backendProcess, proc.isRunning {
            proc.terminate()
        }
    }
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let delegate = AppDelegate()
app.delegate = delegate
app.run()
