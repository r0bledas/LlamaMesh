using System.Diagnostics;
using System.Globalization;
using System.Net.Http;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;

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
    private readonly HttpClient _http = new() { Timeout = TimeSpan.FromMinutes(5) };
    private Process? _daemonProc;
    private readonly string _apiBase = "http://127.0.0.1:5050";

    // Header & active transfer bar
    private readonly Label _lblHeaderStatus = new() { AutoSize = true, ForeColor = Color.FromArgb(200, 200, 200) };
    private readonly Panel _pnlTransfer = new() { Dock = DockStyle.Top, Height = 30, Visible = false, BackColor = Color.FromArgb(20, 20, 20), Padding = new Padding(6, 4, 6, 4) };
    private readonly Label _lblTransfer = new() { AutoSize = true, ForeColor = Color.White, Dock = DockStyle.Left };
    private readonly ProgressBar _pbTransfer = new() { Width = 220, Dock = DockStyle.Right, Maximum = 100 };

    // Tabs
    private readonly TabControl _tabs = new() { Dock = DockStyle.Fill };

    // Tab 1: Cluster
    private readonly Label _lblWorkerState = new() { AutoSize = true, Font = new Font("Consolas", 10F, FontStyle.Bold) };
    private readonly Label _lblCoordState = new() { AutoSize = true, Font = new Font("Consolas", 10F, FontStyle.Bold) };
    private readonly Label _lblMemoryFit = new() { AutoSize = true };
    private readonly ComboBox _cmbModels = new() { DropDownStyle = ComboBoxStyle.DropDownList, Width = 360 };
    private readonly ComboBox _cmbRouting = new() { DropDownStyle = ComboBoxStyle.DropDownList, Width = 240 };
    private readonly ListView _lvWorkers = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly TextBox _txtManualHost = new() { Width = 135, PlaceholderText = "192.168.1.50" };
    private readonly TextBox _txtManualPort = new() { Width = 65, Text = "50052" };
    private readonly TextBox _txtManualMem = new() { Width = 75, Text = "4096" };
    private readonly CheckBox _chkManualRaw = new() { Text = "Raw RPC", AutoSize = true, ForeColor = Color.White };
    private readonly Button _btnPinWorker = new() { Text = "+ PIN WORKER", Width = 115, Height = 26 };
    private readonly Button _btnRemoteStart = new() { Text = "START REMOTE RPC", Width = 145, Height = 26 };
    private readonly Button _btnRemoteStop = new() { Text = "STOP REMOTE RPC", Width = 140, Height = 26 };
    private readonly Button _btnRemoteProvision = new() { Text = "PROVISION LLAMA.CPP", Width = 165, Height = 26 };
    private readonly Label _lblDepotSummary = new() { AutoSize = true, ForeColor = Color.LightGray };
    private readonly TextBox _txtDepotCmds = new() { ReadOnly = true, Multiline = true, Height = 42, Dock = DockStyle.Fill };
    private readonly TextBox _txtCmdPreview = new() { ReadOnly = true, Multiline = true, Height = 48, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };

    private readonly Button _btnToggleWorker = new() { Text = "JOIN MESH AS WORKER", Width = 190, Height = 32 };
    private readonly Button _btnToggleCoord = new() { Text = "START CLUSTER & SERVE", Width = 200, Height = 32 };
    private readonly Button _btnBench = new() { Text = "BENCHMARK", Width = 110, Height = 32 };
    private readonly Button _btnPickGguf = new() { Text = "PICK .GGUF...", Width = 115, Height = 26 };
    private readonly Button _btnScan = new() { Text = "SCAN LAN + TAILSCALE", Width = 170, Height = 28 };
    private readonly Button _btnInstallLlama = new() { Text = "AUTO-INSTALL LLAMA.CPP", Width = 180, Height = 28 };
    private readonly Button _btnPreloadMesh = new() { Text = "PRELOAD LLAMAMESH", Width = 155, Height = 28 };
    private readonly Button _btnPreloadLlama = new() { Text = "PRELOAD LLAMA.CPP", Width = 155, Height = 28 };
    private readonly Button _btnViewDownloads = new() { Text = "DOWNLOADS / FILES", Width = 150, Height = 28 };
    private readonly Button _btnOpenDepot = new() { Text = "OPEN /DEPOT", Width = 110, Height = 28 };
    private readonly Button _btnDoctorFix = new() { Text = "DOCTOR & FIX", Width = 120, Height = 28 };
    private readonly Button _btnOpenStudio = new() { Text = "OPEN WEB STUDIO", Width = 140, Height = 28 };

    // Tab 7: Downloads & Downloaded Files
    private readonly ListView _lvDownloads = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly ListView _lvDownloadedFiles = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly Button _btnDlCancelSel = new() { Text = "CANCEL SELECTED", Width = 145, Height = 28 };
    private readonly Button _btnDlCancelAll = new() { Text = "CANCEL ALL", Width = 115, Height = 28 };
    private readonly Button _btnDlClear = new() { Text = "CLEAR FINISHED", Width = 135, Height = 28 };

    // Tab 2: Models Hub
    private readonly TextBox _txtHfQuery = new() { Width = 360, PlaceholderText = "Search HF GGUF (qwen2.5, llama-3.2, gemma, deepseek)..." };
    private readonly Button _btnHfSearch = new() { Text = "SEARCH HF HUB", Width = 135, Height = 28 };
    private readonly Button _btnHfTrending = new() { Text = "TOP TRENDING", Width = 125, Height = 28 };
    private readonly Button _btnHfInspect = new() { Text = "INSPECT QUANTS", Width = 140, Height = 28 };
    private readonly ListView _lvHfRepos = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly ListView _lvHfFiles = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };
    private readonly Button _btnPullSelectedQuant = new() { Text = "PULL SELECTED QUANT", Width = 175, Height = 28 };
    private readonly TextBox _txtDirectPull = new() { Width = 440, PlaceholderText = "owner/repo:Q4_K_M or direct Hugging Face .gguf URL..." };
    private readonly Button _btnDirectPull = new() { Text = "PULL GGUF", Width = 110, Height = 28 };
    private readonly Button _btnLinkExternal = new() { Text = "AUTO-LINK LM STUDIO / DOWNLOADS", Width = 250, Height = 28 };
    private readonly Label _lblExternalDirs = new() { AutoSize = true, ForeColor = Color.LightGray };

    // Tab 3: Chat
    private readonly TextBox _txtChatHistory = new() { ReadOnly = true, Multiline = true, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };
    private readonly TextBox _txtChatInput = new() { Dock = DockStyle.Fill, PlaceholderText = "Ask your distributed cluster anything... (Enter to send)" };
    private readonly Button _btnChatSend = new() { Text = "SEND", Width = 95, Height = 30 };
    private readonly Button _btnChatClear = new() { Text = "CLEAR", Width = 85, Height = 30 };
    private readonly Label _lblApiEndpoint = new() { AutoSize = true, ForeColor = Color.LightGray };
    private readonly List<Dictionary<string, string>> _chatMessages = new();

    // Tab 4: Settings
    private readonly TextBox _setNodeName = new() { Width = 210 };
    private readonly TextBox _setModelsDir = new() { Width = 210 };
    private readonly TextBox _setBinDir = new() { Width = 210 };
    private readonly TextBox _setCoordPort = new() { Width = 110 };
    private readonly TextBox _setRpcPort = new() { Width = 110 };
    private readonly TextBox _setAuthPin = new() { Width = 150, UseSystemPasswordChar = true };
    private readonly TextBox _setShareRatio = new() { Width = 110 };
    private readonly TextBox _setMaxMemMb = new() { Width = 110 };
    private readonly TextBox _setRpcDevice = new() { Width = 180 };
    private readonly TextBox _setCtx = new() { Width = 110 };
    private readonly TextBox _setCtk = new() { Width = 110 };
    private readonly TextBox _setCtv = new() { Width = 110 };
    private readonly TextBox _setBatch = new() { Width = 110 };
    private readonly TextBox _setUBatch = new() { Width = 110 };
    private readonly TextBox _setThreads = new() { Width = 110 };
    private readonly TextBox _setNgl = new() { Width = 110 };
    private readonly TextBox _setCustomTs = new() { Width = 180 };
    private readonly TextBox _setFa = new() { Width = 110 };
    private readonly TextBox _setTemp = new() { Width = 110 };
    private readonly TextBox _setTopP = new() { Width = 110 };
    private readonly CheckBox _setUnrestricted = new() { Text = "Unrestricted Worker Memory (no -m cap)", AutoSize = true, ForeColor = Color.White };
    private readonly CheckBox _setMlock = new() { Text = "Lock Model in RAM (--mlock)", AutoSize = true, ForeColor = Color.White };
    private readonly CheckBox _setNoMmap = new() { Text = "Disable MMAP (--no-mmap)", AutoSize = true, ForeColor = Color.White };
    private readonly TextBox _setExtraServer = new() { Width = 440, PlaceholderText = "Raw extra llama-server flags..." };
    private readonly TextBox _setExtraWorker = new() { Width = 440, PlaceholderText = "Raw extra rpc-server flags..." };
    private readonly Button _btnSaveSettings = new() { Text = "SAVE SETTINGS", Width = 150, Height = 30 };
    private readonly Button _btnSettingsReinstall = new() { Text = "UPDATE / REINSTALL LLAMA.CPP", Width = 225, Height = 30 };
    private readonly Button _btnSettingsPreloadMesh = new() { Text = "PRELOAD LLAMAMESH", Width = 165, Height = 30 };
    private readonly Button _btnSettingsPreloadLlama = new() { Text = "PRELOAD LLAMA.CPP", Width = 165, Height = 30 };

    // Tab 5: Doctor
    private readonly Button _btnRunDoctor = new() { Text = "RUN CHECKS", Width = 125, Height = 28 };
    private readonly Button _btnFixDoctor = new() { Text = "AUTO-FIX ISSUES", Width = 150, Height = 28 };
    private readonly ListView _lvDoctor = new() { View = View.Details, FullRowSelect = true, GridLines = true, Dock = DockStyle.Fill };

    // Tab 6: Logs
    private readonly TextBox _txtCoordLogs = new() { ReadOnly = true, Multiline = true, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };
    private readonly TextBox _txtWorkerLogs = new() { ReadOnly = true, Multiline = true, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };
    private readonly TextBox _txtClientLogs = new() { ReadOnly = true, Multiline = true, Dock = DockStyle.Fill, ScrollBars = ScrollBars.Vertical };

    // State
    private bool _workerActive;
    private bool _coordActive;
    private bool _settingsLoaded;
    private bool _updatingRouting;
    private long _lastPoolMb;
    private string _depotPortalUrl = "http://127.0.0.1:50050/depot";
    private string _lastSettingsJson = "{}";
    private readonly List<string> _modelPaths = new();
    private readonly List<(string Host, int AgentPort)> _workerMeta = new();
    private readonly System.Windows.Forms.Timer _pollTimer = new() { Interval = 2500 };

    public MainForm()
    {
        Text = "LlamaMesh Desktop // Distributed llama.cpp RPC Manager";
        Size = new Size(1120, 800);
        MinimumSize = new Size(940, 680);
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
        var outer = new TableLayoutPanel
        {
            Dock = DockStyle.Fill,
            ColumnCount = 1,
            RowCount = 3,
            Padding = new Padding(12)
        };
        outer.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        outer.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        outer.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));

        // Header
        var headerPanel = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, FlowDirection = FlowDirection.TopDown, Margin = new Padding(0, 0, 0, 8) };
        var title = new Label { Text = "LLAMAMESH // ZERO-CONFIG LLAMA.CPP RPC CLUSTER", Font = new Font("Consolas", 13F, FontStyle.Bold), AutoSize = true };
        _lblHeaderStatus.Text = "Starting local LlamaMesh engine...";
        headerPanel.Controls.Add(title);
        headerPanel.Controls.Add(_lblHeaderStatus);

        // Active Transfer Progress Bar
        _pnlTransfer.Controls.Add(_lblTransfer);
        _pnlTransfer.Controls.Add(_pbTransfer);

        // Build Tabs
        _tabs.TabPages.Add(BuildClusterTab());
        _tabs.TabPages.Add(BuildHubTab());
        _tabs.TabPages.Add(BuildChatTab());
        _tabs.TabPages.Add(BuildSettingsTab());
        _tabs.TabPages.Add(BuildDoctorTab());
        _tabs.TabPages.Add(BuildDownloadsTab());
        _tabs.TabPages.Add(BuildLogsTab());

        outer.Controls.Add(headerPanel, 0, 0);
        outer.Controls.Add(_pnlTransfer, 0, 1);
        outer.Controls.Add(_tabs, 0, 2);
        Controls.Add(outer);
    }

    private TabPage BuildClusterTab()
    {
        var page = StyledTab("CLUSTER");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 4, Padding = new Padding(8) };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 60F));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));

        // Top controls grid
        var ctrlGrid = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2, RowCount = 2, AutoSize = true };
        ctrlGrid.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 40F));
        ctrlGrid.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 60F));

        var grpWorker = StyledGroup("ROLE A // HELPER MACHINE (WORKER)");
        var flpW = new FlowLayoutPanel { Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, AutoSize = true, Padding = new Padding(4) };
        _lblWorkerState.Text = "STATUS: STOPPED";
        StyleButton(_btnToggleWorker, invert: true);
        flpW.Controls.Add(_lblWorkerState);
        flpW.Controls.Add(new Label { Text = "Share RAM/VRAM over LAN/Tailscale (70% auto, custom MB, or uncapped).", AutoSize = true, ForeColor = Color.Gray, Margin = new Padding(0, 4, 0, 8) });
        flpW.Controls.Add(_btnToggleWorker);
        grpWorker.Controls.Add(flpW);

        var grpCoord = StyledGroup("ROLE B // MAIN MACHINE (COORDINATOR)");
        var flpC = new FlowLayoutPanel { Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, AutoSize = true, Padding = new Padding(4) };
        _lblCoordState.Text = "STATUS: STOPPED";

        var modelRow = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(0, 3, 0, 3) };
        StyleInput(_cmbModels);
        StyleButton(_btnPickGguf, invert: false);
        modelRow.Controls.Add(_cmbModels);
        modelRow.Controls.Add(_btnPickGguf);

        _cmbRouting.Items.AddRange(new object[] { "smart", "always-mesh", "local-only" });
        _cmbRouting.SelectedIndex = 0;
        StyleInput(_cmbRouting);
        var routeRow = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(0, 2, 0, 4) };
        routeRow.Controls.Add(new Label { Text = "ROUTING:", AutoSize = true, ForeColor = Color.Gray, Padding = new Padding(0, 5, 4, 0) });
        routeRow.Controls.Add(_cmbRouting);

        _lblMemoryFit.Text = "MEMORY FIT: --";
        _lblMemoryFit.ForeColor = Color.LightGray;

        var coordBtns = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(0, 4, 0, 0) };
        StyleButton(_btnToggleCoord, invert: true);
        StyleButton(_btnBench, invert: false);
        coordBtns.Controls.Add(_btnToggleCoord);
        coordBtns.Controls.Add(_btnBench);

        flpC.Controls.Add(_lblCoordState);
        flpC.Controls.Add(modelRow);
        flpC.Controls.Add(routeRow);
        flpC.Controls.Add(_lblMemoryFit);
        flpC.Controls.Add(coordBtns);
        grpCoord.Controls.Add(flpC);

        var actionStrip = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 6, 0, 6) };
        StyleButton(_btnScan, false);
        StyleButton(_btnInstallLlama, false);
        StyleButton(_btnPreloadMesh, true);
        StyleButton(_btnPreloadLlama, true);
        StyleButton(_btnViewDownloads, false);
        StyleButton(_btnOpenDepot, false);
        StyleButton(_btnDoctorFix, false);
        StyleButton(_btnOpenStudio, false);
        actionStrip.Controls.AddRange(new Control[] { _btnScan, _btnPreloadMesh, _btnPreloadLlama, _btnViewDownloads, _btnInstallLlama, _btnOpenDepot, _btnDoctorFix, _btnOpenStudio });

        ctrlGrid.Controls.Add(grpWorker, 0, 0);
        ctrlGrid.Controls.Add(grpCoord, 1, 0);
        ctrlGrid.SetColumnSpan(actionStrip, 2);
        ctrlGrid.Controls.Add(actionStrip, 0, 1);

        // Discovered workers + remote/manual controls
        var grpNodes = StyledGroup("AUTO-DISCOVERED MESH WORKERS (LAN & TAILSCALE)");
        var nodesLayout = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 2 };
        nodesLayout.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));
        nodesLayout.RowStyles.Add(new RowStyle(SizeType.AutoSize));

        StyleListView(_lvWorkers);
        _lvWorkers.Columns.Add("Node Name", 180);
        _lvWorkers.Columns.Add("Endpoint", 170);
        _lvWorkers.Columns.Add("Status", 110);
        _lvWorkers.Columns.Add("Safe RAM", 105);
        _lvWorkers.Columns.Add("Platform", 115);
        _lvWorkers.Columns.Add("Latency", 85);
        _lvWorkers.Columns.Add("llama.cpp", 130);

        var workerActions = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 6, 0, 0) };
        StyleButton(_btnRemoteStart, false);
        StyleButton(_btnRemoteStop, false);
        StyleButton(_btnRemoteProvision, false);
        StyleInput(_txtManualHost);
        StyleInput(_txtManualPort);
        StyleInput(_txtManualMem);
        StyleButton(_btnPinWorker, false);
        workerActions.Controls.AddRange(new Control[]
        {
            _btnRemoteStart, _btnRemoteStop, _btnRemoteProvision,
            new Label { Text = "  PIN IP:", AutoSize = true, ForeColor = Color.Gray, Padding = new Padding(4, 6, 0, 0) },
            _txtManualHost, _txtManualPort, _txtManualMem, _chkManualRaw, _btnPinWorker
        });

        nodesLayout.Controls.Add(_lvWorkers, 0, 0);
        nodesLayout.Controls.Add(workerActions, 0, 1);
        grpNodes.Controls.Add(nodesLayout);

        // LAN Binary Sharing Depot Panel
        var grpDepot = StyledGroup("LAN BINARY SHARING DEPOT // OFFLINE CROSS-OS ONBOARDING");
        grpDepot.Height = 96;
        var depotLayout = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 2 };
        depotLayout.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        depotLayout.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));
        _lblDepotSummary.Text = "Depot: --";
        StyleInput(_txtDepotCmds);
        depotLayout.Controls.Add(_lblDepotSummary, 0, 0);
        depotLayout.Controls.Add(_txtDepotCmds, 0, 1);
        grpDepot.Controls.Add(depotLayout);

        // Transparent Command Preview
        var grpCmd = StyledGroup("TRANSPARENT ORCHESTRATION // RESOLVED LLAMA-SERVER COMMAND");
        grpCmd.Height = 82;
        StyleInput(_txtCmdPreview);
        grpCmd.Controls.Add(_txtCmdPreview);

        root.Controls.Add(ctrlGrid, 0, 0);
        root.Controls.Add(grpNodes, 0, 1);
        root.Controls.Add(grpDepot, 0, 2);
        root.Controls.Add(grpCmd, 0, 3);
        page.Controls.Add(root);
        return page;
    }

    private TabPage BuildHubTab()
    {
        var page = StyledTab("MODELS HUB");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 4, Padding = new Padding(8) };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 48F));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 52F));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));

        var searchRow = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 0, 0, 6) };
        StyleInput(_txtHfQuery);
        StyleButton(_btnHfSearch, true);
        StyleButton(_btnHfTrending, false);
        StyleButton(_btnHfInspect, false);
        searchRow.Controls.AddRange(new Control[] { _txtHfQuery, _btnHfSearch, _btnHfTrending, _btnHfInspect });

        var grpRepos = StyledGroup("HUGGING FACE GGUF REPOSITORIES (SELECT & CLICK INSPECT QUANTS)");
        StyleListView(_lvHfRepos);
        _lvHfRepos.Columns.Add("Repository ID", 420);
        _lvHfRepos.Columns.Add("Downloads", 120);
        _lvHfRepos.Columns.Add("Likes", 90);
        _lvHfRepos.Columns.Add("Last Modified", 180);
        grpRepos.Controls.Add(_lvHfRepos);

        var grpFiles = StyledGroup("QUANTIZATIONS & CLUSTER RAM FIT");
        var filesLayout = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 2 };
        filesLayout.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));
        filesLayout.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        StyleListView(_lvHfFiles);
        _lvHfFiles.Columns.Add("Filename", 380);
        _lvHfFiles.Columns.Add("Quant", 110);
        _lvHfFiles.Columns.Add("Size (GB)", 100);
        _lvHfFiles.Columns.Add("Est. RAM", 110);
        _lvHfFiles.Columns.Add("Cluster Fit", 130);
        StyleButton(_btnPullSelectedQuant, true);
        var pullBar = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 6, 0, 0) };
        pullBar.Controls.Add(_btnPullSelectedQuant);
        filesLayout.Controls.Add(_lvHfFiles, 0, 0);
        filesLayout.Controls.Add(pullBar, 0, 1);
        grpFiles.Controls.Add(filesLayout);

        var grpDirect = StyledGroup("DIRECT PULL & ZERO-COPY EXTERNAL FOLDERS (LM STUDIO / DOWNLOADS)");
        var dirFlow = new FlowLayoutPanel { Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, AutoSize = true };
        var pullRow = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight };
        StyleInput(_txtDirectPull);
        StyleButton(_btnDirectPull, true);
        StyleButton(_btnLinkExternal, false);
        pullRow.Controls.AddRange(new Control[] { _txtDirectPull, _btnDirectPull, _btnLinkExternal });
        _lblExternalDirs.Text = "Linked folders: --";
        dirFlow.Controls.Add(pullRow);
        dirFlow.Controls.Add(_lblExternalDirs);
        grpDirect.Controls.Add(dirFlow);

        root.Controls.Add(searchRow, 0, 0);
        root.Controls.Add(grpRepos, 0, 1);
        root.Controls.Add(grpFiles, 0, 2);
        root.Controls.Add(grpDirect, 0, 3);
        page.Controls.Add(root);
        return page;
    }

    private TabPage BuildChatTab()
    {
        var page = StyledTab("CHAT");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 3, Padding = new Padding(8) };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));

        _lblApiEndpoint.Text = "OpenAI-Compatible API: http://127.0.0.1:8080/v1 (API Key: llamamesh-local)";
        StyleInput(_txtChatHistory);
        _txtChatHistory.Text = "[SYSTEM] Start the Coordinator on the CLUSTER tab, then send a message below." + Environment.NewLine;

        var inputBar = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 3, RowCount = 1, Height = 36, Margin = new Padding(0, 8, 0, 0) };
        inputBar.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100F));
        inputBar.ColumnStyles.Add(new ColumnStyle(SizeType.AutoSize));
        inputBar.ColumnStyles.Add(new ColumnStyle(SizeType.AutoSize));
        StyleInput(_txtChatInput);
        StyleButton(_btnChatSend, true);
        StyleButton(_btnChatClear, false);
        inputBar.Controls.Add(_txtChatInput, 0, 0);
        inputBar.Controls.Add(_btnChatSend, 1, 0);
        inputBar.Controls.Add(_btnChatClear, 2, 0);

        root.Controls.Add(_lblApiEndpoint, 0, 0);
        root.Controls.Add(_txtChatHistory, 0, 1);
        root.Controls.Add(inputBar, 0, 2);
        page.Controls.Add(root);
        return page;
    }

    private TabPage BuildSettingsTab()
    {
        var page = StyledTab("SETTINGS");
        var scroll = new Panel { Dock = DockStyle.Fill, AutoScroll = true, Padding = new Padding(10) };
        var stack = new FlowLayoutPanel { Dock = DockStyle.Top, FlowDirection = FlowDirection.TopDown, AutoSize = true, WrapContents = false };

        var grid = new TableLayoutPanel { AutoSize = true, ColumnCount = 4, Padding = new Padding(4) };
        void AddField(string label, Control ctl, int colPair, int row)
        {
            if (ctl is TextBox tb) StyleInput(tb);
            grid.Controls.Add(new Label { Text = label, AutoSize = true, ForeColor = Color.LightGray, Padding = new Padding(4, 6, 8, 4) }, colPair * 2, row);
            grid.Controls.Add(ctl, colPair * 2 + 1, row);
        }

        AddField("Node Name:", _setNodeName, 0, 0); AddField("Coordinator Port:", _setCoordPort, 1, 0);
        AddField("Models Directory:", _setModelsDir, 0, 1); AddField("RPC Worker Port:", _setRpcPort, 1, 1);
        AddField("llama.cpp Bin Dir:", _setBinDir, 0, 2); AddField("Pairing PIN:", _setAuthPin, 1, 2);
        AddField("Worker RAM Ratio:", _setShareRatio, 0, 3); AddField("Explicit Worker MB:", _setMaxMemMb, 1, 3);
        AddField("Worker RPC Device (-d):", _setRpcDevice, 0, 4); AddField("Custom Tensor Split (-ts):", _setCustomTs, 1, 4);
        AddField("Context Size (-c):", _setCtx, 0, 5); AddField("Flash Attention (-fa):", _setFa, 1, 5);
        AddField("KV Cache K (-ctk):", _setCtk, 0, 6); AddField("KV Cache V (-ctv):", _setCtv, 1, 6);
        AddField("Batch Size (-b):", _setBatch, 0, 7); AddField("Micro-Batch (-ub):", _setUBatch, 1, 7);
        AddField("CPU Threads (-t):", _setThreads, 0, 8); AddField("GPU/RPC Layers (-ngl):", _setNgl, 1, 8);
        AddField("Temperature:", _setTemp, 0, 9); AddField("Top-P:", _setTopP, 1, 9);

        var checks = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(4, 10, 4, 8) };
        checks.Controls.AddRange(new Control[] { _setUnrestricted, _setMlock, _setNoMmap });

        StyleInput(_setExtraServer);
        StyleInput(_setExtraWorker);
        var extraPanel = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.TopDown, Margin = new Padding(4, 4, 4, 10) };
        extraPanel.Controls.Add(new Label { Text = "RAW EXTRA LLAMA-SERVER FLAGS (VERBATIM):", AutoSize = true, ForeColor = Color.LightGray });
        extraPanel.Controls.Add(_setExtraServer);
        extraPanel.Controls.Add(new Label { Text = "RAW EXTRA GGML-RPC-SERVER FLAGS (VERBATIM):", AutoSize = true, ForeColor = Color.LightGray, Margin = new Padding(0, 6, 0, 0) });
        extraPanel.Controls.Add(_setExtraWorker);

        var btns = new FlowLayoutPanel { AutoSize = true, FlowDirection = FlowDirection.LeftToRight, Margin = new Padding(4, 6, 4, 10) };
        StyleButton(_btnSaveSettings, true);
        StyleButton(_btnSettingsReinstall, false);
        StyleButton(_btnSettingsPreloadMesh, true);
        StyleButton(_btnSettingsPreloadLlama, true);
        btns.Controls.AddRange(new Control[] { _btnSaveSettings, _btnSettingsReinstall, _btnSettingsPreloadMesh, _btnSettingsPreloadLlama });

        stack.Controls.Add(grid);
        stack.Controls.Add(checks);
        stack.Controls.Add(extraPanel);
        stack.Controls.Add(btns);
        scroll.Controls.Add(stack);
        page.Controls.Add(scroll);
        return page;
    }

    private TabPage BuildDoctorTab()
    {
        var page = StyledTab("DOCTOR");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 2, Padding = new Padding(8) };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 100F));

        var bar = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 0, 0, 8) };
        StyleButton(_btnRunDoctor, false);
        StyleButton(_btnFixDoctor, true);
        bar.Controls.AddRange(new Control[] { _btnRunDoctor, _btnFixDoctor });

        StyleListView(_lvDoctor);
        _lvDoctor.Columns.Add("Status", 90);
        _lvDoctor.Columns.Add("Check", 260);
        _lvDoctor.Columns.Add("Detail", 660);

        root.Controls.Add(bar, 0, 0);
        root.Controls.Add(_lvDoctor, 0, 1);
        page.Controls.Add(root);
        return page;
    }

    private TabPage BuildDownloadsTab()
    {
        var page = StyledTab("DOWNLOADS");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 1, RowCount = 3, Padding = new Padding(8) };
        root.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 50F));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 50F));

        var bar = new FlowLayoutPanel { Dock = DockStyle.Fill, AutoSize = true, Margin = new Padding(0, 0, 0, 6) };
        StyleButton(_btnDlCancelSel, false);
        StyleButton(_btnDlCancelAll, true);
        StyleButton(_btnDlClear, false);
        bar.Controls.AddRange(new Control[] { _btnDlCancelSel, _btnDlCancelAll, _btnDlClear });

        var grpActive = StyledGroup("PER-FILE DOWNLOAD QUEUE (INDIVIDUAL PROGRESS & CANCEL)");
        StyleListView(_lvDownloads);
        _lvDownloads.Columns.Add("File", 360);
        _lvDownloads.Columns.Add("Category", 95);
        _lvDownloads.Columns.Add("Status", 105);
        _lvDownloads.Columns.Add("Progress", 90);
        _lvDownloads.Columns.Add("Transferred", 170);
        _lvDownloads.Columns.Add("Note", 200);
        grpActive.Controls.Add(_lvDownloads);

        var grpFiles = StyledGroup("ALL DOWNLOADED FILES (DEPOT LLAMAMESH, LLAMA.CPP & LOCAL MODELS)");
        StyleListView(_lvDownloadedFiles);
        _lvDownloadedFiles.Columns.Add("Category", 110);
        _lvDownloadedFiles.Columns.Add("Filename", 520);
        _lvDownloadedFiles.Columns.Add("Size", 120);
        grpFiles.Controls.Add(_lvDownloadedFiles);

        root.Controls.Add(bar, 0, 0);
        root.Controls.Add(grpActive, 0, 1);
        root.Controls.Add(grpFiles, 0, 2);
        page.Controls.Add(root);
        return page;
    }

    private TabPage BuildLogsTab()
    {
        var page = StyledTab("LOGS");
        var root = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2, RowCount = 2, Padding = new Padding(8) };
        root.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 50F));
        root.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 50F));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 70F));
        root.RowStyles.Add(new RowStyle(SizeType.Percent, 30F));

        var grpCoord = StyledGroup("COORDINATOR LOGS (LLAMA-SERVER)");
        StyleInput(_txtCoordLogs);
        grpCoord.Controls.Add(_txtCoordLogs);

        var grpWork = StyledGroup("WORKER LOGS (RPC-SERVER)");
        StyleInput(_txtWorkerLogs);
        grpWork.Controls.Add(_txtWorkerLogs);

        var grpClient = StyledGroup("DESKTOP CLIENT ACTIVITY");
        StyleInput(_txtClientLogs);
        grpClient.Controls.Add(_txtClientLogs);

        root.Controls.Add(grpCoord, 0, 0);
        root.Controls.Add(grpWork, 1, 0);
        root.SetColumnSpan(grpClient, 2);
        root.Controls.Add(grpClient, 0, 1);
        page.Controls.Add(root);
        return page;
    }

    private static TabPage StyledTab(string title) => new(title)
    {
        BackColor = Color.FromArgb(12, 12, 12),
        ForeColor = Color.White
    };

    private static GroupBox StyledGroup(string title) => new()
    {
        Text = title,
        Dock = DockStyle.Fill,
        ForeColor = Color.White,
        Padding = new Padding(6)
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

    private static void StyleInput(Control c)
    {
        c.BackColor = Color.Black;
        c.ForeColor = Color.White;
        if (c is TextBox tb) tb.BorderStyle = BorderStyle.FixedSingle;
    }

    private static void StyleListView(ListView lv)
    {
        lv.BackColor = Color.Black;
        lv.ForeColor = Color.White;
        lv.BorderStyle = BorderStyle.FixedSingle;
    }

    private void WireEvents()
    {
        _tabs.SelectedIndexChanged += async (_, _) =>
        {
            if (_tabs.SelectedTab?.Text == "DOCTOR" && _lvDoctor.Items.Count == 0)
                await RunDoctorAsync(false);
        };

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
                await PostJsonAsync("/api/coordinator/start", JsonSerializer.Serialize(new { modelPath = selPath }));
            }
            await RefreshStateAsync();
        };

        _btnBench.Click += async (_, _) =>
        {
            AppendLog("Running cluster benchmark...");
            var resp = await PostJsonAsync("/api/benchmark", "{}");
            if (!string.IsNullOrEmpty(resp))
            {
                AppendLog("Benchmark result: " + resp);
                MessageBox.Show(this, resp, "Cluster Benchmark", MessageBoxButtons.OK, MessageBoxIcon.Information);
            }
        };

        _cmbRouting.SelectedIndexChanged += async (_, _) =>
        {
            if (_updatingRouting || string.IsNullOrEmpty(_lastSettingsJson)) return;
            try
            {
                var node = JsonNode.Parse(_lastSettingsJson)?.AsObject();
                if (node != null && _cmbRouting.SelectedItem is string mode)
                {
                    node["routingMode"] = mode;
                    await PostJsonAsync("/api/settings", node.ToJsonString());
                    await RefreshStateAsync();
                }
            }
            catch { }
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
                await PostJsonAsync("/api/coordinator/start", JsonSerializer.Serialize(new { modelPath = dlg.FileName }));
                await RefreshStateAsync();
            }
        };

        _btnScan.Click += async (_, _) =>
        {
            AppendLog("Scanning LAN and Tailscale for workers...");
            await PostJsonAsync("/api/scan", "{}");
            await RefreshStateAsync();
        };

        _btnInstallLlama.Click += async (_, _) => await TriggerInstallLlamaAsync();
        _btnSettingsReinstall.Click += async (_, _) => await TriggerInstallLlamaAsync();

        _btnPreloadMesh.Click += async (_, _) => await TriggerPreloadDepotAsync("llamamesh");
        _btnSettingsPreloadMesh.Click += async (_, _) => await TriggerPreloadDepotAsync("llamamesh");
        _btnPreloadLlama.Click += async (_, _) => await TriggerPreloadDepotAsync("llama.cpp");
        _btnSettingsPreloadLlama.Click += async (_, _) => await TriggerPreloadDepotAsync("llama.cpp");
        _btnViewDownloads.Click += (_, _) => _tabs.SelectedIndex = 5;

        _btnDlCancelSel.Click += async (_, _) =>
        {
            if (_lvDownloads.SelectedItems.Count == 0) return;
            var id = _lvDownloads.SelectedItems[0].Tag as string ?? "";
            if (!string.IsNullOrEmpty(id))
            {
                await PostJsonAsync("/api/downloads/cancel", JsonSerializer.Serialize(new { id }));
                await RefreshStateAsync();
            }
        };
        _btnDlCancelAll.Click += async (_, _) =>
        {
            await PostJsonAsync("/api/downloads/cancel", "{}");
            await RefreshStateAsync();
        };
        _btnDlClear.Click += async (_, _) =>
        {
            await PostJsonAsync("/api/downloads/clear", "{}");
            await RefreshStateAsync();
        };

        _btnOpenDepot.Click += (_, _) => OpenUrl(_depotPortalUrl);
        _btnOpenStudio.Click += (_, _) => OpenUrl(_apiBase);

        _btnDoctorFix.Click += async (_, _) =>
        {
            _tabs.SelectedIndex = 4; // DOCTOR tab
            await RunDoctorAsync(true);
        };
        _btnRunDoctor.Click += async (_, _) => await RunDoctorAsync(false);
        _btnFixDoctor.Click += async (_, _) => await RunDoctorAsync(true);

        _btnRemoteStart.Click += async (_, _) => await ControlSelectedWorkerAsync(true);
        _btnRemoteStop.Click += async (_, _) => await ControlSelectedWorkerAsync(false);
        _btnRemoteProvision.Click += async (_, _) =>
        {
            if (_lvWorkers.SelectedIndices.Count == 0) return;
            var idx = _lvWorkers.SelectedIndices[0];
            if (idx < 0 || idx >= _workerMeta.Count) return;
            var (host, port) = _workerMeta[idx];
            AppendLog($"Provisioning llama.cpp on remote worker {host}:{port}...");
            await PostJsonAsync("/api/provision-worker", JsonSerializer.Serialize(new { host, agentPort = port }));
            await RefreshStateAsync();
        };

        _btnPinWorker.Click += async (_, _) =>
        {
            var host = _txtManualHost.Text.Trim();
            if (string.IsNullOrEmpty(host)) return;
            int.TryParse(_txtManualPort.Text.Trim(), out int port);
            if (port <= 0) port = 50052;
            long.TryParse(_txtManualMem.Text.Trim(), out long mem);
            if (mem <= 0) mem = 4096;
            try
            {
                var node = JsonNode.Parse(_lastSettingsJson)?.AsObject();
                if (node == null) return;
                var arr = node["savedWorkers"]?.AsArray() ?? new JsonArray();
                arr.Add(new JsonObject
                {
                    ["id"] = $"{host}:{port}",
                    ["name"] = host,
                    ["host"] = host,
                    ["rpcPort"] = port,
                    ["agentPort"] = 50050,
                    ["isRawRpcOnly"] = _chkManualRaw.Checked,
                    ["enabled"] = true,
                    ["manualMemoryMb"] = mem
                });
                node["savedWorkers"] = arr;
                await PostJsonAsync("/api/settings", node.ToJsonString());
                _txtManualHost.Clear();
                await RefreshStateAsync();
            }
            catch (Exception ex) { AppendLog("Pin worker error: " + ex.Message); }
        };

        // Models Hub events
        _btnHfSearch.Click += async (_, _) => await SearchHfAsync(_txtHfQuery.Text.Trim());
        _btnHfTrending.Click += async (_, _) => await SearchHfAsync("");
        _txtHfQuery.KeyDown += async (_, e) =>
        {
            if (e.KeyCode == Keys.Enter)
            {
                e.SuppressKeyPress = true;
                await SearchHfAsync(_txtHfQuery.Text.Trim());
            }
        };
        _btnHfInspect.Click += async (_, _) => await InspectSelectedHfRepoAsync();
        _lvHfRepos.DoubleClick += async (_, _) => await InspectSelectedHfRepoAsync();

        _btnPullSelectedQuant.Click += async (_, _) =>
        {
            if (_lvHfFiles.SelectedItems.Count == 0) return;
            var url = _lvHfFiles.SelectedItems[0].Tag as string;
            if (string.IsNullOrEmpty(url)) return;
            AppendLog($"Pulling GGUF: {url}");
            await PostJsonAsync("/api/pull-model", JsonSerializer.Serialize(new { target = url }));
            await RefreshStateAsync();
        };

        _btnDirectPull.Click += async (_, _) =>
        {
            var target = _txtDirectPull.Text.Trim();
            if (string.IsNullOrEmpty(target)) return;
            AppendLog($"Pulling GGUF target: {target}");
            await PostJsonAsync("/api/pull-model", JsonSerializer.Serialize(new { target }));
            await RefreshStateAsync();
        };

        _btnLinkExternal.Click += async (_, _) =>
        {
            var resp = await PostJsonAsync("/api/import-external-dirs", "{}");
            AppendLog("External model folders link result: " + resp);
            await RefreshStateAsync();
        };

        // Chat events
        _btnChatSend.Click += async (_, _) => await SendChatAsync();
        _txtChatInput.KeyDown += async (_, e) =>
        {
            if (e.KeyCode == Keys.Enter)
            {
                e.SuppressKeyPress = true;
                await SendChatAsync();
            }
        };
        _btnChatClear.Click += (_, _) =>
        {
            _chatMessages.Clear();
            _txtChatHistory.Text = "[SYSTEM] Chat cleared." + Environment.NewLine;
        };

        // Settings events
        _btnSaveSettings.Click += async (_, _) => await SaveSettingsAsync();
    }

    private async Task TriggerInstallLlamaAsync()
    {
        AppendLog("Triggered official llama.cpp download & installation...");
        await PostJsonAsync("/api/install-llama", "{}");
        await RefreshStateAsync();
    }

    private async Task TriggerPreloadDepotAsync(string target)
    {
        AppendLog($"Queuing {target} cross-OS binaries into local LAN Sharing Depot...");
        await PostJsonAsync("/api/preload-depot", JsonSerializer.Serialize(new { target }));
        _tabs.SelectedIndex = 5; // DOWNLOADS tab
        await RefreshStateAsync();
    }

    private async Task ControlSelectedWorkerAsync(bool start)
    {
        if (_lvWorkers.SelectedIndices.Count == 0) return;
        var idx = _lvWorkers.SelectedIndices[0];
        if (idx < 0 || idx >= _workerMeta.Count) return;
        var (host, port) = _workerMeta[idx];
        await PostJsonAsync("/api/remote-worker", JsonSerializer.Serialize(new { host, agentPort = port, start }));
        await RefreshStateAsync();
    }

    private async Task SearchHfAsync(string query)
    {
        try
        {
            AppendLog($"Searching Hugging Face GGUF Hub: '{query}'...");
            var raw = await _http.GetStringAsync($"{_apiBase}/api/hf/search?q={Uri.EscapeDataString(query)}");
            using var doc = JsonDocument.Parse(raw);
            _lvHfRepos.BeginUpdate();
            _lvHfRepos.Items.Clear();
            foreach (var r in doc.RootElement.GetProperty("results").EnumerateArray())
            {
                var item = new ListViewItem(r.GetProperty("id").GetString() ?? "");
                item.SubItems.Add(r.GetProperty("downloads").GetInt64().ToString("N0"));
                item.SubItems.Add(r.GetProperty("likes").GetInt64().ToString("N0"));
                item.SubItems.Add(r.GetProperty("lastModified").GetString() ?? "");
                _lvHfRepos.Items.Add(item);
            }
            _lvHfRepos.EndUpdate();
        }
        catch (Exception ex) { AppendLog("HF search error: " + ex.Message); }
    }

    private async Task InspectSelectedHfRepoAsync()
    {
        if (_lvHfRepos.SelectedItems.Count == 0) return;
        var repo = _lvHfRepos.SelectedItems[0].Text;
        try
        {
            AppendLog($"Inspecting quantizations for {repo}...");
            var raw = await _http.GetStringAsync($"{_apiBase}/api/hf/files?repo={Uri.EscapeDataString(repo)}");
            using var doc = JsonDocument.Parse(raw);
            _lvHfFiles.BeginUpdate();
            _lvHfFiles.Items.Clear();
            foreach (var f in doc.RootElement.GetProperty("files").EnumerateArray())
            {
                long estMb = f.GetProperty("estimatedTotalMb").GetInt64();
                bool fits = _lastPoolMb > 0 && estMb <= _lastPoolMb;
                var item = new ListViewItem(f.GetProperty("fileName").GetString() ?? "");
                item.SubItems.Add(f.GetProperty("quantization").GetString() ?? "");
                item.SubItems.Add($"{f.GetProperty("sizeGb").GetDouble():0.00} GB");
                item.SubItems.Add($"{estMb} MB");
                item.SubItems.Add(fits ? "FITS POOL" : "EXCEEDS POOL");
                item.Tag = f.GetProperty("downloadUrl").GetString() ?? "";
                _lvHfFiles.Items.Add(item);
            }
            _lvHfFiles.EndUpdate();
        }
        catch (Exception ex) { AppendLog("HF inspect error: " + ex.Message); }
    }

    private async Task SendChatAsync()
    {
        var prompt = _txtChatInput.Text.Trim();
        if (string.IsNullOrEmpty(prompt)) return;
        _txtChatInput.Clear();
        _chatMessages.Add(new Dictionary<string, string> { ["role"] = "user", ["content"] = prompt });
        _txtChatHistory.AppendText($"\r\n[YOU] {prompt}\r\n");
        _btnChatSend.Enabled = false;
        try
        {
            var body = await PostJsonAsync("/api/chat", JsonSerializer.Serialize(new { messages = _chatMessages }));
            using var doc = JsonDocument.Parse(body);
            if (doc.RootElement.TryGetProperty("reply", out var repEl))
            {
                var reply = repEl.GetString() ?? "";
                var tps = doc.RootElement.TryGetProperty("tps", out var tpsEl) ? tpsEl.GetDouble() : 0;
                _chatMessages.Add(new Dictionary<string, string> { ["role"] = "assistant", ["content"] = reply });
                _txtChatHistory.AppendText($"[CLUSTER ({tps:0.0} tok/s)] {reply}\r\n");
            }
            else if (doc.RootElement.TryGetProperty("error", out var errEl))
            {
                _txtChatHistory.AppendText($"[ERROR] {errEl.GetString()}\r\n");
            }
        }
        catch (Exception ex) { _txtChatHistory.AppendText($"[ERROR] {ex.Message}\r\n"); }
        finally { _btnChatSend.Enabled = true; }
    }

    private async Task RunDoctorAsync(bool fix)
    {
        try
        {
            AppendLog(fix ? "Running Cluster Doctor with auto-fix..." : "Running Cluster Doctor checks...");
            var raw = await _http.GetStringAsync($"{_apiBase}/api/doctor?fix={(fix ? "1" : "0")}");
            using var doc = JsonDocument.Parse(raw);
            _lvDoctor.BeginUpdate();
            _lvDoctor.Items.Clear();
            foreach (var it in doc.RootElement.EnumerateArray())
            {
                var item = new ListViewItem(it.GetProperty("status").GetString() ?? "");
                item.SubItems.Add(it.GetProperty("title").GetString() ?? "");
                item.SubItems.Add(it.GetProperty("detail").GetString() ?? "");
                _lvDoctor.Items.Add(item);
            }
            _lvDoctor.EndUpdate();
        }
        catch (Exception ex) { AppendLog("Doctor error: " + ex.Message); }
    }

    private async Task SaveSettingsAsync()
    {
        try
        {
            var node = JsonNode.Parse(_lastSettingsJson)?.AsObject();
            if (node == null) return;
            node["nodeName"] = _setNodeName.Text.Trim();
            node["modelsDirectory"] = _setModelsDir.Text.Trim();
            node["llamaBinDirectory"] = _setBinDir.Text.Trim();
            if (int.TryParse(_setCoordPort.Text.Trim(), out int cp)) node["coordinatorPort"] = cp;
            if (int.TryParse(_setRpcPort.Text.Trim(), out int rp)) node["rpcPort"] = rp;
            node["authPin"] = _setAuthPin.Text;
            if (double.TryParse(_setShareRatio.Text.Trim(), CultureInfo.InvariantCulture, out double sr)) node["workerShareRatio"] = sr;
            if (long.TryParse(_setMaxMemMb.Text.Trim(), out long mm)) node["workerMaxMemoryMb"] = mm;
            node["unrestrictedMemory"] = _setUnrestricted.Checked;
            node["rpcDevice"] = _setRpcDevice.Text.Trim();
            node["customTensorSplit"] = _setCustomTs.Text.Trim();
            node["extraServerArgs"] = _setExtraServer.Text.Trim();
            node["extraWorkerArgs"] = _setExtraWorker.Text.Trim();

            var inf = node["inference"]?.AsObject() ?? new JsonObject();
            if (int.TryParse(_setCtx.Text.Trim(), out int ctx)) inf["contextSize"] = ctx;
            inf["kvCacheTypeK"] = _setCtk.Text.Trim();
            inf["kvCacheTypeV"] = _setCtv.Text.Trim();
            if (int.TryParse(_setBatch.Text.Trim(), out int b)) inf["batchSize"] = b;
            if (int.TryParse(_setUBatch.Text.Trim(), out int ub)) inf["uBatchSize"] = ub;
            if (int.TryParse(_setThreads.Text.Trim(), out int th)) inf["threads"] = th;
            if (int.TryParse(_setNgl.Text.Trim(), out int ngl)) inf["gpuLayers"] = ngl;
            inf["flashAttention"] = _setFa.Text.Trim();
            if (double.TryParse(_setTemp.Text.Trim(), CultureInfo.InvariantCulture, out double tmp)) inf["temperature"] = tmp;
            if (double.TryParse(_setTopP.Text.Trim(), CultureInfo.InvariantCulture, out double tp)) inf["topP"] = tp;
            inf["mlock"] = _setMlock.Checked;
            inf["noMmap"] = _setNoMmap.Checked;
            node["inference"] = inf;

            await PostJsonAsync("/api/settings", node.ToJsonString());
            AppendLog("Cluster & engine settings saved.");
            await RefreshStateAsync();
        }
        catch (Exception ex) { AppendLog("Save settings error: " + ex.Message); }
    }

    private void PopulateSettingsFields(JsonElement s)
    {
        _setNodeName.Text = s.GetProperty("nodeName").GetString() ?? "";
        _setModelsDir.Text = s.GetProperty("modelsDirectory").GetString() ?? "";
        _setBinDir.Text = s.GetProperty("llamaBinDirectory").GetString() ?? "";
        _setCoordPort.Text = s.GetProperty("coordinatorPort").GetInt32().ToString();
        _setRpcPort.Text = s.GetProperty("rpcPort").GetInt32().ToString();
        _setAuthPin.Text = s.GetProperty("authPin").GetString() ?? "";
        _setShareRatio.Text = s.GetProperty("workerShareRatio").GetDouble().ToString("0.00", CultureInfo.InvariantCulture);
        _setMaxMemMb.Text = s.GetProperty("workerMaxMemoryMb").GetInt64().ToString();
        _setUnrestricted.Checked = s.GetProperty("unrestrictedMemory").GetBoolean();
        _setRpcDevice.Text = s.GetProperty("rpcDevice").GetString() ?? "";
        _setCustomTs.Text = s.GetProperty("customTensorSplit").GetString() ?? "";
        _setExtraServer.Text = s.GetProperty("extraServerArgs").GetString() ?? "";
        _setExtraWorker.Text = s.GetProperty("extraWorkerArgs").GetString() ?? "";

        var inf = s.GetProperty("inference");
        _setCtx.Text = inf.GetProperty("contextSize").GetInt32().ToString();
        _setCtk.Text = inf.GetProperty("kvCacheTypeK").GetString() ?? "";
        _setCtv.Text = inf.GetProperty("kvCacheTypeV").GetString() ?? "";
        _setBatch.Text = inf.GetProperty("batchSize").GetInt32().ToString();
        _setUBatch.Text = inf.GetProperty("uBatchSize").GetInt32().ToString();
        _setThreads.Text = inf.GetProperty("threads").GetInt32().ToString();
        _setNgl.Text = inf.GetProperty("gpuLayers").GetInt32().ToString();
        _setFa.Text = inf.GetProperty("flashAttention").GetString() ?? "";
        _setTemp.Text = inf.GetProperty("temperature").GetDouble().ToString("0.00", CultureInfo.InvariantCulture);
        _setTopP.Text = inf.GetProperty("topP").GetDouble().ToString("0.00", CultureInfo.InvariantCulture);
        _setMlock.Checked = inf.GetProperty("mlock").GetBoolean();
        _setNoMmap.Checked = inf.GetProperty("noMmap").GetBoolean();
    }

    private static void OpenUrl(string url)
    {
        try { Process.Start(new ProcessStartInfo { FileName = url, UseShellExecute = true }); }
        catch { }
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
        catch (Exception ex) { AppendLog("Daemon start error: " + ex.Message); }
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

            var settingsEl = root.GetProperty("settings");
            _lastSettingsJson = settingsEl.GetRawText();
            if (!_settingsLoaded)
            {
                PopulateSettingsFields(settingsEl);
                _settingsLoaded = true;
            }

            var loc = root.GetProperty("localNode");
            var bins = root.GetProperty("binaries");
            var plan = root.GetProperty("plan");
            var depot = root.GetProperty("depot");
            var dl = root.GetProperty("download");

            string nodeName = loc.GetProperty("nodeName").GetString() ?? "";
            string ip = loc.GetProperty("primaryIp").GetString() ?? "";
            int agentPort = settingsEl.GetProperty("agentPort").GetInt32();
            int coordPort = settingsEl.GetProperty("coordinatorPort").GetInt32();
            long freeMb = loc.GetProperty("availableRamMb").GetInt64();
            long safeMb = loc.GetProperty("safeRpcMemoryMb").GetInt64();
            string ver = bins.GetProperty("versionTag").GetString() ?? "";
            int depotFiles = depot.GetProperty("totalFiles").GetInt32();
            double depotMb = depot.GetProperty("totalSizeMb").GetDouble();

            _lblHeaderStatus.Text = $"Node: {nodeName} ({ip})  |  Free RAM: {freeMb} MB (Safe: {safeMb} MB)  |  llama.cpp: {ver}  |  Depot: {depotFiles} files ({depotMb:0.0} MB)";
            _lblApiEndpoint.Text = $"OpenAI-Compatible API: http://{ip}:{coordPort}/v1  (API Key: llamamesh-local)";

            // Transfer progress banner
            bool dlActive = dl.GetProperty("active").GetBoolean();
            _pnlTransfer.Visible = dlActive;
            if (dlActive)
            {
                int pct = Math.Clamp(dl.GetProperty("progress").GetInt32(), 0, 100);
                _lblTransfer.Text = $"{dl.GetProperty("stage").GetString()} ({pct}%)";
                _pbTransfer.Value = pct;
            }

            // Depot panel
            _depotPortalUrl = $"http://{ip}:{agentPort}/depot";
            _lblDepotSummary.Text = $"Cached: {depotFiles} cross-OS file(s) ({depotMb:0.0} MB)  |  Portal: {_depotPortalUrl}";
            _txtDepotCmds.Text = $"Windows LAN Join : irm http://{ip}:{agentPort}/depot/install.ps1 | iex\r\nmacOS/Linux Join : curl -fsSL http://{ip}:{agentPort}/depot/install.sh | sh";

            // Worker & Coordinator state
            _workerActive = root.GetProperty("workerRunning").GetBoolean();
            _lblWorkerState.Text = _workerActive ? "STATUS: ACTIVE ON MESH" : "STATUS: STOPPED";
            _btnToggleWorker.Text = _workerActive ? "STOP WORKER" : "JOIN MESH AS WORKER";

            _coordActive = root.GetProperty("coordinatorRunning").GetBoolean();
            bool healthy = root.GetProperty("coordinatorHealthy").GetBoolean();
            _lblCoordState.Text = _coordActive ? (healthy ? $"STATUS: SERVING :{coordPort}" : "STATUS: LOADING WEIGHTS...") : "STATUS: STOPPED";
            _btnToggleCoord.Text = _coordActive ? "STOP COORDINATOR" : "START CLUSTER & SERVE";

            string routeMode = settingsEl.GetProperty("routingMode").GetString() ?? "smart";
            if (_cmbRouting.SelectedItem as string != routeMode)
            {
                _updatingRouting = true;
                _cmbRouting.SelectedItem = routeMode;
                _updatingRouting = false;
            }

            bool fits = plan.GetProperty("fits").GetBoolean();
            long reqMb = plan.GetProperty("requiredTotalMb").GetInt64();
            long poolMb = plan.GetProperty("totalClusterMb").GetInt64();
            _lastPoolMb = poolMb;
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

            // External dirs label
            var linkedDirs = settingsEl.GetProperty("extraModelDirectories").EnumerateArray().Select(x => x.GetString()).Where(x => !string.IsNullOrEmpty(x)).ToList();
            var detectedDirs = root.GetProperty("detectedExternal").EnumerateArray().Select(x => x.GetString()).Where(x => !string.IsNullOrEmpty(x)).ToList();
            _lblExternalDirs.Text = $"Linked: {(linkedDirs.Count > 0 ? string.Join(", ", linkedDirs) : "none")}  |  Detected: {(detectedDirs.Count > 0 ? string.Join(", ", detectedDirs) : "none")}";

            // Workers ListView
            var workersArr = root.GetProperty("workers");
            int prevSel = _lvWorkers.SelectedIndices.Count > 0 ? _lvWorkers.SelectedIndices[0] : -1;
            _workerMeta.Clear();
            _lvWorkers.BeginUpdate();
            _lvWorkers.Items.Clear();
            foreach (var w in workersArr.EnumerateArray())
            {
                string wHost = w.GetProperty("primaryIp").GetString() ?? "";
                int wAgentPort = w.GetProperty("agentPort").GetInt32();
                _workerMeta.Add((wHost, wAgentPort));
                bool reach = w.GetProperty("rpcPortReachable").GetBoolean();
                var item = new ListViewItem(w.GetProperty("nodeName").GetString() ?? "");
                item.SubItems.Add($"{wHost}:{w.GetProperty("rpcPort").GetInt32()}");
                item.SubItems.Add(reach ? "RPC READY" : "IDLE AGENT");
                item.SubItems.Add($"{w.GetProperty("safeRpcMemoryMb").GetInt64()} MB");
                item.SubItems.Add(w.GetProperty("platformTag").GetString() ?? "");
                item.SubItems.Add($"{w.GetProperty("latencyMs").GetDouble()} ms");
                item.SubItems.Add(w.GetProperty("llamaVersion").GetString() ?? "");
                _lvWorkers.Items.Add(item);
            }
            if (prevSel >= 0 && prevSel < _lvWorkers.Items.Count) _lvWorkers.Items[prevSel].Selected = true;
            _lvWorkers.EndUpdate();

            // Per-file downloads queue + all downloaded files sync
            if (root.TryGetProperty("downloads", out var dlsArr))
            {
                int prevDlSel = _lvDownloads.SelectedIndices.Count > 0 ? _lvDownloads.SelectedIndices[0] : -1;
                int activeDls = 0;
                _lvDownloads.BeginUpdate();
                _lvDownloads.Items.Clear();
                foreach (var d in dlsArr.EnumerateArray())
                {
                    string st = d.GetProperty("status").GetString() ?? "";
                    if (st == "downloading" || st == "queued") activeDls++;
                    long doneB = d.GetProperty("bytesDone").GetInt64();
                    long totB = d.GetProperty("bytesTotal").GetInt64();
                    int pct = d.GetProperty("percent").GetInt32();
                    string errTxt = d.TryGetProperty("error", out var eEl) ? (eEl.GetString() ?? "") : "";
                    var item = new ListViewItem(d.GetProperty("name").GetString() ?? "");
                    item.SubItems.Add(d.GetProperty("category").GetString() ?? "");
                    item.SubItems.Add(st.ToUpperInvariant());
                    item.SubItems.Add($"{pct}%");
                    item.SubItems.Add(totB > 0 ? $"{doneB / 1048576.0:0.0} / {totB / 1048576.0:0.0} MB" : $"{doneB / 1048576.0:0.0} MB");
                    item.SubItems.Add(errTxt);
                    item.Tag = d.GetProperty("id").GetString() ?? "";
                    _lvDownloads.Items.Add(item);
                }
                if (prevDlSel >= 0 && prevDlSel < _lvDownloads.Items.Count) _lvDownloads.Items[prevDlSel].Selected = true;
                _lvDownloads.EndUpdate();
                _tabs.TabPages[5].Text = activeDls > 0 ? $"DOWNLOADS ({activeDls})" : "DOWNLOADS";
            }

            _lvDownloadedFiles.BeginUpdate();
            _lvDownloadedFiles.Items.Clear();
            if (depot.TryGetProperty("llamameshFiles", out var mfArr))
            {
                foreach (var f in mfArr.EnumerateArray())
                {
                    var item = new ListViewItem("LLAMAMESH");
                    item.SubItems.Add(f.GetProperty("name").GetString() ?? "");
                    item.SubItems.Add($"{f.GetProperty("sizeMb").GetDouble():0.1} MB");
                    _lvDownloadedFiles.Items.Add(item);
                }
            }
            if (depot.TryGetProperty("llamaCppFiles", out var lfArr))
            {
                foreach (var f in lfArr.EnumerateArray())
                {
                    var item = new ListViewItem("LLAMA.CPP");
                    item.SubItems.Add(f.GetProperty("name").GetString() ?? "");
                    item.SubItems.Add($"{f.GetProperty("sizeMb").GetDouble():0.1} MB");
                    _lvDownloadedFiles.Items.Add(item);
                }
            }
            foreach (var m in modelsArr.EnumerateArray())
            {
                var item = new ListViewItem("GGUF MODEL");
                item.SubItems.Add(m.GetProperty("fileName").GetString() ?? "");
                item.SubItems.Add($"{m.GetProperty("sizeGb").GetDouble():0.2} GB");
                _lvDownloadedFiles.Items.Add(item);
            }
            _lvDownloadedFiles.EndUpdate();

            // Logs sync
            var logsRaw = await _http.GetStringAsync(_apiBase + "/api/logs");
            using var ldoc = JsonDocument.Parse(logsRaw);
            var cLines = ldoc.RootElement.GetProperty("coordinator").EnumerateArray().Select(x => x.GetString() ?? "").TakeLast(120);
            var wLines = ldoc.RootElement.GetProperty("worker").EnumerateArray().Select(x => x.GetString() ?? "").TakeLast(120);
            var cJoined = string.Join(Environment.NewLine, cLines);
            var wJoined = string.Join(Environment.NewLine, wLines);
            if (_txtCoordLogs.Text != cJoined) _txtCoordLogs.Text = cJoined;
            if (_txtWorkerLogs.Text != wJoined) _txtWorkerLogs.Text = wJoined;
        }
        catch { }
    }

    private void AppendLog(string msg)
    {
        _txtClientLogs.AppendText($"[{DateTime.Now:HH:mm:ss}] {msg}{Environment.NewLine}");
    }
}
