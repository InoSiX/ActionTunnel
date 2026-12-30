using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Each kind of pop-out has its own window icon and taskbar button, so they can be told apart.
    /// The pictures are drawn by source/tools/popicons/make.py; remote screens use shortcut.ico.
    /// </summary>
    internal static class PopIcons
    {
        // kind (the first part of a pop-out's route, "dsm", "web", or an addon's type) and what its taskbar button is called
        static readonly Dictionary<string, string> Names = new Dictionary<string, string>
        {
            { "screen", "Remote Desktop" }, { "chat", "Chat" }, { "voice", "Voice" }, { "watch", "Watch Together" },
            { "playhost", "Play Together" }, { "share", "Shared screen" }, { "phone", "Phone screen" }, { "shell", "Shell" },
            { "monitor", "Monitor" }, { "tile", "Monitor tile" }, { "addon", "Addon" }, { "dsm", "Web interface" },
            { "web", "Web page" }, { "sharepick", "Share settings" }, { "qbittorrent", "qBittorrent" },
            { "octoprint", "OctoPrint" }, { "asus", "ASUS router" }, { "pihole", "Pi-hole" },
            { "usbpad", "Controller" }, { "folder", "Files" }, { "xfer", "File transfer" }, { "transfers", "Transfers" },
            { "media", "Viewer" }, { "dupes", "Duplicate copies" }, { "usage", "Disk usage" }, { "site", "Offline website" },
            { "clip", "Clipboard" },
        };

        static readonly Dictionary<string, Icon> loaded = new Dictionary<string, Icon>();

        public static string Kind(string route)
        {
            var k = route.Split('/')[0];
            return k == "shortcut" ? "screen" : k == "rooms" ? "watch" : k;
        }

        /// <summary>The kind for an icon name a page asks for, or null. A Synology addon is its DSM.</summary>
        public static string Named(string name) => name == "synology" ? "dsm" : name != null && Names.ContainsKey(name) ? name : null;

        static Stream Open(string kind) => typeof(PopIcons).Assembly.GetManifestResourceStream(
            "ActionTunnel.Desktop." + (kind == "screen" ? "shortcut.ico" : "popicons." + kind + ".ico"));

        static Icon For(string kind)
        {
            if (loaded.TryGetValue(kind, out var icon)) return icon;
            using (var s = Open(kind)) icon = s != null ? new Icon(s) : TrayContext.AppIcon;
            return loaded[kind] = icon;
        }

        /// <summary>The icon written out of the app, for the taskbar button to point at.</summary>
        static string FileFor(string kind)
        {
            try
            {
                var path = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", "icons", kind + ".ico");
                using (var s = Open(kind))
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

        /// <summary>
        /// Gives a window its kind's icon and taskbar button. None of them is the main window's,
        /// so a click on the pinned Action Tunnel icon never lands on a pop-out: it goes to the
        /// main window, or starts the app again, which opens it.
        /// </summary>
        public static void Apply(Form form, string kind)
        {
            if (!Names.TryGetValue(kind, out var name)) name = "Action Tunnel";
            form.Icon = For(kind);
            TaskbarId.Window(form.Handle, TaskbarId.PopUps + "." + kind,
                "\"" + Application.ExecutablePath + "\"" + (Program.Port == 47110 ? "" : " --port " + Program.Port),
                name, FileFor(kind));
        }
    }
}
