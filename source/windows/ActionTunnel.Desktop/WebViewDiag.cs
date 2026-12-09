using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using Microsoft.Web.WebView2.Core;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// 0.8.8: a log of the app's browser (WebView2) for crashes and blue screens that happen while
    /// it starts, fails or closes: %LOCALAPPDATA%\ActionTunnel\webview2.log (and .old.log, 1 MB each).
    /// It records each window's browser being made and closed, every ProcessFailed (GPU, renderer,
    /// browser, utility processes, with exit code and failing module), the browser process ending,
    /// and each step of closing the app, with milliseconds, so the last lines before a blue screen
    /// say what the app was doing.
    /// </summary>
    internal static class WebViewDiag
    {
        static readonly object gate = new object();
        static readonly string dir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel");
        static readonly string path = Path.Combine(dir, "webview2.log");
        static readonly int pid = Process.GetCurrentProcess().Id;

        public static void Log(string text)
        {
            lock (gate)
            {
                try
                {
                    Directory.CreateDirectory(dir);
                    var fi = new FileInfo(path);
                    if (fi.Exists && fi.Length > 1 << 20)
                    {
                        var old = Path.Combine(dir, "webview2.old.log");
                        try { File.Delete(old); } catch { }
                        File.Move(path, old);
                    }
                    // written through at once: the next line may be the last before the machine stops
                    using (var f = new FileStream(path, FileMode.Append, FileAccess.Write, FileShare.ReadWrite, 4096, FileOptions.WriteThrough))
                    using (var w = new StreamWriter(f))
                        w.WriteLine($"{DateTime.Now:yyyy-MM-dd HH:mm:ss.fff} [{pid}] {text}");
                }
                catch { }
            }
        }

        static int browserPid;
        static readonly TaskCompletionSource<bool> browserGone = new TaskCompletionSource<bool>();

        /// <summary>Called once the shared environment exists.</summary>
        public static void Watch(CoreWebView2Environment env, string args)
        {
            Log($"environment ready: runtime {Safe(() => env.BrowserVersionString)}, args \"{args}\", user data {Safe(() => env.UserDataFolder)}");
            try
            {
                env.BrowserProcessExited += (s, e) =>
                {
                    Log($"browser process {e.BrowserProcessId} exited: {e.BrowserProcessExitKind}");
                    browserGone.TrySetResult(true);
                };
            }
            catch (Exception e) { Log("BrowserProcessExited not available: " + e.Message); }
        }

        /// <summary>Called for every window once its browser exists.</summary>
        public static void Attach(CoreWebView2 core, string window)
        {
            try { browserPid = (int)core.BrowserProcessId; } catch { }
            Log($"{window}: browser created (browser process {browserPid})");
            core.ProcessFailed += (s, e) =>
            {
                string frames = "";
                try { frames = string.Join(", ", (e.FrameInfosForFailedProcess ?? Enumerable.Empty<CoreWebView2FrameInfo>()).Select(f => f.Name + " " + f.Source)); } catch { }
                Log($"{window}: PROCESS FAILED kind={e.ProcessFailedKind} reason={Safe(() => e.Reason.ToString())} exit={Safe(() => e.ExitCode.ToString())}" +
                    $" process=\"{Safe(() => e.ProcessDescription)}\" module=\"{Safe(() => e.FailureSourceModulePath)}\" frames=[{frames}]");
            };
        }

        static string Safe(Func<string> f) { try { return f() ?? ""; } catch { return "?"; } }

        /// <summary>
        /// Waits until the app's browser process has ended (after every window's browser was closed),
        /// at most ms milliseconds, so the app never exits while its browser is still taking down
        /// the graphics card's queues.
        /// </summary>
        public static async Task WaitForBrowserExitAsync(int ms)
        {
            if (browserPid == 0) return;
            try { using (var p = Process.GetProcessById(browserPid)) if (p.HasExited) return; }
            catch { return; } // already gone
            var sw = Stopwatch.StartNew();
            var done = await Task.WhenAny(browserGone.Task, Task.Delay(ms));
            Log(done == browserGone.Task ? $"browser process ended after {sw.ElapsedMilliseconds} ms" : $"browser process still running after {ms} ms; exiting anyway");
        }
    }
}
