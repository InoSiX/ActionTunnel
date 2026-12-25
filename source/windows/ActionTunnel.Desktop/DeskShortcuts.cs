using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text.RegularExpressions;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Desktop icons for the account's shortcuts into remote screens. An icon runs this app with
    /// "--shortcut ID"; the settings stay in the account, so editing them never changes the icon.
    /// A copy that is already running is handed the ID through a file and an event.
    /// </summary>
    internal static class DeskShortcuts
    {
        public const string OpenEvent = @"Local\ActionTunnelDesktopOpen";
        static readonly Regex Id = new Regex("^[a-z0-9]{8,32}$");
        static readonly Regex IdArg = new Regex(@"--shortcut ([a-z0-9]{8,32})\b");

        [DllImport("user32.dll")] static extern bool AllowSetForegroundWindow(int processId);

        static string Inbox => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", "open");

        /// <summary>The ID after --shortcut, or null.</summary>
        public static string FromArgs(string[] args)
        {
            var i = Array.IndexOf(args, "--shortcut");
            return i >= 0 && i < args.Length - 1 && Id.IsMatch(args[i + 1]) ? args[i + 1] : null;
        }

        public static string Route(string id) => "shortcut/" + id;

        /// <summary>Called by a second copy of the app: leaves the ID for the one that is running.</summary>
        public static void Hand(string id)
        {
            Directory.CreateDirectory(Inbox);
            File.WriteAllText(Path.Combine(Inbox, Guid.NewGuid().ToString("N")), id);
            AllowSetForegroundWindow(-1); // the person just double-clicked: the window may come to the front
            using (var ev = new System.Threading.EventWaitHandle(false, System.Threading.EventResetMode.AutoReset, OpenEvent)) ev.Set();
        }

        /// <summary>The IDs handed over since the last call; anything older than a minute is dropped.</summary>
        public static List<string> Take()
        {
            var ids = new List<string>();
            try
            {
                if (!Directory.Exists(Inbox)) return ids;
                foreach (var f in Directory.GetFiles(Inbox))
                {
                    try
                    {
                        var fresh = DateTime.UtcNow - File.GetLastWriteTimeUtc(f) < TimeSpan.FromMinutes(1);
                        var id = File.ReadAllText(f).Trim();
                        File.Delete(f);
                        if (fresh && Id.IsMatch(id)) ids.Add(id);
                    }
                    catch { }
                }
            }
            catch { }
            return ids;
        }

        /// <summary>The monitor icon, written out of the app once so a desktop icon can point at it.</summary>
        public static string IconFile()
        {
            try
            {
                var path = Path.Combine(Path.GetDirectoryName(Inbox), "shortcut.ico");
                using (var s = typeof(DeskShortcuts).Assembly.GetManifestResourceStream("ActionTunnel.Desktop.shortcut.ico"))
                using (var m = new MemoryStream())
                {
                    s.CopyTo(m);
                    var bytes = m.ToArray();
                    if (!File.Exists(path) || !File.ReadAllBytes(path).SequenceEqual(bytes))
                    {
                        Directory.CreateDirectory(Path.GetDirectoryName(path));
                        File.WriteAllBytes(path, bytes);
                    }
                }
                return path + ",0";
            }
            catch { return Application.ExecutablePath + ",0"; }
        }

        /// <summary>Icons put on the desktop before get the current picture.</summary>
        public static void Refresh()
        {
            try
            {
                dynamic shell = Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
                List<KeyValuePair<string, string>> mine = Icons(shell);
                if (mine.Count == 0) return;
                string want = IconFile();
                foreach (var x in mine)
                {
                    try
                    {
                        var link = shell.CreateShortcut(x.Key);
                        string now = link.IconLocation;
                        if (!string.Equals(now, want, StringComparison.OrdinalIgnoreCase))
                        {
                            link.IconLocation = want;
                            link.Save();
                        }
                        TaskbarId.Link(x.Key, TaskbarId.For(x.Value));
                    }
                    catch { }
                }
            }
            catch { }
        }

        /// <summary>
        /// The Start menu entry, pins and desktop icons of the app itself get the app's taskbar ID,
        /// so its windows still go under them. The all-users Start menu is writable only by the installer.
        /// </summary>
        public static void StampAppLinks()
        {
            try
            {
                dynamic shell = Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
                Func<Environment.SpecialFolder, string> at = Environment.GetFolderPath;
                foreach (var dir in new[]
                {
                    at(Environment.SpecialFolder.CommonPrograms), at(Environment.SpecialFolder.Programs),
                    Path.Combine(at(Environment.SpecialFolder.ApplicationData), @"Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar"),
                    Desktop, at(Environment.SpecialFolder.CommonDesktopDirectory),
                })
                {
                    if (!Directory.Exists(dir)) continue;
                    foreach (var f in Directory.GetFiles(dir, "*.lnk"))
                    {
                        try
                        {
                            var link = shell.CreateShortcut(f);
                            string target = link.TargetPath, args = link.Arguments;
                            if (!string.Equals(target, Application.ExecutablePath, StringComparison.OrdinalIgnoreCase)) continue;
                            if (!IdArg.IsMatch(args ?? "")) TaskbarId.Link(f, TaskbarId.App);
                        }
                        catch { }
                    }
                }
            }
            catch { }
        }

        static string Desktop => Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);

        /// <summary>This app's icons on the desktop: file path and shortcut ID.</summary>
        static List<KeyValuePair<string, string>> Icons(dynamic shell)
        {
            var found = new List<KeyValuePair<string, string>>();
            foreach (var f in Directory.GetFiles(Desktop, "*.lnk"))
            {
                try
                {
                    var link = shell.CreateShortcut(f);
                    string target = link.TargetPath, args = link.Arguments;
                    if (!string.Equals(Path.GetFileName(target), Path.GetFileName(Application.ExecutablePath), StringComparison.OrdinalIgnoreCase)) continue;
                    var m = IdArg.Match(args ?? "");
                    if (m.Success) found.Add(new KeyValuePair<string, string>(f, m.Groups[1].Value));
                }
                catch { }
            }
            return found;
        }

        static string FreeName(string name)
        {
            var clean = new string((name ?? "").Where(c => !Path.GetInvalidFileNameChars().Contains(c)).ToArray()).Trim().TrimEnd('.');
            if (clean == "") clean = "Action Tunnel screen";
            var path = Path.Combine(Desktop, clean + ".lnk");
            for (int i = 2; File.Exists(path); i++) path = Path.Combine(Desktop, clean + " (" + i + ").lnk");
            return path;
        }

        static string Arguments(string id) => "--shortcut " + id + (Program.Port == 47110 ? "" : " --port " + Program.Port);

        /// <summary>What a pinned taskbar button of this shortcut's window runs.</summary>
        public static string Command(string id) => "\"" + Application.ExecutablePath + "\" " + Arguments(id);

        /// <summary>The monitor picture, for the shortcut's window.</summary>
        public static System.Drawing.Icon WindowIcon()
        {
            using (var s = typeof(DeskShortcuts).Assembly.GetManifestResourceStream("ActionTunnel.Desktop.shortcut.ico"))
                return s != null ? new System.Drawing.Icon(s) : null;
        }

        /// <summary>
        /// The page's request: add, remove, rename or list. Returns the IDs that have an icon
        /// on this desktop afterwards.
        /// </summary>
        public static List<string> Do(string action, string id, string name)
        {
            dynamic shell = Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
            List<KeyValuePair<string, string>> mine = Icons(shell);
            if (action != "list")
            {
                if (!Id.IsMatch(id ?? "")) throw new ArgumentException("unknown shortcut");
                var had = mine.Where(x => x.Value == id).Select(x => x.Key).ToList();
                if (action == "remove") had.ForEach(File.Delete);
                else if (action == "add" && had.Count == 0)
                {
                    var link = shell.CreateShortcut(FreeName(name));
                    link.TargetPath = Application.ExecutablePath;
                    link.Arguments = Arguments(id);
                    link.WorkingDirectory = Path.GetDirectoryName(Application.ExecutablePath);
                    link.IconLocation = IconFile();
                    link.Description = "Open this screen in Action Tunnel";
                    link.Save();
                    string made = link.FullName;
                    TaskbarId.Link(made, TaskbarId.For(id));
                }
                else if (action == "rename" && had.Count > 0)
                {
                    var now = FreeName(name);
                    var wanted = Path.GetFileNameWithoutExtension(now);
                    var old = Path.GetFileNameWithoutExtension(had[0]);
                    // unchanged, or only the "(2)" it was given for being second
                    if (!string.Equals(Regex.Replace(wanted, @" \(\d+\)$", ""), Regex.Replace(old, @" \(\d+\)$", ""), StringComparison.Ordinal)) File.Move(had[0], now);
                }
                mine = Icons(shell);
            }
            return mine.Select(x => x.Value).Distinct().ToList();
        }
    }
}
