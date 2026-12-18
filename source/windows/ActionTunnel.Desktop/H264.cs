using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// H.264 for the remote screen (0.7.6), with the encoder built into Windows (Media
    /// Foundation's "H264 Encoder MFT", in every edition except N/KN without the Media Feature
    /// Pack). Frames go in as NV12 and come out as Annex B, which the service sends to the
    /// viewer as a WebRTC video track. Anything that fails here makes the caller fall back to
    /// JPEG frames, so the remote screen keeps working.
    /// </summary>
    internal sealed class H264Encoder : IVideoEncoder
    {
        public readonly int Width, Height;
        public int W => Width;
        public int H => Height;
        readonly int fps;
        IMFTransform mft;
        ICodecAPI codec;
        int outSize;
        bool providesSamples;
        long frameNo;
        int forceKey = 1;

        static bool started;
        static readonly object startLock = new object();

        public H264Encoder(int width, int height, int fps, int bitrate)
        {
            Width = width & ~1; Height = height & ~1; this.fps = Math.Max(1, fps);
            lock (startLock) { if (!started) { Check(MF.MFStartup(0x00020070, 0)); started = true; } } // MF_VERSION, MFSTARTUP_FULL
            var clsid = MF.CLSID_MSH264EncoderMFT; var iid = typeof(IMFTransform).GUID;
            Check(MF.CoCreateInstance(ref clsid, IntPtr.Zero, 1, ref iid, out var o)); // CLSCTX_INPROC_SERVER
            mft = (IMFTransform)o;
            codec = o as ICodecAPI;
            try
            {
                try
                {
                    mft.GetAttributes(out var at);
                    if (at != null)
                    {
                        try { at.SetUINT32(MF.MF_LOW_LATENCY, 1); }
                        finally { Marshal.ReleaseComObject(at); }
                    }
                }
                catch { }

                // the output first (the encoder lists its inputs only once it knows the output)
                IMFAttributes ot = null, it = null;
                try
                {
                    ot = NewType(MF.MFVideoFormat_H264, bitrate);
                    ot.SetUINT32(MF.MF_MT_MPEG2_PROFILE, 66); // baseline: what every browser decodes
                    Check(mft.SetOutputType(0, TypePtr(ot), 0));
                    it = NewType(MF.MFVideoFormat_NV12, 0);
                    Check(mft.SetInputType(0, TypePtr(it), 0));
                }
                finally
                {
                    if (it != null) Marshal.ReleaseComObject(it);
                    if (ot != null) Marshal.ReleaseComObject(ot);
                }

                if (codec != null)
                {
                    Set(MF.CODECAPI_AVLowLatencyMode, true);
                    Set(MF.CODECAPI_AVEncCommonQualityVsSpeed, 0u); // fastest / lowest latency
                    Set(MF.CODECAPI_AVEncCommonRateControlMode, 0u); // CBR: steady over slow links
                    Set(MF.CODECAPI_AVEncCommonMeanBitRate, (uint)bitrate);
                    Set(MF.CODECAPI_AVEncMPVGOPSize, (uint)(this.fps * 2)); // a key frame every 2 s at least
                }
                Check(mft.GetOutputStreamInfo(0, out var info));
                providesSamples = (info.dwFlags & 0x100) != 0; // MFT_OUTPUT_STREAM_PROVIDES_SAMPLES
                outSize = Math.Max((int)info.cbSize, Width * Height * 3 / 2);
                seqHeader = SequenceHeader();
                Check(mft.ProcessMessage(0x10000000, IntPtr.Zero)); // MFT_MESSAGE_NOTIFY_BEGIN_STREAMING
                Check(mft.ProcessMessage(0x10000003, IntPtr.Zero)); // MFT_MESSAGE_NOTIFY_START_OF_STREAM
            }
            catch
            {
                Dispose();
                throw;
            }
        }

        byte[] seqHeader = new byte[0], inband = new byte[0];

        /// <summary>SPS and PPS as the encoder announces them (Annex B), for key frames that come without them.</summary>
        byte[] SequenceHeader()
        {
            try
            {
                if (mft.GetOutputCurrentType(0, out var tp) < 0 || tp == IntPtr.Zero) return new byte[0];
                var a = (IMFAttributes)Marshal.GetObjectForIUnknown(tp); Marshal.Release(tp);
                try
                {
                    if (a.GetBlobSize(MF.MF_MT_MPEG_SEQUENCE_HEADER, out var n) < 0 || n <= 0) return new byte[0];
                    var b = new byte[n];
                    return a.GetBlob(MF.MF_MT_MPEG_SEQUENCE_HEADER, b, n, out var got) >= 0 ? b.AsSpanCopy(got) : new byte[0];
                }
                finally { Marshal.ReleaseComObject(a); }
            }
            catch { return new byte[0]; }
        }

        /// <summary>The types of the NAL units in an Annex B frame.</summary>
        static List<(int type, int start, int end)> Nals(byte[] f)
        {
            var at = new List<int>(); // where each start code begins
            for (int i = 0; i + 3 <= f.Length; i++)
                if (f[i] == 0 && f[i + 1] == 0 && f[i + 2] == 1) { at.Add(i > 0 && f[i - 1] == 0 ? i - 1 : i); i += 2; }
            var l = new List<(int, int, int)>();
            for (int k = 0; k < at.Count; k++)
            {
                int st = at[k], end = k + 1 < at.Count ? at[k + 1] : f.Length;
                int hdr = st + (f[st + 2] == 1 ? 3 : 4);
                if (hdr < end) l.Add((f[hdr] & 0x1F, st, end));
            }
            return l;
        }

        /// <summary>Key frames always carry SPS and PPS, so a viewer can start from any of them.</summary>
        byte[] WithHeaders(byte[] f)
        {
            var n = Nals(f);
            bool idr = n.Exists(x => x.type == 5), sps = n.Exists(x => x.type == 7);
            if (sps)
            {
                using (var ms = new MemoryStream()) { foreach (var x in n) if (x.type == 7 || x.type == 8) ms.Write(f, x.start, x.end - x.start); inband = ms.ToArray(); }
                return f;
            }
            if (!idr) return f;
            var h = inband.Length > 0 ? inband : seqHeader;
            if (h.Length == 0) return f;
            var o = new byte[h.Length + f.Length]; Buffer.BlockCopy(h, 0, o, 0, h.Length); Buffer.BlockCopy(f, 0, o, h.Length, f.Length); return o;
        }

        void Set(Guid api, object v) { try { var g = api; codec.SetValue(ref g, ref v); } catch { } }

        IMFAttributes NewType(Guid sub, int bitrate)
        {
            Check(MF.MFCreateMediaType(out var t));
            var a = (IMFAttributes)t;
            try
            {
                a.SetGUID(MF.MF_MT_MAJOR_TYPE, MF.MFMediaType_Video);
                a.SetGUID(MF.MF_MT_SUBTYPE, sub);
                a.SetUINT64(MF.MF_MT_FRAME_SIZE, ((ulong)(uint)Width << 32) | (uint)Height);
                a.SetUINT64(MF.MF_MT_FRAME_RATE, ((ulong)(uint)fps << 32) | 1u);
                a.SetUINT64(MF.MF_MT_PIXEL_ASPECT_RATIO, (1ul << 32) | 1u);
                a.SetUINT32(MF.MF_MT_INTERLACE_MODE, 2); // progressive
                if (bitrate > 0) a.SetUINT32(MF.MF_MT_AVG_BITRATE, bitrate);
                return a;
            }
            catch { Marshal.ReleaseComObject(a); throw; }
        }

        /// <summary>The object's pointer for the exact interface (IMFMediaType), as the encoder expects.</summary>
        static IntPtr TypePtr(object o)
        {
            var unk = Marshal.GetIUnknownForObject(o);
            try { var iid = MF.IID_IMFMediaType; Check(Marshal.QueryInterface(unk, ref iid, out var p)); Marshal.Release(p); return p; } // the object keeps it alive
            finally { Marshal.Release(unk); }
        }

        static IntPtr SamplePtr(object o)
        {
            var unk = Marshal.GetIUnknownForObject(o);
            try { var iid = MF.IID_IMFSample; Check(Marshal.QueryInterface(unk, ref iid, out var p)); Marshal.Release(p); return p; }
            finally { Marshal.Release(unk); }
        }

        static void Check(int hr) { if (hr < 0) Marshal.ThrowExceptionForHR(hr); }

        public void KeyFrame() { Interlocked.Exchange(ref forceKey, 1); }

        /// <summary>Encodes one picture (the size given at the start); returns the Annex B frames that came out.</summary>
        public List<byte[]> Encode(Bitmap bmp)
        {
            if (Interlocked.Exchange(ref forceKey, 0) != 0 && codec != null) { Set(MF.CODECAPI_AVEncVideoForceKeyFrame, 1u); }
            var outl = new List<byte[]>();
            int ySize = Width * Height, size = ySize * 3 / 2;
            Check(MF.MFCreateMemoryBuffer(size, out var buf));
            try
            {
                Check(buf.Lock(out var p, out _, out _));
                try { ToNV12(bmp, p, Width, Height); } finally { buf.Unlock(); }
                buf.SetCurrentLength(size);
                Check(MF.MFCreateSample(out var sample));
                try
                {
                    Check(sample.AddBuffer(buf));
                    long t = frameNo * 10_000_000L / fps, d = 10_000_000L / fps; frameNo++;
                    sample.SetSampleTime(t); sample.SetSampleDuration(d);
                    int hr = mft.ProcessInput(0, SamplePtr(sample), 0);
                    if (hr == unchecked((int)0xC00D36B5)) { Drain(outl); hr = mft.ProcessInput(0, SamplePtr(sample), 0); } // MF_E_NOTACCEPTING
                    Check(hr);
                }
                finally { Marshal.ReleaseComObject(sample); }
            }
            finally { Marshal.ReleaseComObject(buf); }
            Drain(outl);
            return outl;
        }

        void Drain(List<byte[]> outl)
        {
            for (int i = 0; i < 8; i++)
            {
                bool mftProvides = providesSamples;
                IMFSample s = null, got = null; IMFMediaBuffer b = null;
                var db = new MFT_OUTPUT_DATA_BUFFER[1];
                try
                {
                    if (!mftProvides)
                    {
                        Check(MF.MFCreateSample(out s));
                        Check(MF.MFCreateMemoryBuffer(outSize, out b));
                        Check(s.AddBuffer(b));
                    }
                    db[0].dwStreamID = 0; db[0].pSample = s != null ? SamplePtr(s) : IntPtr.Zero;
                    int hr = mft.ProcessOutput(0, 1, db, out _);
                    if (hr == unchecked((int)0xC00D6D72)) break; // MF_E_TRANSFORM_NEED_MORE_INPUT
                    if (hr == unchecked((int)0xC00D6D61)) // MF_E_TRANSFORM_STREAM_CHANGE: renegotiate output type and go on
                    {
                        Check(mft.GetOutputAvailableType(0, 0, out var nt));
                        if (nt == IntPtr.Zero) Marshal.ThrowExceptionForHR(unchecked((int)0x80004005));
                        try { Check(mft.SetOutputType(0, nt, 0)); }
                        finally { Marshal.Release(nt); }
                        Check(mft.GetOutputStreamInfo(0, out var info));
                        providesSamples = (info.dwFlags & 0x100) != 0;
                        outSize = Math.Max((int)info.cbSize, Width * Height * 3 / 2);
                        seqHeader = SequenceHeader();
                        inband = new byte[0];
                        continue;
                    }
                    Check(hr);
                    got = s;
                    if (mftProvides && db[0].pSample != IntPtr.Zero) got = (IMFSample)Marshal.GetObjectForIUnknown(db[0].pSample);
                    if (got != null)
                    {
                        Check(got.ConvertToContiguousBuffer(out var cb));
                        try
                        {
                            Check(cb.Lock(out var p, out _, out var len));
                            try { var a = new byte[len]; Marshal.Copy(p, a, 0, len); outl.Add(WithHeaders(a)); }
                            finally { cb.Unlock(); }
                        }
                        finally { Marshal.ReleaseComObject(cb); }
                    }
                }
                finally
                {
                    if (got != null && !ReferenceEquals(got, s)) Marshal.ReleaseComObject(got);
                    if (mftProvides && db[0].pSample != IntPtr.Zero) Marshal.Release(db[0].pSample);
                    if (db[0].pEvents != IntPtr.Zero) Marshal.Release(db[0].pEvents);
                    if (b != null) Marshal.ReleaseComObject(b);
                    if (s != null) Marshal.ReleaseComObject(s);
                }
            }
        }

        /// <summary>BGRA (32 bpp) to NV12: full-size Y, then U and V interleaved at half size (BT.601, limited range).</summary>
        internal static unsafe void ToNV12(Bitmap bmp, IntPtr dst, int w, int h)
        {
            var d = bmp.LockBits(new Rectangle(0, 0, w, h), ImageLockMode.ReadOnly, PixelFormat.Format32bppRgb);
            try
            {
                long scan0 = (long)d.Scan0, dst0 = (long)dst;
                int stride = d.Stride, pairs = (h + 1) >> 1;
                void DoPair(int pair)
                {
                    int y = pair << 1;
                    byte* Y = (byte*)dst0, UV = Y + (long)w * h;
                    byte* row = (byte*)scan0 + (long)y * stride;
                    byte* yr = Y + (long)y * w;
                    for (int x = 0; x < w; x++)
                    {
                        int b = row[x * 4], g = row[x * 4 + 1], r = row[x * 4 + 2];
                        yr[x] = (byte)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
                    }
                    int y2 = y + 1;
                    byte* row2 = y2 < h ? row + stride : row;
                    if (y2 < h)
                    {
                        byte* yr2 = Y + (long)y2 * w;
                        for (int x = 0; x < w; x++)
                        {
                            int b = row2[x * 4], g = row2[x * 4 + 1], r = row2[x * 4 + 2];
                            yr2[x] = (byte)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
                        }
                    }
                    byte* uvr = UV + (long)pair * w;
                    for (int x = 0; x < w; x += 2)
                    {
                        int b = (row[x * 4] + row[x * 4 + 4] + row2[x * 4] + row2[x * 4 + 4]) >> 2;
                        int g = (row[x * 4 + 1] + row[x * 4 + 5] + row2[x * 4 + 1] + row2[x * 4 + 5]) >> 2;
                        int r = (row[x * 4 + 2] + row[x * 4 + 6] + row2[x * 4 + 2] + row2[x * 4 + 6]) >> 2;
                        uvr[x] = (byte)(((-38 * r - 74 * g + 112 * b + 128) >> 8) + 128);
                        uvr[x + 1] = (byte)(((112 * r - 94 * g - 18 * b + 128) >> 8) + 128);
                    }
                }
                if ((long)w * h >= 300_000) Parallel.For(0, pairs, DoPair);
                else for (int pair = 0; pair < pairs; pair++) DoPair(pair);
            }
            finally { bmp.UnlockBits(d); }
        }

        /// <summary>BGRA (32 bpp) to I420 (yuv420p): full-size Y, then planar U, then planar V (BT.601, limited range).</summary>
        internal static unsafe void ToI420(Bitmap bmp, byte[] dst, int w, int h)
        {
            var d = bmp.LockBits(new Rectangle(0, 0, w, h), ImageLockMode.ReadOnly, PixelFormat.Format32bppRgb);
            try
            {
                fixed (byte* dstPtr = dst)
                {
                    long scan0 = (long)d.Scan0, dst0 = (long)dstPtr;
                    int stride = d.Stride, pairs = (h + 1) >> 1, cw = w >> 1;
                    long uOff = (long)w * h, vOff = uOff + (long)cw * ((h + 1) >> 1);
                    void DoPair(int pair)
                    {
                        int y = pair << 1;
                        byte* Y = (byte*)dst0, U = Y + uOff, V = Y + vOff;
                        byte* row = (byte*)scan0 + (long)y * stride;
                        byte* yr = Y + (long)y * w;
                        for (int x = 0; x < w; x++)
                        {
                            int b = row[x * 4], g = row[x * 4 + 1], r = row[x * 4 + 2];
                            yr[x] = (byte)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
                        }
                        int y2 = y + 1;
                        byte* row2 = y2 < h ? row + stride : row;
                        if (y2 < h)
                        {
                            byte* yr2 = Y + (long)y2 * w;
                            for (int x = 0; x < w; x++)
                            {
                                int b = row2[x * 4], g = row2[x * 4 + 1], r = row2[x * 4 + 2];
                                yr2[x] = (byte)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
                            }
                        }
                        byte* ur = U + (long)pair * cw, vr = V + (long)pair * cw;
                        for (int x = 0, cx = 0; x < w; x += 2, cx++)
                        {
                            int b = (row[x * 4] + row[x * 4 + 4] + row2[x * 4] + row2[x * 4 + 4]) >> 2;
                            int g = (row[x * 4 + 1] + row[x * 4 + 5] + row2[x * 4 + 1] + row2[x * 4 + 5]) >> 2;
                            int r = (row[x * 4 + 2] + row[x * 4 + 6] + row2[x * 4 + 2] + row2[x * 4 + 6]) >> 2;
                            ur[cx] = (byte)(((-38 * r - 74 * g + 112 * b + 128) >> 8) + 128);
                            vr[cx] = (byte)(((112 * r - 94 * g - 18 * b + 128) >> 8) + 128);
                        }
                    }
                    if ((long)w * h >= 300_000) Parallel.For(0, pairs, DoPair);
                    else for (int pair = 0; pair < pairs; pair++) DoPair(pair);
                }
            }
            finally { bmp.UnlockBits(d); }
        }

        public void Dispose()
        {
            try { mft?.ProcessMessage(0x10000001, IntPtr.Zero); } catch { } // MFT_MESSAGE_NOTIFY_END_STREAMING
            try { if (mft != null) Marshal.ReleaseComObject(mft); } catch { }
            mft = null; codec = null;
        }
    }

    static class ByteArrayExt { public static byte[] AsSpanCopy(this byte[] b, int n) { if (n >= b.Length) return b; var o = new byte[n]; Buffer.BlockCopy(b, 0, o, 0, n); return o; } }

    [StructLayout(LayoutKind.Sequential)]
    struct MFT_OUTPUT_STREAM_INFO { public uint dwFlags, cbSize, cbAlignment; }

    [StructLayout(LayoutKind.Sequential)]
    struct MFT_OUTPUT_DATA_BUFFER { public uint dwStreamID; public IntPtr pSample; public uint dwStatus; public IntPtr pEvents; }

    // Only the methods used are declared; _VtblGap keeps the slots of the others.
    [ComImport, Guid("2cd2d921-c447-44a7-a13c-4adabfc247e3"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMFAttributes
    {
        void _VtblGap1_11();
        [PreserveSig] int GetBlobSize([In, MarshalAs(UnmanagedType.LPStruct)] Guid key, out int size);
        // 0.8.2: a C array, not the SAFEARRAY .NET assumes for an array on a COM interface (that
        // read past the buffer and took the whole app down the first time a viewer asked for H.264)
        [PreserveSig] int GetBlob([In, MarshalAs(UnmanagedType.LPStruct)] Guid key, [Out, MarshalAs(UnmanagedType.LPArray, SizeParamIndex = 2)] byte[] buf, int size, out int got);
        void _VtblGap2_5();
        void SetUINT32([In, MarshalAs(UnmanagedType.LPStruct)] Guid key, int value);
        void SetUINT64([In, MarshalAs(UnmanagedType.LPStruct)] Guid key, ulong value);
        void _VtblGap3_1();
        void SetGUID([In, MarshalAs(UnmanagedType.LPStruct)] Guid key, [In, MarshalAs(UnmanagedType.LPStruct)] Guid value);
    }

    [ComImport, Guid("c40a00f2-b93a-4d80-ae8c-5a1c634f58e4"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMFSample
    {
        // IMFAttributes' 30 methods, spelled out: a gap of 30 (_VtblGap1_30) left AddBuffer calling one
        // of them (0.8.2: every H.264 frame failed with MF_E_ATTRIBUTENOTFOUND, so video never started)
        void _Attr01(); void _Attr02(); void _Attr03(); void _Attr04(); void _Attr05(); void _Attr06(); void _Attr07(); void _Attr08(); void _Attr09(); void _Attr10(); void _Attr11(); void _Attr12(); void _Attr13(); void _Attr14(); void _Attr15(); void _Attr16(); void _Attr17(); void _Attr18(); void _Attr19(); void _Attr20(); void _Attr21(); void _Attr22(); void _Attr23(); void _Attr24(); void _Attr25(); void _Attr26(); void _Attr27(); void _Attr28(); void _Attr29(); void _Attr30(); 
        void _VtblGap2_3();  // GetSampleFlags, SetSampleFlags, GetSampleTime
        void SetSampleTime(long t);
        void _VtblGap3_1();  // GetSampleDuration
        void SetSampleDuration(long d);
        void _VtblGap4_2();  // GetBufferCount, GetBufferByIndex
        [PreserveSig] int ConvertToContiguousBuffer(out IMFMediaBuffer buf);
        [PreserveSig] int AddBuffer(IMFMediaBuffer buf);
    }

    [ComImport, Guid("045FA593-8799-42b8-BC8D-8968C6453507"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMFMediaBuffer
    {
        [PreserveSig] int Lock(out IntPtr p, out int max, out int cur);
        [PreserveSig] int Unlock();
        [PreserveSig] int GetCurrentLength(out int len);
        [PreserveSig] int SetCurrentLength(int len);
    }

    [ComImport, Guid("bf94c121-5b05-4e6f-8000-ba598961414d"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IMFTransform
    {
        void _VtblGap1_4(); // GetStreamLimits, GetStreamCount, GetStreamIDs, GetInputStreamInfo
        [PreserveSig] int GetOutputStreamInfo(int id, out MFT_OUTPUT_STREAM_INFO info);
        void GetAttributes(out IMFAttributes a);
        void _VtblGap2_5(); // GetInputStreamAttributes, GetOutputStreamAttributes, DeleteInputStream, AddInputStreams, GetInputAvailableType
        [PreserveSig] int GetOutputAvailableType(int id, int index, out IntPtr type);
        [PreserveSig] int SetInputType(int id, IntPtr type, int flags);
        [PreserveSig] int SetOutputType(int id, IntPtr type, int flags);
        void _VtblGap3_1(); // GetInputCurrentType
        [PreserveSig] int GetOutputCurrentType(int id, out IntPtr type);
        void _VtblGap4_4(); // GetInputStatus, GetOutputStatus, SetOutputBounds, ProcessEvent
        [PreserveSig] int ProcessMessage(int msg, IntPtr param);
        [PreserveSig] int ProcessInput(int id, IntPtr sample, int flags);
        [PreserveSig] int ProcessOutput(int flags, int count, [In, Out, MarshalAs(UnmanagedType.LPArray, SizeParamIndex = 1)] MFT_OUTPUT_DATA_BUFFER[] bufs, out int status); // 0.8.2: a C array (as GetBlob)
    }

    [ComImport, Guid("901db4c7-31ce-41a2-85dc-8fa0bf41b8da"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface ICodecAPI
    {
        void _VtblGap1_6(); // IsSupported, IsModifiable, GetParameterRange, GetParameterValues, GetDefaultValue, GetValue
        void SetValue(ref Guid api, [In, MarshalAs(UnmanagedType.Struct)] ref object value);
    }

    static class MF
    {
        [DllImport("mfplat.dll")] public static extern int MFStartup(int version, int flags);
        [DllImport("mfplat.dll")] public static extern int MFCreateMediaType([MarshalAs(UnmanagedType.Interface)] out object type);
        [DllImport("mfplat.dll")] public static extern int MFCreateSample(out IMFSample sample);
        [DllImport("mfplat.dll")] public static extern int MFCreateMemoryBuffer(int max, out IMFMediaBuffer buf);
        [DllImport("ole32.dll")] public static extern int CoCreateInstance(ref Guid clsid, IntPtr outer, int ctx, ref Guid iid, [MarshalAs(UnmanagedType.Interface)] out object o);

        public static readonly Guid CLSID_MSH264EncoderMFT = new Guid("6CA50344-051A-4DED-9779-A43305165E35");
        public static readonly Guid IID_IMFMediaType = new Guid("44ae0fa8-ea31-4109-8d2e-4cae4997c555");
        public static readonly Guid IID_IMFSample = new Guid("c40a00f2-b93a-4d80-ae8c-5a1c634f58e4");
        public static readonly Guid MF_MT_MAJOR_TYPE = new Guid("48eba18e-f8c9-4687-bf11-0a74c9f96a8f");
        public static readonly Guid MF_MT_SUBTYPE = new Guid("f7e34c9a-42e8-4714-b74b-cb29d72c35e5");
        public static readonly Guid MFMediaType_Video = new Guid("73646976-0000-0010-8000-00AA00389B71");
        public static readonly Guid MFVideoFormat_H264 = new Guid("34363248-0000-0010-8000-00AA00389B71");
        public static readonly Guid MFVideoFormat_NV12 = new Guid("3231564E-0000-0010-8000-00AA00389B71");
        public static readonly Guid MF_MT_AVG_BITRATE = new Guid("20332624-fb0d-4d9e-bd0d-cbf6786c102e");
        public static readonly Guid MF_MT_FRAME_SIZE = new Guid("1652c33d-d6b2-4012-b834-72030849a37d");
        public static readonly Guid MF_MT_FRAME_RATE = new Guid("c459a2e8-3d2c-4e44-b132-fee5156c7bb0");
        public static readonly Guid MF_MT_PIXEL_ASPECT_RATIO = new Guid("c6376a1e-8d0a-4027-be45-6d9a0ad39bb6");
        public static readonly Guid MF_MT_INTERLACE_MODE = new Guid("e2724bb8-e676-4806-b4b2-a8d6efb44ccd");
        public static readonly Guid MF_MT_MPEG2_PROFILE = new Guid("ad76a80b-2d5c-4e0b-b375-64e520137036");
        public static readonly Guid MF_MT_MPEG_SEQUENCE_HEADER = new Guid("3c036de7-3ad0-4c9e-9216-ee6d6ac21cb3");
        public static readonly Guid MF_LOW_LATENCY = new Guid("9c27891a-ed7a-40e1-88e8-b22727a024ee");
        public static readonly Guid CODECAPI_AVLowLatencyMode = new Guid("9c27891a-ed7a-40e1-88e8-b22727a024ee");
        public static readonly Guid CODECAPI_AVEncCommonRateControlMode = new Guid("1c0608e9-370c-4710-8a58-cb6181c42423");
        public static readonly Guid CODECAPI_AVEncCommonQualityVsSpeed = new Guid("98332df8-03cd-476b-89fa-3f9e442dec9f");
        public static readonly Guid CODECAPI_AVEncCommonMeanBitRate = new Guid("f7222374-2144-4815-b550-a37f8e12ee52");
        public static readonly Guid CODECAPI_AVEncMPVGOPSize = new Guid("95f31b26-95a4-41aa-9303-246a7fc6eef1");
        public static readonly Guid CODECAPI_AVEncVideoForceKeyFrame = new Guid("398c1b98-8353-475a-9ef2-8f265d260345");
    }
}
