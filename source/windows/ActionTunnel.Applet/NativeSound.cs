using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Threading;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// Plays the game's sound (48 kHz stereo, 16-bit) straight to the default speakers in Windows'
    /// shared mode, keeping only a few milliseconds waiting: a shorter way than a web page has.
    /// </summary>
    internal sealed class NativeSound : IDisposable
    {
        const int Frame = 4;          // bytes of one stereo sample pair
        const int PerMs = 48;         // sample pairs a millisecond
        const int Ahead = 20 * PerMs; // how much the device is kept filled with
        const int Most = 60 * PerMs;  // more than this waiting here is old: cut

        readonly Queue<byte[]> q = new Queue<byte[]>();
        int head, waiting; // bytes used of the first piece; sample pairs waiting
        readonly Thread th;
        volatile bool stopping;

        public NativeSound()
        {
            th = new Thread(Run) { IsBackground = true, Name = "game-sound", Priority = ThreadPriority.Highest };
            th.SetApartmentState(ApartmentState.MTA);
        }

        public void Start() => th.Start();
        public void Dispose() { stopping = true; try { th.Join(500); } catch { } }

        public void Add(byte[] pcm)
        {
            if (pcm.Length == 0 || pcm.Length % Frame != 0) return;
            lock (q)
            {
                q.Enqueue(pcm);
                waiting += pcm.Length / Frame;
                while (waiting > Most && q.Count > 1) Drop();
            }
        }

        void Drop()
        {
            var p = q.Dequeue();
            waiting -= (p.Length - head) / Frame;
            head = 0;
        }

        int Take(byte[] into, int pairs)
        {
            lock (q)
            {
                int at = 0, want = pairs * Frame;
                while (at < want && q.Count > 0)
                {
                    var p = q.Peek();
                    int n = Math.Min(p.Length - head, want - at);
                    Buffer.BlockCopy(p, head, into, at, n);
                    at += n; head += n; waiting -= n / Frame;
                    if (head == p.Length) { q.Dequeue(); head = 0; }
                }
                return at / Frame;
            }
        }

        void Run()
        {
            while (!stopping)
            {
                try { Play(); }
                catch { for (int i = 0; i < 20 && !stopping; i++) Thread.Sleep(50); } // no speakers, or they changed
            }
        }

        void Play()
        {
            var en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
            IMMDevice dev = null; IAudioClient ac = null; IAudioRenderClient rc = null;
            var fmt = Marshal.AllocCoTaskMem(18);
            using (var ready = new AutoResetEvent(false))
                try
                {
                    Check(en.GetDefaultAudioEndpoint(0 /* eRender */, 0 /* eConsole */, out dev));
                    var iid = typeof(IAudioClient).GUID;
                    Check(dev.Activate(ref iid, 23, IntPtr.Zero, out var o));
                    ac = (IAudioClient)o;
                    Marshal.WriteInt16(fmt, 0, 1); Marshal.WriteInt16(fmt, 2, 2);
                    Marshal.WriteInt32(fmt, 4, 48000); Marshal.WriteInt32(fmt, 8, 48000 * Frame);
                    Marshal.WriteInt16(fmt, 12, Frame); Marshal.WriteInt16(fmt, 14, 16); Marshal.WriteInt16(fmt, 16, 0);
                    // EVENTCALLBACK | AUTOCONVERTPCM | SRC_DEFAULT_QUALITY
                    Check(ac.Initialize(0, unchecked((int)0x88040000), 400_000 /* 40 ms */, 0, fmt, IntPtr.Zero));
                    Check(ac.SetEventHandle(ready.SafeWaitHandle.DangerousGetHandle()));
                    Check(ac.GetBufferSize(out var size));
                    var rid = typeof(IAudioRenderClient).GUID;
                    Check(ac.GetService(ref rid, out var r));
                    rc = (IAudioRenderClient)r;
                    var buf = new byte[size * Frame];
                    Check(ac.Start());
                    var id = DefaultId(en);
                    var looked = Environment.TickCount;
                    int low = int.MaxValue, seen = Environment.TickCount;
                    while (!stopping)
                    {
                        ready.WaitOne(20);
                        Check(ac.GetCurrentPadding(out var padding));
                        int room = Math.Min((int)size, Ahead) - (int)padding;
                        if (room > 0)
                        {
                            int got = Take(buf, room);
                            if (got > 0)
                            {
                                Check(rc.GetBuffer((uint)got, out var data));
                                Marshal.Copy(buf, 0, data, got * Frame);
                                Check(rc.ReleaseBuffer((uint)got, 0));
                            }
                        }
                        // what never came down in a second (a burst, two clocks drifting) is cut
                        lock (q)
                        {
                            low = Math.Min(low, waiting);
                            if (Environment.TickCount - seen >= 1000)
                            {
                                if (low > 10 * PerMs && q.Count > 1) Drop();
                                low = int.MaxValue; seen = Environment.TickCount;
                            }
                        }
                        if (Environment.TickCount - looked >= 2000)
                        {
                            looked = Environment.TickCount;
                            if (DefaultId(en) != id) break; // other speakers or headphones: follow them
                        }
                    }
                    ac.Stop();
                }
                finally
                {
                    Marshal.FreeCoTaskMem(fmt);
                    foreach (var x in new object[] { rc, ac, dev, en }) if (x != null) Marshal.ReleaseComObject(x);
                }
        }

        static string DefaultId(IMMDeviceEnumerator en)
        {
            if (en.GetDefaultAudioEndpoint(0, 0, out var d) != 0 || d == null) return "";
            d.GetId(out var id);
            Marshal.ReleaseComObject(d);
            return id;
        }

        static void Check(int hr) { if (hr < 0) Marshal.ThrowExceptionForHR(hr); }

        [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")]
        class MMDeviceEnumeratorCo { }

        [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IMMDeviceEnumerator
        {
            [PreserveSig] int EnumAudioEndpoints(int dataFlow, int stateMask, out IntPtr devices);
            [PreserveSig] int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice device);
        }

        [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IMMDevice
        {
            [PreserveSig] int Activate(ref Guid iid, int clsctx, IntPtr prm, [MarshalAs(UnmanagedType.IUnknown)] out object iface);
            [PreserveSig] int OpenPropertyStore(int access, out IntPtr store);
            [PreserveSig] int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
        }

        [ComImport, Guid("1CB9AD4C-DBFA-4c32-B178-C2F568A703B2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IAudioClient
        {
            [PreserveSig] int Initialize(int shareMode, int flags, long buffer, long period, IntPtr format, IntPtr session);
            [PreserveSig] int GetBufferSize(out uint frames);
            [PreserveSig] int GetStreamLatency(out long latency);
            [PreserveSig] int GetCurrentPadding(out uint frames);
            [PreserveSig] int IsFormatSupported(int shareMode, IntPtr format, out IntPtr closest);
            [PreserveSig] int GetMixFormat(out IntPtr format);
            [PreserveSig] int GetDevicePeriod(out long normal, out long minimum);
            [PreserveSig] int Start();
            [PreserveSig] int Stop();
            [PreserveSig] int Reset();
            [PreserveSig] int SetEventHandle(IntPtr handle);
            [PreserveSig] int GetService(ref Guid iid, [MarshalAs(UnmanagedType.IUnknown)] out object service);
        }

        [ComImport, Guid("F294ACFC-3146-4483-A7BF-ADDCA7C260E2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        interface IAudioRenderClient
        {
            [PreserveSig] int GetBuffer(uint frames, out IntPtr data);
            [PreserveSig] int ReleaseBuffer(uint frames, int flags);
        }
    }
}
