using System.Diagnostics;
using System.Net.Http;
using System.Text;
using System.Text.Json;

namespace LlamaMesh.Desktop;

internal static class Program
{
    [STAThread]
    static void Main()
    {
        ApplicationConfiguration.Initialize();
        Application.Run(new MainForm());
    }
}

public sealed class MainForm : Form
{
    private readonly HttpClient _http = new() { Timeout = TimeSpan.FromSeconds(15) };
    private Process? _daemonProc;
    private string _apiBase = "http://127.0.0.1:5050";

    private readonly Label _lblHeaderStatus = new() { AutoSize = true, ForeColor = Color.FromArgb(200, 200, 200) };
    private readonly Label _lblWorkerState = new() { AutoSize = true, Font = new Font("Consolas", 10F, FontStyle.Bold) };
    private readonly Label _lblCoordState = new() { AutoSize = true, Font = new Font("Consolas", 10F, FontStyle.Bold) };
    private readonly Label _lblMemoryFit = new() { AutoSize = true };
    private readonly ComboBox _cmbModels = new() { DropDownStyle = ComboBoxStyle.DropDownList, Width = 440 };
    private readonly ListView _lvWorkers = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly TextBox _txtCmdPreview = new() { ReadOnly = true, Multiline = true, Height = 54, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };
    private readonly TextBox _txtLogs = new() { ReadOnly = true, Multiline = true, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };

    private readonly Button _btnToggleWorker = new() { Text = "JOIN MESH AS WORKER", Width = 200, Height = 34 };
    private readonly Button _btnToggleCoord = new() { Text = "START CLUSTER & SERVE", Width = 210, Height = 34 };
    private readonly Button _btnPickGguf = new() { Text = "PICK .GGUF...", Width = 120, Height = 28 };
    private readonly Button _btnScan = new() { Text = "SCAN LAN + TAILSCALE", Width = 180, Height = 30 };
    private readonly Button _btnInstallLlama = new() { Text = "AUTO-INSTALL LLAMA.CPP", Width = 195, Height = 30 };
    private readonly Button _btnDoctorFix = new() { Text = "DOCTOR & FIX FIREWALL", Width = 190, Height = 30 };
    private readonly Button _btnOpenStudio = new() { Text = "OPEN WEB STUDIO / CHAT", Width = 195, Height = 30 };

    private bool _workerActive;
    private bool _coordActive;
    private readonly List<string> _modelPaths = new();
    private readonly System.Windows.Forms.Timer _pollTimer = new() { Interval = 2500 };

    public MainForm()
    {
        Text = "LlamaMesh Desktop // Distributed llama.cpp RPC Manager";
        Size = new Size(980, 720);
        MinimumSize = new Size(860, 620);
        StartPosition = FormStartPosition.CenterScreen;
        BackColor = Color.FromArgb(12, 12, 12);
        ForeColor = Color.White;
        Font = new Font("Consolas", 9.5F, FontStyle.Regular);

        BuildLayout();
        WireEvents();
        EnsureDaemonStarted();

        _pollTimer.Tick += async (_, _) => await RefreshStateAsync();
        _pollTimer.Start();
        Shown += async (_, _) => await RefreshStateAsync();
        FormClosing += (_, _) => StopOwnedDaemon();
    }

    private void BuildLayout()
    {
        var root = new TableLayoutPanel
        {
            Dock = DockStyle.Fill,
            ColumnCount = 1,
            RowCount = 5,
            Padding = new Padding(14)
        };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 45F));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 55F));

        // 1. Top Header Bar
        var headerPanel = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, FlowDirection = FlowDirection.TopDown, Margin = new Padding(0, 0, 0, 10) };
        var title = new Label { Text = "LLAMAMESH // ZERO-CONFIG LLAMA.CPP RPC CLUSTER", Font = new Font("Consolas", 13F, FontStyle.Bold), AutoSize = true };
        _lblHeaderStatus.Text = "Starting local LlamaMesh engine...";
        headerPanel.Controls.Add(title);
        headerPanel.Controls.Add(_lblHeaderStatus);

        // 2. Controls Panel (Worker + Coordinator + Quick Actions)
        var ctrlGrid = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2, RowCount = 2, AutoSize = true, Margin = new Padding(0, 0, 0, 10) };
        ctrlGrid.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 42F));
        ctrlGrid.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 58F));

        var grpWorker = StyledGroup("ROLE A // HELPER MACHINE (WORKER)");
        var flpW = new FlowLayoutPanel { Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, AutoSize = true, Padding = new Padding(6) };
        _lblWorkerState.Text = "STATUS: STOPPED";
        StyleButton(_btnToggleWorker, invert: true);
        flpW.Controls.Add(_lblWorkerState);
        flpW.Controls.Add(new Label { Text = "Share RAM/VRAM over LAN/Tailscale (70% auto, custom MB, or uncapped).", AutoSize = true, ForeColor = Color.Gray, Margin = new Padding(0, 4, 0, 8) });
        flpW.Controls.Add(_btnToggleWorker);
        grpWorker.Controls.Add(flpW);

        var grpCoord = StyledGroup("ROLE B // MAIN MACHINE (COORDINATOR)");
        var flpC = new FlowLayoutPanel { Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, AutoSize = true, Padding = new Padding(6) };
        _lblCoordState.Text = "STATUS: STOPPED";
        var modelRow = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(0, 4, 0, 4) };
        _cmbModels.BackColor = Color.Black;
        _cmbModels.ForeColor = Color.White;
        StyleButton(_btnPickGguf, invert: false);
        modelRow.Controls.Add(_cmbModels);
        modelRow.Controls.Add(_btnPickGguf);

        _lblMemoryFit.Text = "MEMORY FIT: --";
        _lblMemoryFit.ForeColor = Color.LightGray;
        StyleButton(_btnToggleCoord, invert: true);
        flpC.Controls.Add(_lblCoordState);
        flpC.Controls.Add(modelRow);
        flpC.Controls.Add(_lblMemoryFit);
        flpC.Controls.Add(_btnToggleCoord);
        grpCoord.Controls.Add(flpC);

        var actionStrip = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 6, 0, 0) };
        foreach (var b in new[] { _btnScan, _btnInstallLlama, _btnDoctorFix, _btnOpenStudio })
        {
            StyleButton(b, invert: false);
            actionStrip.Controls.Add(b);
        }

        ctrlGrid.Controls.Add(grpWorker, 0, 0);
        ctrlGrid.Controls.Add(grpCoord, 1, 0);
        ctrlGrid.SetColumnSpan(actionStrip, 2);
        ctrlGrid.Controls.Add(actionStrip, 0, 1);

        // 3. Discovered Workers ListView
        var grpNodes = StyledGroup("AUTO-DISCOVERED MESH WORKERS (LAN & TAILSCALE)");
        _lvWorkers.BackColor = Color.Black;
        _lvWorkers.ForeColor = Color.White;
        _lvWorkers.BorderStyle = BorderStyle.FixedSingle;
        _lvWorkers.Columns.Add("Node Name", 190);
        _lvWorkers.Columns.Add("Endpoint", 170);
        _lvWorkers.Columns.Add("Status", 120);
        _lvWorkers.Columns.Add("Safe RAM", 110);
        _lvWorkers.Columns.Add("Platform", 110);
        _lvWorkers.Columns.Add("Latency", 95);
        grpNodes.Controls.Add(_lvWorkers);

        // 4. Transparent Command Preview
        var grpCmd = StyledGroup("TRANSPARENT ORCHESTRATION // RESOLVED LLAMA-SERVER COMMAND");
        grpCmd.Height = 86;
        _txtCmdPreview.BackColor = Color.Black;
        _txtCmdPreview.ForeColor = Color.White;
        _txtCmdPreview.BorderStyle = BorderStyle.FixedSingle;
        grpCmd.Controls.Add(_txtCmdPreview);

        // 5. Live Logs
        var grpLogs = StyledGroup("LIVE ENGINE & DOCTOR LOGS");
        _txtLogs.BackColor = Color.Black;
        _txtLogs.ForeColor = Color.FromArgb(220, 220, 220);
        _txtLogs.BorderStyle = BorderStyle.FixedSingle;
        grpLogs.Controls.Add(_txtLogs);

        root.Controls.Add(headerPanel, 0, 0);
        root.Controls.Add(ctrlGrid, 0, 1);
        root.Controls.Add(grpNodes, 0, 2);
        root.Controls.Add(grpCmd, 0, 3);
        root.Controls.Add(grpLogs, 0, 4);
        Controls.Add(root);
    }

    private static GroupBox StyledGroup(string title) => new()
    {
        Text = title,
        Dock = DockStyle.Fill,
        ForeColor = Color.White,
        Padding = new Padding(8)
    };

    private static void StyleButton(Button b, bool invert)
    {
        b.FlatStyle = FlatStyle.Flat;
        b.FlatAppearance.BorderSize = 1;
        b.FlatAppearance.BorderColor = Color.White;
        b.BackColor = invert ? Color.White : Color.Black;
        b.ForeColor = invert ? Color.Black : Color.White;
        b.Cursor = Cursors.Hand;
    }

    private void WireEvents()
    {
        _btnToggleWorker.Click += async (_, _) =>
        {
            await PostJsonAsync(_workerActive ? "/api/local-worker/stop" : "/api/local-worker/start", "{}");
            await RefreshStateAsync();
        };

        _btnToggleCoord.Click += async (_, _) =>
        {
            if (_coordActive)
            {
                await PostJsonAsync("/api/coordinator/stop", "{}");
            }
            else
            {
                string selPath = _cmbModels.SelectedIndex >= 0 && _cmbModels.SelectedIndex < _modelPaths.Count
                    ? _modelPaths[_cmbModels.SelectedIndex]
                    : "";
                var payload = JsonSerializer.Serialize(new { modelPath = selPath });
                await PostJsonAsync("/api/coordinator/start", payload);
            }
            await RefreshStateAsync();
        };

        _btnPickGguf.Click += async (_, _) =>
        {
            using var dlg = new OpenFileDialog
            {
                Title = "Select GGUF Model (Executed Zero-Copy In-Place)",
                Filter = "GGUF Models (*.gguf)|*.gguf|All Files (*.*)|*.*"
            };
            if (dlg.ShowDialog(this) == DialogResult.OK)
            {
                var payload = JsonSerializer.Serialize(new { modelPath = dlg.FileName });
                await PostJsonAsync("/api/coordinator/start", payload);
                await RefreshStateAsync();
            }
        };

        _btnScan.Click += async (_, _) =>
        {
            AppendLog("Scanning LAN and Tailscale for workers...");
            await PostJsonAsync("/api/scan", "{}");
            await RefreshStateAsync();
        };

        _btnInstallLlama.Click += async (_, _) =>
        {
            AppendLog("Triggered official llama.cpp download & installation...");
            await PostJsonAsync("/api/install-llama", "{}");
            await RefreshStateAsync();
        };

        _btnDoctorFix.Click += async (_, _) =>
        {
            AppendLog("Running Cluster Doctor & auto-remediating firewall/binaries...");
            var resp = await PostJsonAsync("/api/doctor?fix=1", "{}");
            if (!string.IsNullOrEmpty(resp)) AppendLog(resp);
            await RefreshStateAsync();
        };

        _btnOpenStudio.Click += (_, _) =>
        {
            Process.Start(new ProcessStartInfo { FileName = _apiBase, UseShellExecute = true });
        };
    }

    private void EnsureDaemonStarted()
    {
        try
        {
            var exePath = Path.Combine(AppContext.BaseDirectory, "llamamesh.exe");
            if (!File.Exists(exePath))
            {
                AppendLog("Notice: Place llamamesh.exe alongside LlamaMesh-Desktop.exe.");
                return;
            }
            _daemonProc = Process.Start(new ProcessStartInfo
            {
                FileName = exePath,
                Arguments = "gui --no-open",
                WorkingDirectory = AppContext.BaseDirectory,
                UseShellExecute = false,
                CreateNoWindow = true
            });
        }
        catch (Exception ex)
        {
            AppendLog("Daemon start error: " + ex.Message);
        }
    }

    private void StopOwnedDaemon()
    {
        try
        {
            if (_daemonProc is { HasExited: false }) _daemonProc.Kill(entireProcessTree: true);
        }
        catch { }
    }

    private async Task<string> PostJsonAsync(string path, string json)
    {
        try
        {
            using var content = new StringContent(json, Encoding.UTF8, "application/json");
            using var r = await _http.PostAsync(_apiBase + path, content);
            var body = await r.Content.ReadAsStringAsync();
            if (!r.IsSuccessStatusCode) AppendLog($"API {path} -> HTTP {(int)r.StatusCode}: {body}");
            return body;
        }
        catch (Exception ex)
        {
            AppendLog($"API error ({path}): {ex.Message}");
            return "";
        }
    }

    private async Task RefreshStateAsync()
    {
        try
        {
            var raw = await _http.GetStringAsync(_apiBase + "/api/status");
            using var doc = JsonDocument.Parse(raw);
            var root = doc.RootElement;

            var loc = root.GetProperty("localNode");
            var bins = root.GetProperty("binaries");
            var plan = root.GetProperty("plan");

            string nodeName = loc.GetProperty("nodeName").GetString() ?? "";
            string ip = loc.GetProperty("primaryIp").GetString() ?? "";
            long freeMb = loc.GetProperty("availableRamMb").GetInt64();
            long safeMb = loc.GetProperty("safeRpcMemoryMb").GetInt64();
            string ver = bins.GetProperty("versionTag").GetString() ?? "";

            _lblHeaderStatus.Text = $"Node: {nodeName} ({ip})  |  Free RAM: {freeMb} MB (Safe Share: {safeMb} MB)  |  llama.cpp: {ver}";

            _workerActive = root.GetProperty("workerRunning").GetBoolean();
            _lblWorkerState.Text = _workerActive ? "STATUS: ACTIVE ON MESH" : "STATUS: STOPPED";
            _btnToggleWorker.Text = _workerActive ? "STOP WORKER" : "JOIN MESH AS WORKER";

            _coordActive = root.GetProperty("coordinatorRunning").GetBoolean();
            bool healthy = root.GetProperty("coordinatorHealthy").GetBoolean();
            _lblCoordState.Text = _coordActive ? (healthy ? "STATUS: SERVING OPENAI API" : "STATUS: LOADING WEIGHTS...") : "STATUS: STOPPED";
            _btnToggleCoord.Text = _coordActive ? "STOP COORDINATOR" : "START CLUSTER & SERVE";

            bool fits = plan.GetProperty("fits").GetBoolean();
            long reqMb = plan.GetProperty("requiredTotalMb").GetInt64();
            long poolMb = plan.GetProperty("totalClusterMb").GetInt64();
            _lblMemoryFit.Text = $"MEMORY FIT: {(fits ? "READY" : "SHORT")} ({reqMb} MB needed / {poolMb} MB pooled)";
            _txtCmdPreview.Text = plan.GetProperty("resolvedCommandLine").GetString() ?? "";

            // Models dropdown sync
            var modelsArr = root.GetProperty("models");
            if (modelsArr.GetArrayLength() != _modelPaths.Count)
            {
                _modelPaths.Clear();
                _cmbModels.Items.Clear();
                foreach (var m in modelsArr.EnumerateArray())
                {
                    _modelPaths.Add(m.GetProperty("filePath").GetString() ?? "");
                    _cmbModels.Items.Add($"{m.GetProperty("fileName").GetString()} ({m.GetProperty("sizeGb").GetDouble()} GB)");
                }
                if (_cmbModels.Items.Count > 0) _cmbModels.SelectedIndex = 0;
            }

            // Workers ListView
            var workersArr = root.GetProperty("workers");
            _lvWorkers.BeginUpdate();
            _lvWorkers.Items.Clear();
            foreach (var w in workersArr.EnumerateArray())
            {
                bool reach = w.GetProperty("rpcPortReachable").GetBoolean();
                var item = new ListViewItem(w.GetProperty("nodeName").GetString() ?? "");
                item.SubItems.Add($"{w.GetProperty("primaryIp").GetString()}:{w.GetProperty("rpcPort").GetInt32()}");
                item.SubItems.Add(reach ? "RPC READY" : "IDLE AGENT");
                item.SubItems.Add($"{w.GetProperty("safeRpcMemoryMb").GetInt64()} MB");
                item.SubItems.Add(w.GetProperty("platformTag").GetString() ?? "");
                item.SubItems.Add($"{w.GetProperty("latencyMs").GetDouble()} ms");
                _lvWorkers.Items.Add(item);
            }
            _lvWorkers.EndUpdate();

            var logsRaw = await _http.GetStringAsync(_apiBase + "/api/logs");
            using var ldoc = JsonDocument.Parse(logsRaw);
            var lines = new List<string>();
            foreach (var l in ldoc.RootElement.GetProperty("coordinator").EnumerateArray()) lines.Add("[COORD] " + l.GetString());
            foreach (var l in ldoc.RootElement.GetProperty("worker").EnumerateArray()) lines.Add("[WORK]  " + l.GetString());
            if (lines.Count > 0)
            {
                var joined = string.Join(Environment.NewLine, lines.TakeLast(80));
                if (_txtLogs.Text != joined) _txtLogs.Text = joined;
            }
        }
        catch { }
    }

    private void AppendLog(string msg)
    {
        _txtLogs.AppendText($"[{DateTime.Now:HH:mm:ss}] {msg}{Environment.NewLine}");
    }
}
