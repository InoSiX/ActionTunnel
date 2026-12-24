using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using Microsoft.Web.WebView2.Core;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Video pop-outs that decode on the graphics card have a browser profile of their own, with
    /// its own localStorage, filled from the main window's each time one opens. What such a
    /// pop-out saves (the video codec, picture size, sound…) is handed back to the main window's
    /// storage here, or the next pop-out would overwrite it with the old value. Changes made while
    /// the main window has no page yet wait in a file. Used on the UI thread only.
    /// </summary>
    internal static class PopSettings
    {
        /// <summary>Runs in the hardware-decoding pop-out's pages: reports each saved setting.</summary>
        public const string Report =
            "(function(){var S=Storage.prototype,set=S.setItem,rem=S.removeItem;" +
            "function tell(t,k,v){try{if(t===window.localStorage&&/^at_/.test(k))window.chrome.webview.postMessage('win:ls:'+JSON.stringify([String(k),v]))}catch(e){}}" +
            "S.setItem=function(k,v){set.call(this,k,v);tell(this,k,String(v))};" +
            "S.removeItem=function(k){rem.call(this,k);tell(this,k,null)}})();";

        static readonly string file = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", "popout-settings.json");
        static readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = int.MaxValue };
        static Dictionary<string, string> waiting; // value null = removed

        static Dictionary<string, string> Waiting
        {
            get
            {
                if (waiting == null)
                {
                    try { waiting = json.Deserialize<Dictionary<string, string>>(File.ReadAllText(file)); } catch { }
                    if (waiting == null) waiting = new Dictionary<string, string>();
                }
                return waiting;
            }
        }

        static void Save()
        {
            try
            {
                if (Waiting.Count == 0) File.Delete(file);
                else { Directory.CreateDirectory(Path.GetDirectoryName(file)); File.WriteAllText(file, json.Serialize(Waiting)); }
            }
            catch { }
        }

        /// <summary>A "win:ls:[key, value]" message from a pop-out.</summary>
        public static async Task ChangedAsync(string pair, CoreWebView2 main)
        {
            try
            {
                var kv = json.Deserialize<string[]>(pair);
                if (kv == null || kv.Length != 2 || kv[0] == null) return;
                Waiting[kv[0]] = kv[1];
                Save();
            }
            catch { return; }
            await FlushAsync(main);
        }

        /// <summary>Writes what is waiting into the main window's storage, if its page is up.</summary>
        public static async Task FlushAsync(CoreWebView2 main)
        {
            try
            {
                if (Waiting.Count == 0 || !OnApp(main)) return;
                var sent = new Dictionary<string, string>(Waiting);
                if (await main.ExecuteScriptAsync(Apply(sent) + ";1") != "1") return;
                foreach (var p in sent) if (Waiting.TryGetValue(p.Key, out var v) && v == p.Value) Waiting.Remove(p.Key);
                Save();
            }
            catch { }
        }

        /// <summary>Script that puts what is still waiting over a pop-out's copy of the settings.</summary>
        public static string Overlay() => Apply(Waiting);

        public static bool OnApp(CoreWebView2 core) =>
            core != null && core.Source.StartsWith($"https://localhost:{Program.Port}/", StringComparison.OrdinalIgnoreCase);

        static string Apply(Dictionary<string, string> set) =>
            "(function(o){for(var k in o)o[k]===null?localStorage.removeItem(k):localStorage.setItem(k,o[k])})(" + json.Serialize(set.ToDictionary(p => p.Key, p => p.Value)) + ")";
    }
}
