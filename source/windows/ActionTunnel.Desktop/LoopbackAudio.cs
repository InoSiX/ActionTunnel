using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Linq;
using System.Runtime.CompilerServices;
using System.Runtime.InteropServices;
using System.Threading;
using Concentus;
using Concentus.Enums;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// 1.0.2: the PC's sound for the remote screen. What the PC plays on its default speakers
    /// (WASAPI loopback, so nothing is added to the PC and its own sound keeps playing) is
    /// turned into 48 kHz stereo, cut into 20 ms pieces and encoded as Opus (Concentus, in
    /// managed code, so no ffmpeg is needed). Each piece goes to <see cref="onFrame"/>, which
    /// sends it to the service for the WebRTC audio track. While nothing plays, Windows hands
    /// over no sound at all; silent pieces then keep the track's clock running.
    /// </summary>
    internal sealed class LoopbackAudio : IDisposable
    {
        const int Rate = 48000;
        /// <summary>Length of one piece in milliseconds: 20, or 10 where delay matters (Play Together).</summary>
        public int FrameMs = 20;
        readonly Action<byte[]> onFrame;
        readonly Thread th;
        volatile bool stopping;
        public string Error { get; private set; } = "";
        public int Bitrate = 128000;
        /// <summary>A process whose sound, with its children's, is left out; 0 for none. For the app's own
        /// sound this is its WebView2 browser process (<see cref="AppSoundProcess"/>), not the app: the
        /// sound plays in a grandchild of the app, and leaving out the app's tree does not reach it.</summary>
        public int LeaveOutApp;
        /// <summary>Only this process tree's sound (a shared window's program); 0 for the PC's sound.</summary>
        public int OnlyProcess;
        /// <summary>With <see cref="OnlyProcess"/> or <see cref="LeaveOutApp"/>: silence, not the PC's sound, when it cannot be captured.</summary>
        public bool Strict;
        /// <summary>Nothing is captured: the track carries silence.</summary>
        public bool Silent;
        /// <summary>Program names (no ".exe") never heard with the PC's sound: Play Together's Exclude Audio List.
        /// Windows can leave out only one process tree, so while one of these has sound open, every other
        /// program's sound is captured on its own and mixed here (<see cref="MixCapture"/>).</summary>
        public string[] LeaveOut;
        /// <summary>Leave the default speakers as they are (no VB-CABLE switch): the user is at this PC.</summary>
        public bool KeepSpeakers;
        /// <summary>A game: Opus without its look-ahead (4 ms sooner), this thread ahead of ordinary ones, and the
        /// speakers' own sound while the app to leave out is silent (<see cref="SpeakerWatch"/>).</summary>
        public bool LowDelay;
        /// <summary>With <see cref="LowDelay"/>: the ordinary Opus mode all the same (a remote screen: quality before 4 ms).</summary>
        public bool FullOpus;
        /// <summary>With <see cref="LowDelay"/>: never the speakers' own sound (VB-CABLE's volume may not be in it, so it cannot be taken out).</summary>
        public bool NoQuick;

        /// <summary>The Action Tunnel app of this session: this process, or for the service's capture process the tray app.</summary>
        public static int AppProcess(bool agent)
        {
            var me = Process.GetCurrentProcess();
            if (agent)
                foreach (var p in Process.GetProcessesByName(me.ProcessName))
                    try { if (p.Id != me.Id && p.SessionId == me.SessionId) return p.Id; }
                    catch { }
            return me.Id;
        }

        /// <summary>The process to leave out so the app's pages (and the voice chat in them) are not
        /// heard: the main WebView2 browser process started by that app, or the app where none is found.
        /// Video pop-outs with hardware decoding have a browser process of their own, which stays in:
        /// Windows can leave out only one process tree.</summary>
        public static int AppSoundProcess(int app)
        {
            try
            {
                var q = "SELECT ProcessId, CommandLine FROM Win32_Process WHERE Name='msedgewebview2.exe' AND ParentProcessId=" + app;
                using (var s = new System.Management.ManagementObjectSearcher(q))
                    foreach (System.Management.ManagementObject o in s.Get())
                        if ((o["CommandLine"] as string ?? "").IndexOf(@"\ActionTunnel\WebView2\", StringComparison.OrdinalIgnoreCase) >= 0)
                            return Convert.ToInt32(o["ProcessId"]);
            }
            catch { }
            return app;
        }

        public LoopbackAudio(Action<byte[]> onFrame)
        {
            this.onFrame = onFrame;
            th = new Thread(Run) { IsBackground = true, Name = "rtc-sound" };
            th.SetApartmentState(ApartmentState.MTA);
        }

        public void Start() => th.Start();
        public void Dispose() { stopping = true; try { th.Join(1500); } catch { } }

        [DllImport("avrt.dll", CharSet = CharSet.Unicode)] static extern IntPtr AvSetMmThreadCharacteristics(string task, ref int index);

        void Run()
        {
            if (LowDelay)
            {
                int task = 0;
                try { th.Priority = ThreadPriority.Highest; AvSetMmThreadCharacteristics("Pro Audio", ref task); } catch { } // on time also while a game keeps the PC busy
            }
            // Keep Concentus types out of this method so a missing/mismatched DLL or JIT failure
            // is caught here instead of terminating ActionTunnel.Desktop.exe on this background thread.
            // with VB-CABLE installed, the sound goes through it so a TV that is off still gives sound
            if (!KeepSpeakers) VirtualSpeaker.Acquire();
            try { RunLoop(); }
            catch (Exception e) { Error = "Opus: " + e.Message; }
            finally { if (!KeepSpeakers) VirtualSpeaker.Release(); }
        }

        [MethodImpl(MethodImplOptions.NoInlining)]
        void RunLoop()
        {
            IOpusEncoder enc;
            try
            {
                enc = OpusCodecFactory.CreateEncoder(Rate, 2, LowDelay && !FullOpus ? OpusApplication.OPUS_APPLICATION_RESTRICTED_LOWDELAY : OpusApplication.OPUS_APPLICATION_AUDIO);
                enc.Bitrate = Bitrate; enc.Complexity = 5; enc.SignalType = OpusSignal.OPUS_SIGNAL_MUSIC;
                if (!LowDelay || FullOpus) { enc.UseInbandFEC = true; enc.PacketLossPercent = 5; } // the low-delay mode has no such copies
            }
            catch (Exception e) { Error = "Opus: " + e.Message; return; }
            var ring = new float[Rate * 2]; int have = 0; // interleaved stereo, at most 1 s
            int Frame = Rate / 1000 * FrameMs; // samples a channel
            var pcm = new float[Frame * 2]; var outb = new byte[4000];
            var clock = Stopwatch.StartNew(); long made = 0; double lastData = -1;
            void Emit(bool silent)
            {
                if (silent) Array.Clear(pcm, 0, pcm.Length);
                else { Array.Copy(ring, 0, pcm, 0, pcm.Length); Array.Copy(ring, pcm.Length, ring, 0, have - pcm.Length); have -= pcm.Length; }
                int n;
                try { n = enc.Encode(pcm, Frame, outb, outb.Length); } catch { return; }
                if (n <= 0) return;
                var m = new byte[n]; Buffer.BlockCopy(outb, 0, m, 0, n);
                try { onFrame(m); } catch { }
                made++;
            }
            bool mayQuick = LowDelay && !NoQuick && LeaveOutApp != 0;
            var watch = (mayQuick || LeaveOut?.Length > 0) && OnlyProcess == 0 && !Silent ? new SpeakerWatch(LeaveOutApp, LeaveOut, mayQuick) : null;
            float gain = 1;
            using (watch) while (!stopping)
            {
                ICapture cap = null; bool quick = false, mixing = false;
                try
                {
                    // left out: everything the PC plays except that process tree (Windows 10 2004 or newer);
                    // where Windows cannot, the whole speaker sound as before
                    cap = null;
                    if (Silent)
                    {
                        while (!stopping)
                        {
                            long due = (long)(clock.Elapsed.TotalMilliseconds / FrameMs);
                            if (due - made > 1000 / FrameMs) made = due - 1;
                            while (made < due && !stopping) Emit(true);
                            Thread.Sleep(10);
                        }
                        break;
                    }
                    if (OnlyProcess != 0) try { cap = new Capture(OnlyProcess, true); } catch { if (Strict) throw; }
                    if (cap == null && watch?.Targets != null)
                        try { cap = new MixCapture(watch); mixing = true; }
                        catch { watch.NoMix(); } // Windows cannot capture single programs: as without the list
                    if (cap == null && watch != null && watch.Quiet)
                        try
                        {
                            var speakers = new Capture(); cap = speakers; quick = true; gain = watch.Gain;
                            if (speakers.SourceRate != Rate) { cap.Dispose(); cap = null; quick = false; watch.Never(); }
                        }
                        catch { cap = null; quick = false; watch.Never(); }
                    if (cap == null && LeaveOutApp != 0) try { cap = new Capture(LeaveOutApp); } catch { if (Strict) throw; }
                    if (cap == null) cap = new Capture();
                    Error = "";
                    while (!stopping)
                    {
                        cap.Read((buf, frames) =>
                        {
                            // keep at most 300 ms waiting: drop the oldest when the sender fell behind
                            const int most = Rate * 2 * 3 / 10;
                            int need = Math.Min(frames * 2, most);
                            if (have + need > most) { int drop = Math.Min(have, have + need - most); drop -= drop % 2; Array.Copy(ring, drop, ring, 0, have - drop); have -= drop; }
                            Array.Copy(buf, 0, ring, have, need);
                            if (quick) // this sound has the PC's volume in it: take that out again
                                for (int i = 0; i < need; i += 2) { gain += (watch.Gain - gain) * 0.002f; ring[have + i] *= gain; ring[have + i + 1] *= gain; }
                            have += need;
                        });
                        double now = clock.Elapsed.TotalMilliseconds;
                        if (have >= Frame * 2) lastData = now;
                        while (have >= Frame * 2 && !stopping) Emit(false);
                        // nothing playing: silence at the track's own pace (20 ms a piece)
                        long due = (long)(now / FrameMs);
                        if (have == 0 && (lastData < 0 || now - lastData > 100))
                        {
                            if (due - made > 1000 / FrameMs) made = due - 1; // after a long stop, do not burst
                            while (made < due && !stopping) Emit(true);
                        }
                        else if (made > due + 500 / FrameMs) made = due; // the PC's sound clock runs a little fast: let it
                        if (watch != null && (watch.Targets != null) != mixing) break; // a listed program opened or closed its sound
                        if (watch != null && !mixing && watch.Quiet != quick) break; // the app began to play, or has stopped
                        if (cap.DefaultChanged()) break; // other speakers or headphones were chosen: follow them
                        cap.Wait(10); // until Windows has more, not for a fixed time
                    }
                }
                catch (Exception e)
                {
                    Error = e.Message;
                    // the device went away (unplugged, changed) or there is none: try again soon,
                    // keeping the silence going meanwhile
                    for (int i = 0; i < 50 && !stopping; i++)
                    {
                        long due = (long)(clock.Elapsed.TotalMilliseconds / FrameMs);
                        if (due - made > 1000 / FrameMs) made = due - 1;
                        while (made < due) Emit(true);
                        Thread.Sleep(20);
                    }
                }
                finally { cap?.Dispose(); have = 0; }
            }
        }

        /// <summary>
        /// Watches who has sound open on this PC. <see cref="Quiet"/>: the speakers' own sound can be taken as it
        /// is. Windows hands over "everything except one program" about 35 ms later than what the speakers play
        /// (measured on Windows 10 22H2), so that way is only needed while the program to leave out has sound open
        /// on these speakers. The speakers' sound comes with the PC's volume in it, unless the hardware does the
        /// volume: <see cref="Gain"/> undoes that. <see cref="Targets"/>: while a program on the Exclude Audio List
        /// has sound open, the processes whose sound is to be captured one by one; else null.
        /// </summary>
        internal sealed class SpeakerWatch : IDisposable
        {
            readonly int app;
            readonly bool mayQuick;
            readonly HashSet<string> listed;
            readonly ManualResetEvent end = new ManualResetEvent(false);
            readonly ManualResetEventSlim first = new ManualResetEventSlim();
            volatile bool quiet, never, noMix; volatile float gain = 1; volatile int[] targets;
            public float Gain => gain;
            public bool Quiet => quiet && !never;
            public int[] Targets => noMix ? null : targets;
            public void Never() => never = true;
            public void NoMix() => noMix = true;

            public SpeakerWatch(int app, string[] leaveOut, bool mayQuick)
            {
                this.app = app; this.mayQuick = mayQuick;
                listed = new HashSet<string>(leaveOut ?? new string[0], StringComparer.OrdinalIgnoreCase);
                var t = new Thread(Run) { IsBackground = true, Name = "rtc-sound-watch" };
                t.SetApartmentState(ApartmentState.MTA); t.Start();
                first.Wait(500);
            }

            public void Dispose() => end.Set();

            void Run()
            {
                bool any = false; var since = Stopwatch.StartNew();
                do
                {
                    if (listed.Count > 0 && !noMix)
                        try { targets = FindTargets(); } catch { } // the last answer stays
                    if (mayQuick)
                    {
                        bool ok = false;
                        try { ok = Look(); } catch { }
                        if (!ok) { quiet = false; any = true; since.Restart(); }
                        else if (!any || since.ElapsedMilliseconds > 3000) quiet = true; // not back and forth between two words
                    }
                    first.Set();
                } while (!end.WaitOne(100));
                quiet = false;
            }

            /// <summary>The processes with sound open on one output (state 1: only those now playing).</summary>
            static bool Sessions(IMMDevice dev, List<int> pids, bool activeOnly)
            {
                object mo = null; IAudioSessionEnumerator all = null;
                try
                {
                    var iid = typeof(IAudioSessionManager2).GUID;
                    if (dev.Activate(ref iid, 23, IntPtr.Zero, out mo) != 0) return false;
                    if (((IAudioSessionManager2)mo).GetSessionEnumerator(out all) != 0 || all.GetCount(out int n) != 0) return false;
                    for (int i = 0; i < n; i++)
                    {
                        if (all.GetSession(i, out var o) != 0) continue;
                        try
                        {
                            var c = (IAudioSessionControl2)o;
                            if (c.GetState(out int state) != 0 || state == 2 /* expired */ || (activeOnly && state != 1)) continue;
                            c.GetProcessId(out uint pid);
                            if (pid > 4) pids.Add((int)pid);
                        }
                        finally { Marshal.ReleaseComObject(o); }
                    }
                    return true;
                }
                finally { foreach (var x in new object[] { all, mo }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { } }
            }

            /// <summary>Null while no listed program has sound open, on any output.</summary>
            int[] FindTargets()
            {
                var pids = new List<int>();
                IMMDeviceEnumerator en = null; IMMDeviceCollection devs = null;
                try
                {
                    en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
                    if (en.EnumAudioEndpoints(0 /* eRender */, 1 /* active */, out devs) != 0 || devs.GetCount(out int n) != 0) return null;
                    for (int i = 0; i < n; i++)
                    {
                        if (devs.Item(i, out var d) != 0) continue;
                        try { Sessions(d, pids, false); }
                        finally { Marshal.ReleaseComObject(d); }
                    }
                }
                finally { foreach (var x in new object[] { devs, en }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { } }

                var names = new Dictionary<int, string>();
                string Name(int pid)
                {
                    if (!names.TryGetValue(pid, out var s))
                    {
                        try { using (var p = Process.GetProcessById(pid)) s = p.ProcessName; } catch { s = ""; }
                        names[pid] = s;
                    }
                    return s;
                }
                // the program a sound process belongs to: Discord's and Teams' sound plays in helper processes
                int Root(int pid)
                {
                    for (int k = 0; k < 8; k++)
                    {
                        int up = Parent(pid);
                        if (up <= 4 || Name(up) == "" || !(Name(up).Equals(Name(pid), StringComparison.OrdinalIgnoreCase) || Name(pid).Equals("msedgewebview2", StringComparison.OrdinalIgnoreCase))) break;
                        pid = up;
                    }
                    return pid;
                }

                int me; using (var p = Process.GetCurrentProcess()) me = p.Id;
                var muted = new List<int>(); var wanted = new List<int>(); bool found = false;
                foreach (var pid in pids.Distinct())
                {
                    if (listed.Contains(Name(pid)) || listed.Contains(Name(Root(pid)))) { muted.Add(pid); found = true; }
                    // Action Tunnel's own sound: the voice chat, and this process playing VB-CABLE's sound on
                    else if (pid == me || (app != 0 && InTree(pid, app))) muted.Add(pid);
                    else wanted.Add(pid);
                }
                if (!found) return null;
                // a capture takes a process with its children: never one that would bring a left-out sound along
                bool Brings(int root) => muted.Any(m => InTree(m, root));
                var roots = new List<int>();
                foreach (var pid in wanted)
                {
                    int r = Root(pid);
                    if (Brings(r)) r = pid;
                    if (!Brings(r) && !roots.Contains(r)) roots.Add(r);
                }
                // and no sound twice
                return roots.Where(r => !roots.Any(o => o != r && InTree(r, o))).OrderBy(r => r).ToArray();
            }

            bool Look()
            {
                IMMDeviceEnumerator en = null; IMMDevice dev = null; object vo = null;
                try
                {
                    en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
                    if (en.GetDefaultAudioEndpoint(0, 1, out dev) != 0) return false;
                    var iid = typeof(IAudioEndpointVolume).GUID;
                    if (dev.Activate(ref iid, 23, IntPtr.Zero, out vo) != 0) return false;
                    var vol = (IAudioEndpointVolume)vo;
                    if (vol.QueryHardwareSupport(out var hw) != 0 || vol.GetMasterVolumeLevel(out var db) != 0 || vol.GetMute(out var mute) != 0) return false;
                    if (mute != 0) return false;
                    if ((hw & 1) != 0) db = 0;
                    if (db < -50) return false;
                    gain = (float)Math.Pow(10, -db / 20);
                    var pids = new List<int>();
                    if (!Sessions(dev, pids, true)) return false;
                    return !pids.Any(p => InTree(p, app));
                }
                finally { foreach (var x in new object[] { vo, dev, en }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { } }
            }

            [StructLayout(LayoutKind.Sequential)]
            struct BasicInfo { public IntPtr status, peb, affinity, priority, pid, parent; }
            [DllImport("ntdll.dll")] static extern int NtQueryInformationProcess(IntPtr p, int what, out BasicInfo info, int size, out int got);
            [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(int access, bool inherit, int pid);
            [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);

            /// <summary>The process that started this one; 0 where it cannot be told.</summary>
            static int Parent(int pid)
            {
                var h = OpenProcess(0x1000 /* QUERY_LIMITED_INFORMATION */, false, pid);
                if (h == IntPtr.Zero) return 0;
                try { return NtQueryInformationProcess(h, 0, out var b, Marshal.SizeOf<BasicInfo>(), out _) != 0 ? 0 : (int)b.parent; }
                finally { CloseHandle(h); }
            }

            /// <summary>The process is <paramref name="root"/>, or was started by it or by one of its children.</summary>
            static bool InTree(int pid, int root)
            {
                for (int k = 0; k < 8 && pid > 4; k++)
                {
                    if (pid == root) return true;
                    pid = Parent(pid);
                }
                return false;
            }
        }

        /// <summary>Each of <see cref="SpeakerWatch.Targets"/> captured on its own (process loopback) and added together.</summary>
        sealed class MixCapture : ICapture
        {
            sealed class Source
            {
                public Capture Cap;
                public float[] Q = new float[Rate]; // half a second of stereo
                public int Have;
                public long At = -1000;
            }
            readonly SpeakerWatch watch;
            readonly Dictionary<int, Source> sources = new Dictionary<int, Source>();
            readonly Stopwatch clock = Stopwatch.StartNew();
            readonly float[] mix = new float[Rate / 10 * 2];
            int[] seen;

            public MixCapture(SpeakerWatch watch)
            {
                this.watch = watch;
                Follow();
                if (seen?.Length > 0 && sources.Count == 0) throw new Exception("single programs cannot be captured");
            }

            void Follow()
            {
                var now = watch.Targets;
                if (now == null || now == seen) return;
                seen = now;
                foreach (var gone in sources.Keys.Except(now).ToArray()) { sources[gone].Cap.Dispose(); sources.Remove(gone); }
                // one that cannot be captured is not heard; never the whole PC's sound instead
                foreach (var pid in now) if (!sources.ContainsKey(pid)) try { sources[pid] = new Source { Cap = new Capture(pid, true) }; } catch { }
            }

            public void Read(Action<float[], int> sink)
            {
                Follow();
                long now = clock.ElapsedMilliseconds;
                foreach (var s in sources.Values.ToArray())
                    try
                    {
                        s.Cap.Read((buf, frames) =>
                        {
                            int need = Math.Min(frames * 2, s.Q.Length);
                            if (s.Have + need > s.Q.Length) { int drop = Math.Min(s.Have, s.Have + need - s.Q.Length); Array.Copy(s.Q, drop, s.Q, 0, s.Have - drop); s.Have -= drop; }
                            Array.Copy(buf, 0, s.Q, s.Have, need); s.Have += need; s.At = now;
                        });
                    }
                    catch { s.Have = 0; } // its program closed: the watch drops it
                while (true)
                {
                    // as much as every program now playing has, but one that lags 30 ms does not hold the others
                    int all = int.MaxValue, most = 0;
                    foreach (var s in sources.Values) { most = Math.Max(most, s.Have); if (now - s.At < 50) all = Math.Min(all, s.Have); }
                    int n = all == int.MaxValue ? most : Math.Max(all, most - Rate * 2 * 3 / 100);
                    n = Math.Min(n, mix.Length) & ~1;
                    if (n <= 0) return;
                    Array.Clear(mix, 0, n);
                    foreach (var s in sources.Values)
                    {
                        int k = Math.Min(n, s.Have);
                        for (int i = 0; i < k; i++) mix[i] += s.Q[i];
                        Array.Copy(s.Q, k, s.Q, 0, s.Have - k); s.Have -= k;
                    }
                    for (int i = 0; i < n; i++) mix[i] = Math.Max(-1f, Math.Min(1f, mix[i]));
                    sink(mix, n / 2);
                }
            }

            public void Wait(int ms) => Thread.Sleep(3);
            public bool DefaultChanged() => false;
            public void Dispose() { foreach (var s in sources.Values) s.Cap.Dispose(); sources.Clear(); }
        }

        /// <summary>Where <see cref="RunLoop"/> takes the sound from.</summary>
        interface ICapture : IDisposable
        {
            void Read(Action<float[], int> sink);
            void Wait(int ms);
            bool DefaultChanged();
        }

        /// <summary>One opening of the default speakers (or the named output) in loopback, giving 48 kHz stereo floats.</summary>
        internal sealed class Capture : ICapture
        {
            readonly IMMDeviceEnumerator en;
            readonly IMMDevice dev;
            readonly IAudioClient ac;
            readonly IAudioCaptureClient cc;
            readonly string id;
            readonly int ch, rate;
            readonly bool isFloat; readonly int bits;
            double pos; // resampling position (in input frames)
            float lastL, lastR;
            readonly AutoResetEvent ready;
            public int SourceRate => rate;
            float[] outBuf = new float[Rate * 2];
            readonly Stopwatch since = Stopwatch.StartNew();

            /// <summary>Everything played except by this process and its children (process loopback).</summary>
            /// <summary>Or, with <paramref name="only"/>, the sound of that process tree alone.</summary>
            public Capture(int process, bool only = false)
            {
                ac = ActivateProcess(process, only);
                ch = 2; rate = Rate; bits = 32; isFloat = true;
                var fmt = Marshal.AllocCoTaskMem(18);
                try
                {
                    Marshal.WriteInt16(fmt, 0, 3); Marshal.WriteInt16(fmt, 2, 2);
                    Marshal.WriteInt32(fmt, 4, Rate); Marshal.WriteInt32(fmt, 8, Rate * 8);
                    Marshal.WriteInt16(fmt, 12, 8); Marshal.WriteInt16(fmt, 14, 32); Marshal.WriteInt16(fmt, 16, 0);
                    // LOOPBACK | EVENTCALLBACK | AUTOCONVERTPCM 
                    Check(ac.Initialize(0, unchecked((int)0x80060000), 2_000_000, 0, fmt, IntPtr.Zero));
                }
                finally { Marshal.FreeCoTaskMem(fmt); }
                ready = new AutoResetEvent(false);
                Check(ac.SetEventHandle(ready.SafeWaitHandle.DangerousGetHandle()));
                var ciid = typeof(IAudioCaptureClient).GUID;
                Check(ac.GetService(ref ciid, out var c2));
                cc = (IAudioCaptureClient)c2;
                Check(ac.Start());
            }

            static IAudioClient ActivateProcess(int pid, bool only)
            {
                // AUDIOCLIENT_ACTIVATION_PARAMS: process loopback, pid, leave that process tree out
                var prm = Marshal.AllocCoTaskMem(12);
                var pv = Marshal.AllocCoTaskMem(Marshal.SizeOf<PropVariant>());
                try
                {
                    Marshal.WriteInt32(prm, 0, 1); Marshal.WriteInt32(prm, 4, pid); Marshal.WriteInt32(prm, 8, only ? 0 : 1);
                    Marshal.StructureToPtr(new PropVariant { vt = 65 /* VT_BLOB */, p = (IntPtr)12, p2 = prm }, pv, false);
                    var iid = typeof(IAudioClient).GUID;
                    var done = new Activated();
                    ActivateAudioInterfaceAsync("VAD\\Process_Loopback", ref iid, pv, done, out var op);
                    if (!done.Set.Wait(3000)) throw new Exception("the sound capture did not start");
                    Check(op.GetActivateResult(out var hr, out var o));
                    Check(hr);
                    return (IAudioClient)o;
                }
                finally { Marshal.FreeCoTaskMem(prm); Marshal.FreeCoTaskMem(pv); }
            }

            public Capture(string device = null)
            {
                en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
                if (device == null) Check(en.GetDefaultAudioEndpoint(0 /* eRender */, 1 /* eMultimedia */, out dev));
                else Check(en.GetDevice(device, out dev));
                dev.GetId(out id);
                var iid = typeof(IAudioClient).GUID;
                Check(dev.Activate(ref iid, 23 /* CLSCTX_ALL */, IntPtr.Zero, out var o));
                ac = (IAudioClient)o;
                Check(ac.GetMixFormat(out var fmt));
                try
                {
                    ushort tag = (ushort)Marshal.ReadInt16(fmt, 0);
                    ch = Marshal.ReadInt16(fmt, 2);
                    rate = Marshal.ReadInt32(fmt, 4);
                    bits = Marshal.ReadInt16(fmt, 14);
                    isFloat = tag == 3;
                    if (tag == 0xFFFE)
                    {
                        var sub = new byte[16]; Marshal.Copy(fmt + 24, sub, 0, 16);
                        isFloat = new Guid(sub) == new Guid("00000003-0000-0010-8000-00aa00389b71");
                    }
                    if (ch < 1 || rate < 8000 || (!isFloat && bits != 16 && bits != 24 && bits != 32)) throw new Exception("the speakers' sound format is not supported");
                    int hr = ac.Initialize(0 /* shared */, 0x00060000 /* LOOPBACK | EVENTCALLBACK */, 2_000_000 /* 200 ms */, 0, fmt, IntPtr.Zero);
                    if (hr < 0)
                    {
                        var ex = Marshal.GetExceptionForHR(hr);
                        if (hr == unchecked((int)0x88890008))
                            throw new Exception($"unsupported speaker format ({(isFloat ? "float" : "pcm")} {bits}-bit, {ch} ch, {rate} Hz; 0x88890008)", ex);
                        throw ex;
                    }
                }
                finally { Marshal.FreeCoTaskMem(fmt); }
                ready = new AutoResetEvent(false); // where Windows does not signal it (before 10 1703), Wait ends by itself
                Check(ac.SetEventHandle(ready.SafeWaitHandle.DangerousGetHandle()));
                var ciid = typeof(IAudioCaptureClient).GUID;
                Check(ac.GetService(ref ciid, out var c2));
                cc = (IAudioCaptureClient)c2;
                Check(ac.Start());
            }

            public bool DefaultChanged()
            {
                if (en == null || since.ElapsedMilliseconds < 2000) return false; // process loopback has no device
                since.Restart();
                try
                {
                    if (en.GetDefaultAudioEndpoint(0, 1, out var d) != 0 || d == null) return false;
                    d.GetId(out var nid); Marshal.ReleaseComObject(d);
                    return nid != id;
                }
                catch { return false; }
            }

            /// <summary>Waits for the next packet: woken by Windows where it can be, else a short sleep.</summary>
            public void Wait(int ms)
            {
                if (ready != null) ready.WaitOne(ms); else Thread.Sleep(ms);
            }

            public void Read(Action<float[], int> sink)
            {
                while (true)
                {
                    Check(cc.GetNextPacketSize(out var next));
                    if (next == 0) return;
                    Check(cc.GetBuffer(out var data, out var frames, out var flags, out _, out _));
                    try
                    {
                        bool silent = (flags & 2) != 0; // AUDCLNT_BUFFERFLAGS_SILENT
                        int n = Resample(data, (int)frames, silent);
                        if (n > 0) sink(outBuf, n);
                    }
                    finally { cc.ReleaseBuffer(frames); }
                }
            }

            unsafe float Sample(IntPtr data, int frame, int c)
            {
                int i = frame * ch + c;
                if (isFloat) return ((float*)data)[i];
                switch (bits)
                {
                    case 16: return ((short*)data)[i] / 32768f;
                    case 24: { byte* p = (byte*)data + i * 3; int v = (p[0] << 8 | p[1] << 16 | p[2] << 24) >> 8; return v / 8388608f; }
                    default: return ((int*)data)[i] / 2147483648f;
                }
            }

            void Frame2(IntPtr data, int f, bool silent, out float l, out float r)
            {
                if (silent) { l = r = 0; return; }
                if (ch == 1) { l = r = Sample(data, f, 0); return; }
                l = Sample(data, f, 0); r = Sample(data, f, 1);
                if (ch >= 6) // 5.1/7.1 (FL FR C LFE BL BR [SL SR]) down to two
                {
                    float c = Sample(data, f, 2) * 0.707f, bl = Sample(data, f, 4) * 0.5f, br = Sample(data, f, 5) * 0.5f;
                    l = (l + c + bl) * 0.6f; r = (r + c + br) * 0.6f;
                }
            }

            /// <summary>The packet as 48 kHz stereo into outBuf; returns the frames there.</summary>
            int Resample(IntPtr data, int frames, bool silent)
            {
                int need = (int)((long)frames * Rate / rate) + 4;
                if (outBuf.Length < need * 2) outBuf = new float[need * 2];
                int o = 0;
                if (rate == Rate)
                {
                    for (int f = 0; f < frames; f++) { Frame2(data, f, silent, out var l, out var r); outBuf[o++] = l; outBuf[o++] = r; }
                    return frames;
                }
                // linear: between the last sample of the packet before and this one's
                double step = (double)rate / Rate;
                while (pos < frames)
                {
                    int i = (int)Math.Floor(pos); double t = pos - i;
                    float l0, r0, l1, r1;
                    if (i < 0) { l0 = lastL; r0 = lastR; Frame2(data, 0, silent, out l1, out r1); t = pos + 1; }
                    else { Frame2(data, i, silent, out l0, out r0); if (i + 1 < frames) Frame2(data, i + 1, silent, out l1, out r1); else { l1 = l0; r1 = r0; } }
                    outBuf[o++] = (float)(l0 + (l1 - l0) * t); outBuf[o++] = (float)(r0 + (r1 - r0) * t);
                    pos += step;
                    if (o + 2 > outBuf.Length) break;
                }
                if (frames > 0) Frame2(data, frames - 1, silent, out lastL, out lastR);
                pos -= frames;
                return o / 2;
            }

            static void Check(int hr) { if (hr < 0) Marshal.ThrowExceptionForHR(hr); }

            public void Dispose()
            {
                try { ac?.Stop(); } catch { }
                ready?.Dispose();
                foreach (var x in new object[] { cc, ac, dev, en }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { }
            }
        }

        // ---------- Core Audio (WASAPI) ----------

        [DllImport("Mmdevapi.dll", ExactSpelling = true, PreserveSig = false)]
        static extern void ActivateAudioInterfaceAsync([MarshalAs(UnmanagedType.LPWStr)] string path, ref Guid iid,
            IntPtr activationParams, IActivateDone handler, out IActivateOperation operation);

        [ComImport, Guid("72A22D78-CDE4-431D-B8CC-843A71199B6D"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IActivateOperation
        {
            [PreserveSig] int GetActivateResult(out int result, [MarshalAs(UnmanagedType.IUnknown)] out object iface);
        }

        [ComImport, Guid("41D949AB-9862-444A-80F6-C261334DA5EB"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IActivateDone { void ActivateCompleted(IActivateOperation operation); }

        [ComImport, Guid("94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAgileObject { }

        sealed class Activated : IActivateDone, IAgileObject
        {
            public readonly ManualResetEventSlim Set = new ManualResetEventSlim();
            public void ActivateCompleted(IActivateOperation operation) => Set.Set();
        }

        [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")]
        internal class MMDeviceEnumeratorCo { }

        [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IMMDeviceEnumerator
        {
            [PreserveSig] int EnumAudioEndpoints(int dataFlow, int stateMask, out IMMDeviceCollection devices);
            [PreserveSig] int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice device);
            [PreserveSig] int GetDevice([MarshalAs(UnmanagedType.LPWStr)] string id, out IMMDevice device);
        }

        [ComImport, Guid("0BD7A1BE-7A1A-44DB-8397-CC5392387B5E"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IMMDeviceCollection
        {
            [PreserveSig] int GetCount(out int count);
            [PreserveSig] int Item(int index, out IMMDevice device);
        }

        [StructLayout(LayoutKind.Sequential)]
        internal struct PropertyKey { public Guid fmtid; public int pid; }

        [StructLayout(LayoutKind.Sequential)]
        internal struct PropVariant { public ushort vt, r1, r2, r3; public IntPtr p, p2; }

        [ComImport, Guid("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IPropertyStore
        {
            [PreserveSig] int GetCount(out int count);
            [PreserveSig] int GetAt(int index, out PropertyKey key);
            [PreserveSig] int GetValue(ref PropertyKey key, out PropVariant value);
        }

        [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IMMDevice
        {
            [PreserveSig] int Activate(ref Guid iid, int clsCtx, IntPtr activationParams, [MarshalAs(UnmanagedType.IUnknown)] out object iface);
            [PreserveSig] int OpenPropertyStore(int access, out IPropertyStore store);
            [PreserveSig] int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
            [PreserveSig] int GetState(out int state);
        }

        [ComImport, Guid("1CB9AD4C-DBFA-4c32-B178-C2F568A703B2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioClient
        {
            [PreserveSig] int Initialize(int shareMode, int streamFlags, long bufferDuration, long periodicity, IntPtr format, IntPtr sessionGuid);
            [PreserveSig] int GetBufferSize(out uint frames);
            [PreserveSig] int GetStreamLatency(out long latency);
            [PreserveSig] int GetCurrentPadding(out uint padding);
            [PreserveSig] int IsFormatSupported(int shareMode, IntPtr format, out IntPtr closest);
            [PreserveSig] int GetMixFormat(out IntPtr format);
            [PreserveSig] int GetDevicePeriod(out long defaultPeriod, out long minimumPeriod);
            [PreserveSig] int Start();
            [PreserveSig] int Stop();
            [PreserveSig] int Reset();
            [PreserveSig] int SetEventHandle(IntPtr handle);
            [PreserveSig] int GetService(ref Guid iid, [MarshalAs(UnmanagedType.IUnknown)] out object service);
        }

        [ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioEndpointVolume
        {
            [PreserveSig] int RegisterControlChangeNotify(IntPtr n);
            [PreserveSig] int UnregisterControlChangeNotify(IntPtr n);
            [PreserveSig] int GetChannelCount(out int n);
            [PreserveSig] int SetMasterVolumeLevel(float db, IntPtr ctx);
            [PreserveSig] int SetMasterVolumeLevelScalar(float level, IntPtr ctx);
            [PreserveSig] int GetMasterVolumeLevel(out float db);
            [PreserveSig] int GetMasterVolumeLevelScalar(out float level);
            [PreserveSig] int SetChannelVolumeLevel(int ch, float db, IntPtr ctx);
            [PreserveSig] int SetChannelVolumeLevelScalar(int ch, float level, IntPtr ctx);
            [PreserveSig] int GetChannelVolumeLevel(int ch, out float db);
            [PreserveSig] int GetChannelVolumeLevelScalar(int ch, out float level);
            [PreserveSig] int SetMute(int mute, IntPtr ctx);
            [PreserveSig] int GetMute(out int mute);
            [PreserveSig] int GetVolumeStepInfo(out int step, out int steps);
            [PreserveSig] int VolumeStepUp(IntPtr ctx);
            [PreserveSig] int VolumeStepDown(IntPtr ctx);
            [PreserveSig] int QueryHardwareSupport(out int mask);
        }

        [ComImport, Guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioSessionManager2
        {
            [PreserveSig] int GetAudioSessionControl(IntPtr session, int flags, out IntPtr control);
            [PreserveSig] int GetSimpleAudioVolume(IntPtr session, int flags, out IntPtr volume);
            [PreserveSig] int GetSessionEnumerator(out IAudioSessionEnumerator all);
        }

        [ComImport, Guid("E2F5BB11-0570-40CA-ACDD-3AA01277DEE8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioSessionEnumerator
        {
            [PreserveSig] int GetCount(out int n);
            [PreserveSig] int GetSession(int i, [MarshalAs(UnmanagedType.IUnknown)] out object session);
        }

        [ComImport, Guid("BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioSessionControl2
        {
            [PreserveSig] int GetState(out int state);
            [PreserveSig] int GetDisplayName(out IntPtr s);
            [PreserveSig] int SetDisplayName(IntPtr s, IntPtr ctx);
            [PreserveSig] int GetIconPath(out IntPtr s);
            [PreserveSig] int SetIconPath(IntPtr s, IntPtr ctx);
            [PreserveSig] int GetGroupingParam(out Guid g);
            [PreserveSig] int SetGroupingParam(ref Guid g, IntPtr ctx);
            [PreserveSig] int RegisterAudioSessionNotification(IntPtr n);
            [PreserveSig] int UnregisterAudioSessionNotification(IntPtr n);
            [PreserveSig] int GetSessionIdentifier(out IntPtr s);
            [PreserveSig] int GetSessionInstanceIdentifier(out IntPtr s);
            [PreserveSig] int GetProcessId(out uint pid);
        }

        [ComImport, Guid("C8ADBD64-E71E-48a0-A4DE-185C395CD317"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        internal interface IAudioCaptureClient
        {
            [PreserveSig] int GetBuffer(out IntPtr data, out uint frames, out uint flags, out ulong devicePosition, out ulong qpcPosition);
            [PreserveSig] int ReleaseBuffer(uint frames);
            [PreserveSig] int GetNextPacketSize(out uint frames);
        }
    }
}
