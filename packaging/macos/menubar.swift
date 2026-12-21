import Cocoa

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private var backendProcess: Process?
    private let webURL = URL(string: "http://127.0.0.1:5050")!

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

    @objc private func quitApp() {
        if let proc = backendProcess, proc.isRunning {
            proc.terminate()
            proc.waitUntilExit()
        }
        NSApplication.shared.terminate(nil)
    }

    func applicationWillTerminate(_ notification: Notification) {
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
