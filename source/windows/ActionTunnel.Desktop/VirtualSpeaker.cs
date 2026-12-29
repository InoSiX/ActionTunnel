using System;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using Capture = ActionTunnel.Desktop.LoopbackAudio.Capture;
using IAudioClient = ActionTunnel.Desktop.LoopbackAudio.IAudioClient;
using IMMDevice = ActionTunnel.Desktop.LoopbackAudio.IMMDevice;
using IMMDeviceEnumerator = ActionTunnel.Desktop.LoopbackAudio.IMMDeviceEnumerator;
using MMDeviceEnumeratorCo = ActionTunnel.Desktop.LoopbackAudio.MMDeviceEnumeratorCo;
using PropertyKey = ActionTunnel.Desktop.LoopbackAudio.PropertyKey;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// The remote screen's sound when the PC's TV or speakers are off. Windows keeps such an
    /// HDMI output listed but plays nothing into it, so there is nothing to copy. With VB-CABLE
    /// (a virtual speaker) installed, it is made the default output while a viewer listens, and
    /// its sound is also played on the output that was the default before, so that someone at
    /// the PC still hears it. The old default comes back when the last viewer stops, or at the
    /// next start of the app if it ended without doing so. Without VB-CABLE nothing changes.
    /// </summary>
    internal static class VirtualSpeaker
    {
        const string Name = "CABLE Input";
        static readonly object gate = new object();
        static int users;
        static Thread forward;
        static volatile bool stopForward;

        static string StateFile => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnel", "virtual-speaker.txt");

        /// <summary>VB-CABLE is there, so <see cref="Acquire"/> would make it the default.</summary>
        public static bool Installed
        {
            get
            {
                IMMDeviceEnumerator en = null;
                try { en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo(); return Find(en) != null; }
                catch { return false; }
                finally { if (en != null) Marshal.ReleaseComObject(en); }
            }
        }

        public static void Acquire()
        {
            lock (gate)
            {
                if (users++ > 0) return;
                try { Engage(); } catch { try { Restore(); } catch { } }
            }
        }

        public static void Release()
        {
            lock (gate)
            {
                if (--users > 0) return;
                try { Restore(); } catch { }
            }
        }

        /// <summary>Puts the old default back after an app that ended while a viewer listened.</summary>
        public static void RestoreLeftover()
        {
            lock (gate)
            {
                if (users > 0) return;
                try { if (!OwnedElsewhere()) Restore(); } catch { }
            }
        }

        static void Engage()
        {
            if (OwnedElsewhere()) return; // another of our processes has switched already
            Restore();
            var en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
            try
            {
                var cable = Find(en);
                if (cable == null) return;
                var was = new[] { Default(en, 0), Default(en, 1), Default(en, 2) };
                if (was[1] == cable) return; // chosen by hand: leave it
                Directory.CreateDirectory(Path.GetDirectoryName(StateFile));
                File.WriteAllLines(StateFile, new[] { Process.GetCurrentProcess().Id.ToString(), cable, was[0], was[1], was[2] });
                for (int role = 0; role < 3; role++) SetDefault(cable, role);
                if (was[1] != "" && was[1] != cable)
                {
                    stopForward = false;
                    forward = new Thread(() => Forward(cable, was[1])) { IsBackground = true, Name = "rtc-sound-forward" };
                    forward.SetApartmentState(ApartmentState.MTA);
                    forward.Start();
                }
            }
            finally { Marshal.ReleaseComObject(en); }
        }

        static void Restore()
        {
            stopForward = true;
            try { forward?.Join(1000); } catch { }
            forward = null;
            if (!File.Exists(StateFile)) return;
            var s = File.ReadAllLines(StateFile);
            bool failed = false;
            if (s.Length >= 5)
            {
                var en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
                try
                {
                    // only where the virtual speaker is still the default: a choice made since stays
                    for (int role = 0; role < 3; role++)
                        if (s[2 + role] != "" && Default(en, role) == s[1] && SetDefault(s[2 + role], role) < 0) failed = true;
                }
                finally { Marshal.ReleaseComObject(en); }
            }
            if (!failed) File.Delete(StateFile); // else the old output is gone for now: try again next time
        }

        static bool OwnedElsewhere()
        {
            try
            {
                if (!File.Exists(StateFile)) return false;
                int pid = int.Parse(File.ReadAllLines(StateFile)[0]);
                var me = Process.GetCurrentProcess();
                return pid != me.Id && Process.GetProcessById(pid).ProcessName == me.ProcessName;
            }
            catch { return false; } // no such process any more
        }

        static string Default(IMMDeviceEnumerator en, int role)
        {
            if (en.GetDefaultAudioEndpoint(0 /* eRender */, role, out var d) != 0 || d == null) return "";
            d.GetId(out var id); Marshal.ReleaseComObject(d);
            return id;
        }

        static string Find(IMMDeviceEnumerator en)
        {
            if (en.EnumAudioEndpoints(0 /* eRender */, 1 /* active */, out var all) != 0) return null;
            try
            {
                all.GetCount(out var n);
                for (int i = 0; i < n; i++)
                {
                    if (all.Item(i, out var d) != 0) continue;
                    try
                    {
                        if (FriendlyName(d).StartsWith(Name, StringComparison.OrdinalIgnoreCase) && !FriendlyName(d).Contains("16ch"))
                        { d.GetId(out var id); return id; }
                    }
                    finally { Marshal.ReleaseComObject(d); }
                }
                return null;
            }
            finally { Marshal.ReleaseComObject(all); }
        }

        static string FriendlyName(IMMDevice d)
        {
            if (d.OpenPropertyStore(0 /* STGM_READ */, out var store) != 0) return "";
            try
            {
                var key = new PropertyKey { fmtid = new Guid("a45c254e-df1c-4efd-8020-67d146a850e0"), pid = 14 };
                if (store.GetValue(ref key, out var v) != 0) return "";
                try { return v.vt == 31 /* VT_LPWSTR */ ? Marshal.PtrToStringUni(v.p) ?? "" : ""; }
                finally { PropVariantClear(ref v); }
            }
            finally { Marshal.ReleaseComObject(store); }
        }

        static int SetDefault(string id, int role)
        {
            var p = (IPolicyConfig)new PolicyConfigCo();
            try { return p.SetDefaultEndpoint(id, role); }
            finally { Marshal.ReleaseComObject(p); }
        }

        /// <summary>Plays what the virtual speaker gets on the output that was the default.</summary>
        static void Forward(string from, string to)
        {
            while (!stopForward)
            {
                Capture cap = null; Player play = null;
                try
                {
                    cap = new Capture(from);
                    play = new Player(to);
                    while (!stopForward) { cap.Read(play.Write); Thread.Sleep(5); }
                }
                catch { for (int i = 0; i < 20 && !stopForward; i++) Thread.Sleep(50); } // off or gone: try again soon
                finally { play?.Dispose(); cap?.Dispose(); }
            }
        }

        /// <summary>48 kHz stereo floats on one output, in whatever format that output uses.</summary>
        sealed class Player : IDisposable
        {
            readonly IMMDeviceEnumerator en;
            readonly IMMDevice dev;
            readonly IAudioClient ac;
            readonly IAudioRenderClient rc;
            readonly uint size;

            public Player(string id)
            {
                en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
                Check(en.GetDevice(id, out dev));
                var iid = typeof(IAudioClient).GUID;
                Check(dev.Activate(ref iid, 23 /* CLSCTX_ALL */, IntPtr.Zero, out var o));
                ac = (IAudioClient)o;
                var fmt = Marshal.AllocHGlobal(18); // WAVEFORMATEX
                try
                {
                    Marshal.WriteInt16(fmt, 0, 3); // IEEE float
                    Marshal.WriteInt16(fmt, 2, 2);
                    Marshal.WriteInt32(fmt, 4, 48000);
                    Marshal.WriteInt32(fmt, 8, 48000 * 8);
                    Marshal.WriteInt16(fmt, 12, 8);
                    Marshal.WriteInt16(fmt, 14, 32);
                    Marshal.WriteInt16(fmt, 16, 0);
                    // AUTOCONVERTPCM | SRC_DEFAULT_QUALITY: Windows converts to the output's own format
                    Check(ac.Initialize(0 /* shared */, unchecked((int)0x88000000), 2_000_000 /* 200 ms */, 0, fmt, IntPtr.Zero));
                }
                finally { Marshal.FreeHGlobal(fmt); }
                Check(ac.GetBufferSize(out size));
                var riid = typeof(IAudioRenderClient).GUID;
                Check(ac.GetService(ref riid, out var r));
                rc = (IAudioRenderClient)r;
                Check(ac.Start());
            }

            public void Write(float[] pcm, int frames)
            {
                Check(ac.GetCurrentPadding(out var waiting));
                if (waiting > 48000 / 10) return; // more than 100 ms behind: skip, to stay in step
                int n = Math.Min(frames, (int)(size - waiting));
                if (n <= 0) return;
                Check(rc.GetBuffer((uint)n, out var data));
                Marshal.Copy(pcm, 0, data, n * 2);
                Check(rc.ReleaseBuffer((uint)n, 0));
            }

            public void Dispose()
            {
                try { ac?.Stop(); } catch { }
                foreach (var x in new object[] { rc, ac, dev, en }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { }
            }
        }

        static void Check(int hr) { if (hr < 0) Marshal.ThrowExceptionForHR(hr); }

        [DllImport("ole32.dll")] static extern int PropVariantClear(ref LoopbackAudio.PropVariant v);

        [ComImport, Guid("870af99c-171d-4f9e-af0d-e63df40c2bc9")]
        class PolicyConfigCo { }

        // Not documented by Microsoft, but the same since Windows 7 and what sound switchers use.
        // The methods before SetDefaultEndpoint are only there to keep its place.
        [ComImport, Guid("f8679f50-850a-41cf-9c72-430f290290c8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IPolicyConfig
        {
            void GetMixFormat(); void GetDeviceFormat(); void ResetDeviceFormat(); void SetDeviceFormat();
            void GetProcessingPeriod(); void SetProcessingPeriod(); void GetShareMode(); void SetShareMode();
            void GetPropertyValue(); void SetPropertyValue();
            [PreserveSig] int SetDefaultEndpoint([MarshalAs(UnmanagedType.LPWStr)] string id, int role);
        }

        [ComImport, Guid("F294ACFC-3146-4483-A7BF-ADDCA7C260E2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IAudioRenderClient
        {
            [PreserveSig] int GetBuffer(uint frames, out IntPtr data);
            [PreserveSig] int ReleaseBuffer(uint frames, int flags);
        }
    }
}
