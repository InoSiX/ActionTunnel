using System;
using System.Runtime.InteropServices;
using System.Threading;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// One opening of the speakers through WASAPI, fed with 48 kHz stereo floats. The modes differ in
    /// how much of Windows' sound path lies between a sample and the speakers:
    /// Plain: the ordinary shared path (10 ms steps, with the speakers' sound effects);
    /// Low: the shared path in its shortest steps (IAudioClient3, usually 3 ms);
    /// Raw: ordinary steps, without the speakers' sound effects; LowRaw: both;
    /// Exclusive: straight to the driver, and nothing else can play meanwhile; ExclusiveTimer is the same for
    /// drivers that never signal <see cref="Ready"/>: the caller looks at <see cref="Padding"/> instead.
    /// </summary>
    internal sealed class SoundOut : IDisposable
    {
        public enum Mode { Plain, Low, Raw, LowRaw, Exclusive, ExclusiveTimer }

        public const int Rate = 48000;
        public readonly Mode How;
        /// <summary>Samples a channel: the device's buffer, and the step in which Windows empties it.</summary>
        public int Size { get; private set; }
        public int Period { get; private set; }
        /// <summary>What was asked for and what the device takes, for the log.</summary>
        public string Format { get; private set; } = "";
        public long Written { get; private set; }
        public readonly AutoResetEvent Ready = new AutoResetEvent(false);

        IMMDeviceEnumerator en; IMMDevice dev; IAudioClient3 ac; IAudioRenderClient rc; IAudioClock clk; IAudioEndpointVolume vol;
        IntPtr fmt;
        int ch = 2, bits = 32; bool isFloat = true;
        ulong clockRate;
        bool softVolume, softMute; float gain = 1, target = 1;

        /// <summary>In exclusive mode: takes over the volume and mute set in Windows. To be called now and then.</summary>
        public void FollowVolume()
        {
            if (vol == null) return;
            float t = 1;
            if (softVolume) { Check(vol.GetMasterVolumeLevel(out var db)); t = (float)Math.Pow(10, Math.Min(0, db) / 20); }
            if (softMute) { Check(vol.GetMute(out var m)); if (m != 0) t = 0; }
            target = t;
        }

        public SoundOut(Mode how, string device = null)
        {
            How = how;
            try { Open(device); } catch { Dispose(); throw; }
        }

        void Open(string device)
        {
            en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
            if (device == null) Check(en.GetDefaultAudioEndpoint(0 /* eRender */, 0 /* eConsole */, out dev));
            else Check(en.GetDevice(device, out dev));
            Activate();
            if (How == Mode.Exclusive || How == Mode.ExclusiveTimer) OpenExclusive(How == Mode.Exclusive);
            else
            {
                bool low = How == Mode.Low || How == Mode.LowRaw, raw = How == Mode.Raw || How == Mode.LowRaw;
                if (raw)
                {
                    var p = new AudioClientProperties { size = 16, options = 1 /* RAW */ };
                    Check(ac.SetClientProperties(ref p));
                }
                Check(ac.GetMixFormat(out fmt)); // after SetClientProperties: it can depend on it
                if (low)
                {
                    ReadFormat();
                    if (Marshal.ReadInt32(fmt, 4) != Rate) throw new NotSupportedException("the speakers do not run at 48 kHz");
                    Check(ac.GetSharedModeEnginePeriod(fmt, out _, out _, out var min, out _));
                    Check(ac.InitializeSharedAudioStream(0x00040000 /* EVENTCALLBACK */, (int)min, fmt, IntPtr.Zero));
                    Period = (int)min;
                }
                else
                {
                    Marshal.FreeCoTaskMem(fmt); fmt = IntPtr.Zero;
                    fmt = Wave(3, 2, 32);
                    ReadFormat();
                    // EVENTCALLBACK | AUTOCONVERTPCM | SRC_DEFAULT_QUALITY
                    Check(ac.Initialize(0, unchecked((int)0x88040000), 400_000 /* 40 ms */, 0, fmt, IntPtr.Zero));
                    Check(ac.GetDevicePeriod(out var normal, out _));
                    Period = (int)(normal * Rate / 10_000_000);
                }
            }
            if (How != Mode.ExclusiveTimer) Check(ac.SetEventHandle(Ready.SafeWaitHandle.DangerousGetHandle()));
            Check(ac.GetBufferSize(out var size)); Size = (int)size;
            var id = typeof(IAudioRenderClient).GUID;
            Check(ac.GetService(ref id, out var r)); rc = (IAudioRenderClient)r;
            id = typeof(IAudioClock).GUID;
            Check(ac.GetService(ref id, out var c)); clk = (IAudioClock)c;
            Check(clk.GetFrequency(out clockRate));
            if (How == Mode.Exclusive || How == Mode.ExclusiveTimer)
            {
                // the volume keys only reach this kind of sound where the hardware does the volume
                id = typeof(IAudioEndpointVolume).GUID;
                Check(dev.Activate(ref id, 23, IntPtr.Zero, out var v)); vol = (IAudioEndpointVolume)v;
                Check(vol.QueryHardwareSupport(out var hw)); softVolume = (hw & 1) == 0; softMute = (hw & 2) == 0;
                FollowVolume(); gain = target;
            }
            Format = $"{ch} ch {bits}-bit {(isFloat ? "float" : "pcm")}, step {Period * 1000.0 / Rate:0.0} ms, buffer {Size * 1000.0 / Rate:0.0} ms";
        }

        void Activate()
        {
            var iid = typeof(IAudioClient3).GUID; // Windows 10 or newer
            Check(dev.Activate(ref iid, 23, IntPtr.Zero, out var o));
            ac = (IAudioClient3)o;
        }

        void OpenExclusive(bool signalled)
        {
            foreach (var b in new[] { 16, 24, 32 })
            {
                fmt = b == 16 ? Wave(1, 2, 16) : Wide(b);
                if (ac.IsFormatSupported(1, fmt, IntPtr.Zero) == 0) break;
                Marshal.FreeCoTaskMem(fmt); fmt = IntPtr.Zero;
            }
            if (fmt == IntPtr.Zero) throw new NotSupportedException("no 48 kHz stereo format in exclusive mode");
            ReadFormat();
            Check(ac.GetDevicePeriod(out _, out var min));
            int flags = signalled ? 0x00040000 /* EVENTCALLBACK */ : 0;
            long step = min; // the timer's way: a buffer of four steps, kept about two steps full
            if (!signalled) min *= 4;
            int hr = ac.Initialize(1, flags, min, signalled ? min : 0, fmt, IntPtr.Zero);
            if (hr == unchecked((int)0x88890019)) // the buffer has to be a whole number of the device's blocks
            {
                Check(ac.GetBufferSize(out var n));
                Marshal.ReleaseComObject(ac); ac = null; Activate();
                min = (long)(10_000_000.0 * n / Rate + 0.5);
                hr = ac.Initialize(1, flags, min, signalled ? min : 0, fmt, IntPtr.Zero);
            }
            Check(hr);
            Period = (int)((signalled ? min : step) * Rate / 10_000_000);
        }

        static IntPtr Wave(short tag, short channels, short bits)
        {
            var f = Marshal.AllocCoTaskMem(18);
            short block = (short)(channels * bits / 8);
            Marshal.WriteInt16(f, 0, tag); Marshal.WriteInt16(f, 2, channels);
            Marshal.WriteInt32(f, 4, Rate); Marshal.WriteInt32(f, 8, Rate * block);
            Marshal.WriteInt16(f, 12, block); Marshal.WriteInt16(f, 14, bits); Marshal.WriteInt16(f, 16, 0);
            return f;
        }

        /// <summary>32-bit containers holding <paramref name="valid"/> bits of integer sound.</summary>
        static IntPtr Wide(int valid)
        {
            var f = Marshal.AllocCoTaskMem(40);
            Marshal.WriteInt16(f, 0, unchecked((short)0xFFFE)); Marshal.WriteInt16(f, 2, 2);
            Marshal.WriteInt32(f, 4, Rate); Marshal.WriteInt32(f, 8, Rate * 8);
            Marshal.WriteInt16(f, 12, 8); Marshal.WriteInt16(f, 14, 32); Marshal.WriteInt16(f, 16, 22);
            Marshal.WriteInt16(f, 18, (short)valid); Marshal.WriteInt32(f, 20, 3);
            Marshal.Copy(new Guid("00000001-0000-0010-8000-00aa00389b71").ToByteArray(), 0, f + 24, 16);
            return f;
        }

        void ReadFormat()
        {
            int tag = (ushort)Marshal.ReadInt16(fmt, 0);
            ch = Marshal.ReadInt16(fmt, 2); bits = Marshal.ReadInt16(fmt, 14);
            isFloat = tag == 3 || (tag == 0xFFFE && Marshal.ReadInt32(fmt, 24) == 3);
            if (ch < 1 || !(isFloat ? bits == 32 : bits == 16 || bits == 32)) throw new NotSupportedException("the speakers' sound format is not supported");
        }

        public void Start() => Check(ac.Start());

        /// <summary>Samples a channel waiting in the device's buffer.</summary>
        public int Padding { get { Check(ac.GetCurrentPadding(out var p)); return (int)p; } }

        /// <summary>Milliseconds between now and when a sample written now would play, as Windows knows it.</summary>
        public double Delay()
        {
            Check(clk.GetPosition(out var pos, out _));
            return Math.Max(0, (Written - (double)pos * Rate / clockRate) * 1000 / Rate);
        }

        /// <summary>Hands over <paramref name="n"/> stereo pairs; there must be room for them.</summary>
        public unsafe void Write(float[] s, int n)
        {
            if (n <= 0) return;
            Check(rc.GetBuffer((uint)n, out var data));
            for (int i = 0; i < n; i++)
            {
                gain += (target - gain) * 0.002f; // no click when the volume changes
                for (int c = 0; c < ch; c++)
                {
                    float v = (ch == 1 ? (s[i * 2] + s[i * 2 + 1]) / 2 : c < 2 ? s[i * 2 + c] : 0) * gain;
                    v = v > 1 ? 1 : v < -1 ? -1 : v;
                    int k = i * ch + c;
                    if (isFloat) ((float*)data)[k] = v;
                    else if (bits == 16) ((short*)data)[k] = (short)(v * 32767);
                    else ((int*)data)[k] = (int)(v * 2147483000.0);
                }
            }
            Check(rc.ReleaseBuffer((uint)n, 0));
            Written += n;
        }

        /// <summary>The speakers sound goes to by default now; other than before means they changed.</summary>
        public static string DefaultId()
        {
            var en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
            try
            {
                if (en.GetDefaultAudioEndpoint(0, 0, out var d) != 0 || d == null) return "";
                d.GetId(out var id);
                Marshal.ReleaseComObject(d);
                return id;
            }
            finally { Marshal.ReleaseComObject(en); }
        }

        /// <summary>The speakers the browser calls <paramref name="name"/> (it can add the USB numbers behind it), or null.</summary>
        public static string FindId(string name)
        {
            if (string.IsNullOrEmpty(name)) return null;
            string best = null; int len = 0;
            var en = (IMMDeviceEnumerator)new MMDeviceEnumeratorCo();
            IMMDeviceCollection all = null;
            try
            {
                if (en.EnumAudioEndpoints(0, 1 /* active */, out all) != 0 || all.GetCount(out int n) != 0) return null;
                for (int i = 0; i < n; i++)
                {
                    if (all.Item(i, out var d) != 0) continue;
                    IPropertyStore ps = null;
                    try
                    {
                        if (d.OpenPropertyStore(0, out ps) != 0) continue;
                        var key = new PropertyKey { id = new Guid("a45c254e-df1c-4efd-8020-67d146a850e0"), pid = 14 }; // the friendly name
                        if (ps.GetValue(ref key, out var v) != 0) continue;
                        var s = v.type == 31 /* VT_LPWSTR */ ? Marshal.PtrToStringUni(v.p) ?? "" : "";
                        PropVariantClear(ref v);
                        if (s.Length > len && (name == s || name.StartsWith(s + " (", StringComparison.Ordinal))) { d.GetId(out best); len = s.Length; }
                    }
                    finally { if (ps != null) Marshal.ReleaseComObject(ps); Marshal.ReleaseComObject(d); }
                }
                return best;
            }
            finally { if (all != null) Marshal.ReleaseComObject(all); Marshal.ReleaseComObject(en); }
        }

        [DllImport("ole32.dll")] static extern int PropVariantClear(ref PropValue v);

        public void Dispose()
        {
            try { ac?.Stop(); } catch { }
            foreach (var x in new object[] { vol, clk, rc, ac, dev, en }) if (x != null) try { Marshal.ReleaseComObject(x); } catch { }
            vol = null; clk = null; rc = null; ac = null; dev = null; en = null;
            if (fmt != IntPtr.Zero) Marshal.FreeCoTaskMem(fmt);
            fmt = IntPtr.Zero;
            Ready.Dispose();
        }

        internal static void Check(int hr) { if (hr < 0) Marshal.ThrowExceptionForHR(hr); }
    }

    // ---------- Core Audio (WASAPI) ----------

    [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")]
    internal class MMDeviceEnumeratorCo { }

    [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IMMDeviceEnumerator
    {
        [PreserveSig] int EnumAudioEndpoints(int dataFlow, int stateMask, out IMMDeviceCollection devices);
        [PreserveSig] int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice device);
        [PreserveSig] int GetDevice([MarshalAs(UnmanagedType.LPWStr)] string id, out IMMDevice device);
    }

    [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IMMDevice
    {
        [PreserveSig] int Activate(ref Guid iid, int clsctx, IntPtr prm, [MarshalAs(UnmanagedType.IUnknown)] out object iface);
        [PreserveSig] int OpenPropertyStore(int access, out IPropertyStore store);
        [PreserveSig] int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
    }

    [ComImport, Guid("0BD7A1BE-7A1A-44DB-8397-CC5392387B5E"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IMMDeviceCollection
    {
        [PreserveSig] int GetCount(out int n);
        [PreserveSig] int Item(int i, out IMMDevice device);
    }

    [ComImport, Guid("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IPropertyStore
    {
        [PreserveSig] int GetCount(out int n);
        [PreserveSig] int GetAt(int i, IntPtr key);
        [PreserveSig] int GetValue(ref PropertyKey key, out PropValue value);
    }

    [StructLayout(LayoutKind.Sequential, Pack = 4)] internal struct PropertyKey { public Guid id; public int pid; }
    [StructLayout(LayoutKind.Sequential)] internal struct PropValue { public ushort type, r1, r2, r3; public IntPtr p, p2; }

    [StructLayout(LayoutKind.Sequential)]
    internal struct AudioClientProperties { public int size, offload, category, options; }

    /// <summary>IAudioClient, IAudioClient2 and IAudioClient3 in one: each only adds to the one before.</summary>
    [ComImport, Guid("7ED4EE07-8E67-4CD4-8C1A-2B7A5987AD42"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IAudioClient3
    {
        [PreserveSig] int Initialize(int shareMode, int flags, long buffer, long period, IntPtr format, IntPtr session);
        [PreserveSig] int GetBufferSize(out uint frames);
        [PreserveSig] int GetStreamLatency(out long latency);
        [PreserveSig] int GetCurrentPadding(out uint frames);
        [PreserveSig] int IsFormatSupported(int shareMode, IntPtr format, IntPtr closest);
        [PreserveSig] int GetMixFormat(out IntPtr format);
        [PreserveSig] int GetDevicePeriod(out long normal, out long minimum);
        [PreserveSig] int Start();
        [PreserveSig] int Stop();
        [PreserveSig] int Reset();
        [PreserveSig] int SetEventHandle(IntPtr handle);
        [PreserveSig] int GetService(ref Guid iid, [MarshalAs(UnmanagedType.IUnknown)] out object service);
        [PreserveSig] int IsOffloadCapable(int category, out int capable);
        [PreserveSig] int SetClientProperties(ref AudioClientProperties p);
        [PreserveSig] int GetBufferSizeLimits(IntPtr format, int eventDriven, out long min, out long max);
        [PreserveSig] int GetSharedModeEnginePeriod(IntPtr format, out uint normal, out uint step, out uint min, out uint max);
        [PreserveSig] int GetCurrentSharedModeEnginePeriod(out IntPtr format, out uint period);
        [PreserveSig] int InitializeSharedAudioStream(int flags, int period, IntPtr format, IntPtr session);
    }

    [ComImport, Guid("F294ACFC-3146-4483-A7BF-ADDCA7C260E2"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IAudioRenderClient
    {
        [PreserveSig] int GetBuffer(uint frames, out IntPtr data);
        [PreserveSig] int ReleaseBuffer(uint frames, int flags);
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
        [PreserveSig] int GetVolumeRange(out float min, out float max, out float step);
    }

    [ComImport, Guid("CD63314F-3FBA-4A1B-812C-EF96358728E7"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IAudioClock
    {
        [PreserveSig] int GetFrequency(out ulong frequency);
        [PreserveSig] int GetPosition(out ulong position, out ulong qpc);
        [PreserveSig] int GetCharacteristics(out int characteristics);
    }
}
