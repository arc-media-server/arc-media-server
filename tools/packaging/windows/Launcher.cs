using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Win32;

internal sealed class Launcher : ApplicationContext
{
    private const string Name = "Arc Media Server";
    private const string StartupKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
    private const string StartupValue = "ArcMediaServer";
    private const string Address = "http://127.0.0.1:8099";
    private static readonly string Data = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), Name);

    private readonly Process server;
    private readonly NotifyIcon tray;
    private readonly System.Windows.Forms.Timer monitor;
    private bool stopping;

    [STAThread]
    private static void Main()
    {
        bool started;
        using (var instance = new Mutex(true, @"Local\ArcMediaServerTray", out started))
        {
            if (!started)
            {
                OpenBrowser();
                return;
            }
            Application.EnableVisualStyles();
            try
            {
                using (var launcher = new Launcher())
                    Application.Run(launcher);
            }
            catch (Exception error)
            {
                ShowError("Arc could not start. " + error.Message);
            }
        }
    }

    private Launcher()
    {
        string installation = AppDomain.CurrentDomain.BaseDirectory;
        server = Process.Start(new ProcessStartInfo {
            FileName = Path.Combine(installation, "ams.exe"),
            Arguments = "-config none -data \"" + Data + "\" -stop-on-stdin-close",
            WorkingDirectory = installation,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardInput = true,
        });

        var open = new ToolStripMenuItem("Open Arc in browser", null, (sender, args) => OpenBrowser());
        var startup = new ToolStripMenuItem("Start Arc when I sign in");
        startup.Click += (sender, args) => SetStartup(startup);
        var quit = new ToolStripMenuItem("Quit Arc");
        quit.Click += (sender, args) => {
            stopping = true;
            open.Enabled = startup.Enabled = quit.Enabled = false;
            quit.Text = "Stopping Arc\u2026";
            server.StandardInput.Close();
        };
        var menu = new ContextMenuStrip();
        menu.Items.AddRange(new ToolStripItem[] { open, startup, new ToolStripSeparator(), quit });
        menu.Opening += (sender, args) => {
            using (var key = Registry.CurrentUser.OpenSubKey(StartupKey))
                startup.Checked = key != null && key.GetValue(StartupValue) != null;
        };
        tray = new NotifyIcon {
            Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath),
            Text = Name,
            ContextMenuStrip = menu,
            Visible = true,
        };
        tray.DoubleClick += (sender, args) => { if (!stopping) OpenBrowser(); };

        monitor = new System.Windows.Forms.Timer { Interval = 250 };
        monitor.Tick += (sender, args) => {
            if (!server.HasExited) return;
            monitor.Stop();
            tray.Visible = false;
            if (server.ExitCode != 0)
                ShowError("Arc stopped with exit code " + server.ExitCode +
                    ". Check the server logs in " + Path.Combine(Data, "logs") + ".");
            ExitThread();
        };
        monitor.Start();
    }

    private static void SetStartup(ToolStripMenuItem item)
    {
        try
        {
            using (var key = Registry.CurrentUser.CreateSubKey(StartupKey))
            {
                if (item.Checked)
                    key.DeleteValue(StartupValue, false);
                else
                    key.SetValue(StartupValue, "\"" + Application.ExecutablePath + "\"");
                item.Checked = !item.Checked;
            }
        }
        catch (Exception error)
        {
            ShowError("Windows could not update sign-in startup. " + error.Message);
        }
    }

    private static void OpenBrowser()
    {
        try
        {
            using (Process.Start(new ProcessStartInfo(Address) { UseShellExecute = true })) { }
        }
        catch (Exception error)
        {
            ShowError("Windows could not open Arc in your browser. " + error.Message);
        }
    }

    private static void ShowError(string message)
    {
        MessageBox.Show(message, Name, MessageBoxButtons.OK, MessageBoxIcon.Error);
    }

    protected override void Dispose(bool disposing)
    {
        if (disposing)
        {
            monitor.Dispose();
            tray.Visible = false;
            tray.ContextMenuStrip.Dispose();
            tray.Icon.Dispose();
            tray.Dispose();
            server.Dispose();
        }
        base.Dispose(disposing);
    }
}
