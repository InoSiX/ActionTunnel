using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Native zero-copy H.264 pipeline for Windows:
    /// DXGI Desktop Duplication (BGRA ID3D11Texture2D)
    ///   -> ID3D11VideoProcessor (GPU scale + BGRA -> NV12 BT.709 into a ring pool)
    ///   -> Hardware H.264 MFT (Intel Quick Sync, NVENC, AMF) via IMFDXGIDeviceManager.
    ///
    /// Frames never leave GPU memory as uncompressed BGRA/NV12; only the encoded Annex-B
    /// bitstream is copied out for WebRTC. Everything uses direct COM function-table calls
    /// (same pattern as Dxgi.cs) so no wrapper library or native DLL is required.
    ///
    /// Threading:
    ///   - Open(), Capture(), and Close() run on DeskThread (so Desktop Duplication follows
    ///     the active input desktop).
    ///   - The encoder's async IMFMediaEventGenerator runs on its own background thread,
    ///     consuming GPU pool slots on METransformNeedInput and emitting Annex-B frames on
    ///     METransformHaveOutput.
    ///   - Any failure sets Error and returns false/-1 so RtcStreamer can fall back cleanly
    ///     to DxgiCapture/GDI + software H264Encoder.
    /// </summary>
    internal sealed partial class ZeroCopyH264 : IDisposable
    {
        const int PoolSize = 6;
        const int MaxInFlight = PoolSize - 2; // leave room for capture + static-frame re-encode

        public int W { get; private set; }
        public int H { get; private set; }
        public int Monitor { get; private set; }
        public Rectangle Bounds { get; private set; }
        /// <summary>The part of the screen (<see cref="Bounds"/>) that is encoded: all of it, or one window.</summary>
        public Rectangle Crop { get; private set; }
        /// <summary>The window whose own picture is encoded (<see cref="WindowCapture"/>), 0 = the screen.</summary>
        public long Window { get; private set; }
        WindowCapture wc;
        public bool DrawCursor { get; private set; }
        public int Quality { get; private set; } = 75;
        public int Fps => fps;
        public string EncoderName { get; private set; } = "";
        public string Error { get; private set; } = "";
        public bool Failed { get; private set; }
        public bool HasFrame { get; private set; }
        /// <summary>After 1.0.3: H.265 (HEVC) from the graphics card's HEVC encoder instead of H.264.</summary>
        public bool Hevc { get; private set; }
        /// <summary>Codec id ("h264", "h265", or "av1") used for this zero-copy hardware MFT.</summary>
        public string Codec { get; private set; } = "h264";
        /// <summary>H.264 Main profile (77) with CABAC instead of Baseline (66) + CAVLC when accepted by the encoder.</summary>
        public bool MainProfile { get; private set; }
        /// <summary>Requested H.264 MPEG-2 profile (66 Baseline, 77 Main, 100 High). 0 uses MainProfile.</summary>
        public int H264Profile { get; private set; }
        /// <summary>Media Foundation QualityVsSpeed (0 fastest .. 100 highest quality).</summary>
        public int QualityVsSpeed { get; private set; } = 50;
        /// <summary>Media Foundation RateControlMode (1 Peak VBR, 0 CBR).</summary>
        public int RateControl { get; private set; } = 1;
        /// <summary>HRESULT returned by CODECAPI_AVEncCommonMeanBitRate during open (negative if rejected).</summary>
        public int BitrateHResult { get; private set; }
        public double CapMs { get; private set; }
        public double EncMs { get; private set; }
        public bool IsBusy { get { lock (poolLock) return inFlightSlots.Count > 0 || pendingSlots.Count > 0; } }

        // D3D11 + DXGI (owned by this instance; created on DeskThread)
        IntPtr device, context;
        SharedDup dup; // the screen's one duplication, shared by everyone watching it
        long seenFrame;
        IntPtr videoDev, videoCtx, videoCtx1, vpEnum, vp;
        IntPtr bgraClean, bgraCursor; // only allocated when DrawCursor is true (bgraClean for H.265 too)
        IntPtr[] nv12Pool;
        IntPtr[] vpOutViews;
        int texW, texH;
        long adapterLuid;

        // Scratch unmanaged buffers for hot-path calls (avoid per-frame AllocHGlobal)
        IntPtr texDesc, ivdBuf, vpStreamBuf, outDataBuf;

        // Pool slot coordination between Capture() (DeskThread) and EventLoop() (MFT thread)
        readonly object poolLock = new object();
        readonly int[] slotRefs = new int[PoolSize];
        readonly long[] slotEnqueueMs = new long[PoolSize];
        readonly Queue<int> pendingSlots = new Queue<int>();    // converted, waiting for METransformNeedInput
        readonly Queue<int> inFlightSlots = new Queue<int>();   // submitted to MFT, waiting for METransformHaveOutput
        int lastReadySlot = -1;
        int nextWriteSlot;
        long frameNo;
        int forceKey = 1;
        int pendingBitrate;
        Point lastCursor;
        DateTime lastSubmit = DateTime.MinValue;
        readonly System.Diagnostics.Stopwatch clock = System.Diagnostics.Stopwatch.StartNew();

        // Media Foundation async hardware MFT
        IntPtr devMgr, mft, eventGen, codecApi, shutdownIf;
        uint resetToken;
        bool providesSamples;
        int outSize;
        int fps, bitrate, keySeconds;
        byte[] seqHeader = new byte[0], inband = new byte[0];

        // Async event loop & output queue
        Thread evtThread;
        volatile bool stopping;
        bool timerRaised;
        int needInputTokens;
        readonly object mftInLock = new object();
        readonly ConcurrentQueue<byte[]> outq = new ConcurrentQueue<byte[]>();
        readonly SemaphoreSlim outSig = new SemaphoreSlim(0);
        int droppedOutput;

        /// <summary>True if any encoded frame was dropped due to output queue overflow since the last call.</summary>
        public bool TakeDropped() => Interlocked.Exchange(ref droppedOutput, 0) != 0;

        static bool mfStarted;
        static readonly object mfLock = new object();

        // ---------- function-table helpers ----------
        static T Fn<T>(IntPtr obj, int slot) where T : Delegate =>
            Marshal.GetDelegateForFunctionPointer<T>(Marshal.ReadIntPtr(Marshal.ReadIntPtr(obj), slot * IntPtr.Size));

        static void Rel(ref IntPtr p) { if (p != IntPtr.Zero) { Marshal.Release(p); p = IntPtr.Zero; } }
        static void RelArr(ref IntPtr[] arr)
        {
            if (arr == null) return;
            for (int i = 0; i < arr.Length; i++) if (arr[i] != IntPtr.Zero) { Marshal.Release(arr[i]); arr[i] = IntPtr.Zero; }
            arr = null;
        }
        static IntPtr EnsureBuf(ref IntPtr p, int size) => p != IntPtr.Zero ? p : (p = Marshal.AllocHGlobal(size));
        static void FreeBuf(ref IntPtr p) { if (p != IntPtr.Zero) { Marshal.FreeHGlobal(p); p = IntPtr.Zero; } }

        static void Check(int hr, string what)
        {
            if (hr < 0) throw new InvalidOperationException($"{what} failed (0x{hr:X8})");
        }

        // ---------- COM delegates (verified against Windows SDK 10.0.26100.0) ----------
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Idx(IntPtr self, int i, out IntPtr o);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Buf(IntPtr self, IntPtr buf);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Dup(IntPtr self, IntPtr dev, out IntPtr o);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Acq(IntPtr self, int ms, IntPtr info, out IntPtr res);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Void(IntPtr self);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VoidNoRet(IntPtr self);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_DescV(IntPtr self, IntPtr desc);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Tex(IntPtr self, IntPtr desc, IntPtr init, out IntPtr tex);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_Copy(IntPtr self, IntPtr dst, IntPtr src);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_Update(IntPtr self, IntPtr dst, uint sub, IntPtr box, IntPtr data, uint rowPitch, uint depthPitch);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_SetBool(IntPtr self, int val);

        // ID3D11VideoDevice
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CreateVPEnum(IntPtr self, IntPtr desc, out IntPtr vpEnum);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CreateVP(IntPtr self, IntPtr vpEnum, uint rateIdx, out IntPtr vp);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CreateVPIV(IntPtr self, IntPtr res, IntPtr vpEnum, IntPtr desc, out IntPtr view);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CreateVPOV(IntPtr self, IntPtr res, IntPtr vpEnum, IntPtr desc, out IntPtr view);

        // ID3D11VideoContext / ID3D11VideoContext1
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetOutCS(IntPtr self, IntPtr vp, ref uint cs);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetOutCS1(IntPtr self, IntPtr vp, uint cs);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetOutRect(IntPtr self, IntPtr vp, int enable, IntPtr rect);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetStreamFmt(IntPtr self, IntPtr vp, uint idx, int fmt);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetStreamCS(IntPtr self, IntPtr vp, uint idx, ref uint cs);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetStreamCS1(IntPtr self, IntPtr vp, uint idx, uint cs);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetStreamRect(IntPtr self, IntPtr vp, uint idx, int enable, IntPtr rect);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_VPSetStreamBool(IntPtr self, IntPtr vp, uint idx, int enable);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_VPBlt(IntPtr self, IntPtr vp, IntPtr outView, uint outFrame, uint streamCount, IntPtr streams);

        // IDXGISurface1
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_GetDC(IntPtr self, int discard, out IntPtr hdc);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_RelDC(IntPtr self, IntPtr dirtyRect);

        // IMFDXGIDeviceManager
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_ResetDev(IntPtr self, IntPtr dev, uint token);

        // IMFAttributes / IMFActivate / IMFMediaType
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrGetU32(IntPtr self, [In] ref Guid key, out uint val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrGetU64(IntPtr self, [In] ref Guid key, out ulong val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrGetBlobSize(IntPtr self, [In] ref Guid key, out uint size);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrGetBlob(IntPtr self, [In] ref Guid key, IntPtr buf, uint size, out uint got);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrGetAllocStr(IntPtr self, [In] ref Guid key, out IntPtr str, out uint len);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrSetU32(IntPtr self, [In] ref Guid key, uint val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrSetU64(IntPtr self, [In] ref Guid key, ulong val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_AttrSetGuid(IntPtr self, [In] ref Guid key, [In] ref Guid val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_ActivateObj(IntPtr self, [In] ref Guid iid, out IntPtr obj);

        // IMFTransform
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftGetOutInfo(IntPtr self, uint id, IntPtr info);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftGetAttrs(IntPtr self, out IntPtr attrs);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftGetAvailType(IntPtr self, uint id, uint idx, out IntPtr type);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftSetType(IntPtr self, uint id, IntPtr type, uint flags);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftGetCurType(IntPtr self, uint id, out IntPtr type);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftProcMsg(IntPtr self, uint msg, IntPtr param);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftProcIn(IntPtr self, uint id, IntPtr sample, uint flags);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MftProcOut(IntPtr self, uint flags, uint count, IntPtr bufs, out uint status);

        // IMFMediaEventGenerator / IMFMediaEvent
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_GetEvent(IntPtr self, uint flags, out IntPtr ev);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_EvtGetType(IntPtr self, out uint type);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_EvtGetStatus(IntPtr self, out int status);

        // IMFSample / IMFMediaBuffer / IMF2DBuffer
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_SampleSetI64(IntPtr self, long val);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_SampleAddBuf(IntPtr self, IntPtr buf);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_SampleGetContig(IntPtr self, out IntPtr buf);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_BufLock(IntPtr self, out IntPtr ptr, out uint max, out uint cur);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_BufSetLen(IntPtr self, uint len);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_2DGetContigLen(IntPtr self, out uint len);

        // ICodecAPI (slot 9 = SetValue)
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CodecSetVal(IntPtr self, [In] ref Guid api, [In] ref VARIANT val);

        [StructLayout(LayoutKind.Sequential, Size = 24)]
        struct VARIANT
        {
            public ushort vt;
            public ushort r1, r2, r3;
            public ulong data;
            public ulong data2;
        }

        [StructLayout(LayoutKind.Sequential)]
        struct MFT_REGISTER_TYPE_INFO { public Guid Major; public Guid Sub; }

        [StructLayout(LayoutKind.Sequential)]
        struct RECT { public int left, top, right, bottom; }

        [StructLayout(LayoutKind.Sequential)]
        struct POINT { public int x, y; }

        [StructLayout(LayoutKind.Sequential)]
        struct CURSORINFO { public int cbSize; public int flags; public IntPtr hCursor; public POINT ptScreenPos; }

        [StructLayout(LayoutKind.Sequential)]
        struct ICONINFO { public int fIcon; public int xHotspot; public int yHotspot; public IntPtr hbmMask; public IntPtr hbmColor; }

        // ---------- P/Invoke ----------
        [DllImport("dxgi.dll")] static extern int CreateDXGIFactory1(ref Guid iid, out IntPtr factory);
        [DllImport("d3d11.dll")] static extern int D3D11CreateDevice(IntPtr adapter, int driverType, IntPtr soft, uint flags, IntPtr levels, int nLevels, int sdk, out IntPtr device, out int level, out IntPtr context);
        [DllImport("mfplat.dll")] static extern int MFStartup(int version, int flags);
        [DllImport("mfplat.dll")] static extern int MFCreateDXGIDeviceManager(out uint resetToken, out IntPtr devMgr);
        [DllImport("mfplat.dll")] static extern int MFCreateDXGISurfaceBuffer(ref Guid riid, IntPtr surface, uint subIdx, int bottomUp, out IntPtr buf);
        [DllImport("mfplat.dll")] static extern int MFCreateMediaType(out IntPtr type);
        [DllImport("mfplat.dll")] static extern int MFCreateSample(out IntPtr sample);
        [DllImport("mfplat.dll")] static extern int MFCreateMemoryBuffer(uint max, out IntPtr buf);
        [DllImport("mfplat.dll")] static extern int MFTEnumEx(Guid category, uint flags, ref MFT_REGISTER_TYPE_INFO input, ref MFT_REGISTER_TYPE_INFO output, out IntPtr activates, out uint count);
        [DllImport("ole32.dll")] static extern void CoTaskMemFree(IntPtr p);
        [DllImport("user32.dll")] static extern bool GetCursorInfo(ref CURSORINFO ci);
        [DllImport("user32.dll")] static extern bool GetIconInfo(IntPtr hIcon, out ICONINFO ii);
        [DllImport("user32.dll")] static extern bool DrawIconEx(IntPtr hdc, int x, int y, IntPtr hIcon, int cx, int cy, uint step, IntPtr br, uint flags);
        [DllImport("gdi32.dll")] static extern bool DeleteObject(IntPtr hObj);
        [DllImport("winmm.dll")] static extern uint timeBeginPeriod(uint ms);
        [DllImport("winmm.dll")] static extern uint timeEndPeriod(uint ms);

        // ---------- GUIDs (verified against Windows SDK 10.0.26100.0) ----------
        static readonly Guid IID_IDXGIFactory1 = new Guid("770aae78-f26f-4dba-a829-253c83d1b387");
        static readonly Guid IID_IDXGIOutput1 = new Guid("00cddea8-939b-4b83-a340-a685226666cc");
        static readonly Guid IID_IDXGISurface1 = new Guid("4ae63092-6327-4c1b-80ae-bfe12ea32b86");
        static readonly Guid IID_ID3D10Multithread = new Guid("9b7e4e00-342c-4106-a19f-4f2704f689f0");
        static readonly Guid IID_ID3D11Texture2D = new Guid("6f15aaf2-d208-4e89-9ab4-489535d34f9c");
        static readonly Guid IID_ID3D11VideoDevice = new Guid("10ec4d5b-975a-4689-b9e4-d0aac30fe333");
        static readonly Guid IID_ID3D11VideoContext = new Guid("61f21c45-3c0e-4a74-9cea-67100d9ad5e4");
        static readonly Guid IID_ID3D11VideoContext1 = new Guid("a7f026da-a5f8-4487-a564-15e34357651e");
        static readonly Guid IID_IMFTransform = new Guid("bf94c121-5b05-4e6f-8000-ba598961414d");
        static readonly Guid IID_IMFMediaEventGenerator = new Guid("2cd0bd52-bcd5-4b89-b62c-eadc0c031e7d");
        static readonly Guid IID_IMFShutdown = new Guid("97ec2ea4-0e42-4937-97ac-9d6d328824e1");
        static readonly Guid IID_IMF2DBuffer = new Guid("7dc9d5f9-9ed9-44ec-9bbf-0600bb589fbb");
        static readonly Guid IID_ICodecAPI = new Guid("901db4c7-31ce-41a2-85dc-8fa0bf41b8da");

        static readonly Guid MFT_CATEGORY_VIDEO_ENCODER = new Guid("f79eac7d-e545-4387-bdee-d647d7bde42a");
        static Guid MFT_ENUM_ADAPTER_LUID = new Guid("1d39518c-e220-4da8-a07f-ba172552d6b1");
        static Guid MFT_FRIENDLY_NAME_Attribute = new Guid("314ffbae-5b41-4c95-9c19-4e7d586face3");
        static Guid MF_TRANSFORM_ASYNC = new Guid("f81a699a-649a-497d-8c73-29f8fed6ad7a");
        static Guid MF_TRANSFORM_ASYNC_UNLOCK = new Guid("e5666d6b-3422-4eb6-a421-da7db1f8e207");
        static Guid MF_LOW_LATENCY = new Guid("9c27891a-ed7a-40e1-88e8-b22727a024ee");

        static Guid MF_MT_MAJOR_TYPE = new Guid("48eba18e-f8c9-4687-bf11-0a74c9f96a8f");
        static Guid MF_MT_SUBTYPE = new Guid("f7e34c9a-42e8-4714-b74b-cb29d72c35e5");
        static Guid MFMediaType_Video = new Guid("73646976-0000-0010-8000-00aa00389b71");
        static Guid MFVideoFormat_H264 = new Guid("34363248-0000-0010-8000-00aa00389b71");
        static Guid MFVideoFormat_HEVC = new Guid("43564548-0000-0010-8000-00aa00389b71");
        static Guid MFVideoFormat_AV1 = new Guid("31305641-0000-0010-8000-00aa00389b71");
        static Guid MFVideoFormat_NV12 = new Guid("3231564e-0000-0010-8000-00aa00389b71");
        static Guid MF_MT_AVG_BITRATE = new Guid("20332624-fb0d-4d9e-bd0d-cbf6786c102e");
        static Guid MF_MT_FRAME_SIZE = new Guid("1652c33d-d6b2-4012-b834-72030849a37d");
        static Guid MF_MT_FRAME_RATE = new Guid("c459a2e8-3d2c-4e44-b132-fee5156c7bb0");
        static Guid MF_MT_PIXEL_ASPECT_RATIO = new Guid("c6376a1e-8d0a-4027-be45-6d9a0ad39bb6");
        static Guid MF_MT_INTERLACE_MODE = new Guid("e2724bb8-e676-4806-b4b2-a8d6efb44ccd");
        static Guid MF_MT_MPEG2_PROFILE = new Guid("ad76a80b-2d5c-4e0b-b375-64e520137036");
        static Guid MF_MT_MPEG_SEQUENCE_HEADER = new Guid("3c036de7-3ad0-4c9e-9216-ee6d6ac21cb3");
        static Guid MF_MT_YUV_MATRIX = new Guid("3e23d450-2c75-4d25-a00e-b91670d12327");
        static Guid MF_MT_VIDEO_NOMINAL_RANGE = new Guid("c21b8ee5-b956-4071-8daf-325edf5cab11");
        static Guid MF_MT_VIDEO_CHROMA_SITING = new Guid("65df2370-c773-4c33-aa64-843e068efb0c");
        static Guid MF_MT_VIDEO_PRIMARIES = new Guid("dbfbe4d7-0740-4ee0-8192-850ab0e21935");
        static Guid MF_MT_TRANSFER_FUNCTION = new Guid("5fb0fce9-be5c-4935-a811-ec838f8eed93");

        static Guid CODECAPI_AVLowLatencyMode = new Guid("9c27891a-ed7a-40e1-88e8-b22727a024ee");
        static Guid CODECAPI_AVEncCommonRealTime = new Guid("143a0ff6-a131-43da-b81e-98fbb8ec378e");
        static Guid CODECAPI_AVEncCommonRateControlMode = new Guid("1c0608e9-370c-4710-8a58-cb6181c42423");
        static Guid CODECAPI_AVEncCommonMeanBitRate = new Guid("f7222374-2144-4815-b550-a37f8e12ee52");
        static Guid CODECAPI_AVEncCommonQuality = new Guid("fcbf57a3-7ea5-4b0c-9644-69b40c39c391");
        static Guid CODECAPI_AVEncCommonQualityVsSpeed = new Guid("98332df8-03cd-476b-89fa-3f9e442dec9f");
        static Guid CODECAPI_AVEncMPVGOPSize = new Guid("95f31b26-95a4-41aa-9303-246a7fc6eef1");
        static Guid CODECAPI_AVEncMPVDefaultBPictureCount = new Guid("8d390aac-dc5c-4200-b57f-814d04babab2");
        static Guid CODECAPI_AVEncH264CABACEnable = new Guid("ee6cad62-d305-4248-a50e-e1b255f7caf8");
        static Guid CODECAPI_AVEncVideoForceKeyFrame = new Guid("398c1b98-8353-475a-9ef2-8f265d260345");

        const int WAIT_TIMEOUT = unchecked((int)0x887A0027);
        const int ACCESS_LOST = unchecked((int)0x887A0026);
        const int MF_E_TRANSFORM_STREAM_CHANGE = unchecked((int)0xC00D6D61);
        const int MF_E_TRANSFORM_NEED_MORE_INPUT = unchecked((int)0xC00D6D72);
        const int MF_E_NOTACCEPTING = unchecked((int)0xC00D36B5);
        const int MF_E_NO_EVENTS_AVAILABLE = unchecked((int)0xC00D3E80);
        const int MF_E_SHUTDOWN = unchecked((int)0xC00D3E85);
        const uint METransformNeedInput = 601;
        const uint METransformHaveOutput = 602;
        const uint METransformDrainComplete = 603;
        const uint MFT_MESSAGE_COMMAND_FLUSH = 0x0;
        const uint MFT_MESSAGE_SET_D3D_MANAGER = 0x2;
        const uint MFT_MESSAGE_NOTIFY_BEGIN_STREAMING = 0x10000000;
        const uint MFT_MESSAGE_NOTIFY_END_STREAMING = 0x10000001;
        const uint MFT_MESSAGE_NOTIFY_START_OF_STREAM = 0x10000003;
        const uint MFT_ENUM_FLAG_HARDWARE = 0x00000004;
        const uint MFT_ENUM_FLAG_SORTANDFILTER = 0x00000040;

        /// <summary>
        /// Opens DXGI Desktop Duplication, ID3D11VideoProcessor, and a hardware H.264 MFT on the
        /// adapter showing <paramref name="bounds"/>. Must be called on DeskThread.
        /// Returns null (with <paramref name="why"/>) if hardware zero-copy isn't available here.
        /// </summary>
        public static ZeroCopyH264 Open(Rectangle bounds, int monitor, int dstW, int dstH, int fps, int bitrate, bool drawCursor, out string why, int quality = 75, bool hevc = false, Rectangle crop = default(Rectangle), long window = 0, int keySeconds = 2, bool mainProfile = false, string codec = "", int qualityVsSpeed = 50, int h264Profile = 0, int rateControl = 1)
        {
            why = "";
            dstW = Math.Max(2, dstW & ~1);
            dstH = Math.Max(2, dstH & ~1);
            fps = Math.Max(1, Math.Min(60, fps));
            quality = Math.Max(20, Math.Min(95, quality));
            string c = string.IsNullOrEmpty(codec) ? (hevc ? "h265" : "h264") : codec.ToLowerInvariant();
            if (c != "h264" && c != "h265" && c != "av1") c = hevc ? "h265" : "h264";
            var zc = new ZeroCopyH264
            {
                W = dstW, H = dstH, Monitor = monitor, Bounds = bounds, Crop = crop.IsEmpty ? bounds : crop,
                DrawCursor = drawCursor && window == 0, Window = window, Quality = quality, fps = fps, bitrate = bitrate,
                Hevc = c == "h265", Codec = c, keySeconds = Math.Max(2, Math.Min(30, keySeconds)), MainProfile = mainProfile,
                QualityVsSpeed = Math.Max(0, Math.Min(100, qualityVsSpeed)),
                H264Profile = h264Profile,
                RateControl = rateControl == 0 ? 0 : 1
            };
            try
            {
                zc.Init(bounds);
                return zc;
            }
            catch (Exception e)
            {
                why = e.Message;
                zc.Dispose();
                return null;
            }
        }

        void Init(Rectangle screen)
        {
            lock (mfLock) { if (!mfStarted) { Check(MFStartup(0x00020070, 0), "MFStartup"); mfStarted = true; } }

            // 1. Find adapter + output for this monitor and create D3D11 device with BGRA + VIDEO support
            OpenDxgiAndDevice(screen);

            // 2. Allocate NV12 GPU pool & VideoProcessor (BGRA -> NV12 + scale)
            if (Window != 0)
            {
                // a window's own picture instead of the screen's: its size is what gets scaled down
                wc = new WindowCapture(Window, device, true);
                Bounds = Crop = new Rectangle(0, 0, wc.Width, wc.Height);
                double k = Math.Min(1.0, (double)W / wc.Width);
                W = Math.Max(2, (int)(wc.Width * k) & ~1);
                H = Math.Max(2, (int)(wc.Height * k) & ~1);
                screen = Bounds;
            }
            texW = screen.Width;
            texH = screen.Height;
            InitVideoProcessor(texW, texH, W, H);

            // 3. Open hardware H.264 MFT bound to this exact ID3D11Device (raw mode: the
            //    pictures are read back for a software or ffmpeg encoder instead)
            if (Raw) { InitStaging(); if (timeBeginPeriod(1) == 0) timerRaised = true; return; }
            InitHardwareMft();

            // 1 ms timer resolution while streaming so Windows' default 15.6 ms tick doesn't halve 60 fps
            if (timeBeginPeriod(1) == 0) timerRaised = true;

            // 4. Start async MFT event loop
            evtThread = new Thread(EventLoop) { IsBackground = true, Name = "zc-h264-mft" };
            evtThread.Start();
        }

        void OpenDxgiAndDevice(Rectangle screen)
        {
            dup = SharedDup.Open(screen, Window == 0); // a window has its own picture: no duplication
            device = dup.Device; context = dup.Context; adapterLuid = dup.AdapterLuid;
            Marshal.AddRef(device); Marshal.AddRef(context);
        }

        /// <summary>Takes another part of the same size (a window moved). On DeskThread.</summary>
        public void SetCrop(Rectangle crop)
        {
            Crop = crop;
            var r = Marshal.AllocHGlobal(16);
            try
            {
                Marshal.WriteInt32(r, 0, crop.Left - Bounds.Left); Marshal.WriteInt32(r, 4, crop.Top - Bounds.Top);
                Marshal.WriteInt32(r, 8, crop.Right - Bounds.Left); Marshal.WriteInt32(r, 12, crop.Bottom - Bounds.Top);
                Fn<D_VPSetStreamRect>(videoCtx, 30)(videoCtx, vp, 0, 1, r); // SourceRect
            }
            finally { Marshal.FreeHGlobal(r); }
        }

        void InitVideoProcessor(int srcW, int srcH, int dstW, int dstH)
        {
            var vdIid = IID_ID3D11VideoDevice;
            Check(Marshal.QueryInterface(device, ref vdIid, out videoDev), "ID3D11VideoDevice");
            var vcIid = IID_ID3D11VideoContext;
            Check(Marshal.QueryInterface(context, ref vcIid, out videoCtx), "ID3D11VideoContext");
            var vc1Iid = IID_ID3D11VideoContext1;
            Marshal.QueryInterface(context, ref vc1Iid, out videoCtx1); // optional (D3D11.1+)

            var content = Marshal.AllocHGlobal(40);
            try
            {
                Marshal.WriteInt32(content, 0, 0);          // D3D11_VIDEO_FRAME_FORMAT_PROGRESSIVE
                Marshal.WriteInt32(content, 4, fps);        // InputFrameRate.Numerator
                Marshal.WriteInt32(content, 8, 1);          // InputFrameRate.Denominator
                Marshal.WriteInt32(content, 12, srcW);
                Marshal.WriteInt32(content, 16, srcH);
                Marshal.WriteInt32(content, 20, fps);       // OutputFrameRate.Numerator
                Marshal.WriteInt32(content, 24, 1);         // OutputFrameRate.Denominator
                Marshal.WriteInt32(content, 28, dstW);
                Marshal.WriteInt32(content, 32, dstH);
                Marshal.WriteInt32(content, 36, 1);         // D3D11_VIDEO_USAGE_OPTIMAL_SPEED
                int hr = Fn<D_CreateVPEnum>(videoDev, 10)(videoDev, content, out vpEnum);
                if (hr < 0)
                {
                    Marshal.WriteInt32(content, 36, 0);     // fallback: PLAYBACK_NORMAL
                    Check(Fn<D_CreateVPEnum>(videoDev, 10)(videoDev, content, out vpEnum), "CreateVideoProcessorEnumerator");
                }
            }
            finally { Marshal.FreeHGlobal(content); }

            Check(Fn<D_CreateVP>(videoDev, 4)(videoDev, vpEnum, 0, out vp), "CreateVideoProcessor");

            // Configure progressive, exact rects, auto-processing off, BT.709 limited-range output
            Fn<D_VPSetStreamBool>(videoCtx, 37)(videoCtx, vp, 0, 0); // SetStreamAutoProcessingMode(FALSE)
            Fn<D_VPSetStreamFmt>(videoCtx, 27)(videoCtx, vp, 0, 0);  // SetStreamFrameFormat(PROGRESSIVE)

            var rBuf = Marshal.AllocHGlobal(16);
            try
            {
                SetCrop(Crop);
                Marshal.WriteInt32(rBuf, 0, 0); Marshal.WriteInt32(rBuf, 4, 0);
                Marshal.WriteInt32(rBuf, 8, dstW); Marshal.WriteInt32(rBuf, 12, dstH);
                Fn<D_VPSetStreamRect>(videoCtx, 31)(videoCtx, vp, 0, 1, rBuf); // DestRect
                Fn<D_VPSetOutRect>(videoCtx, 13)(videoCtx, vp, 1, rBuf);       // OutputTargetRect
            }
            finally { Marshal.FreeHGlobal(rBuf); }

            if (videoCtx1 != IntPtr.Zero)
            {
                Fn<D_VPSetStreamCS1>(videoCtx1, 74)(videoCtx1, vp, 0, 0); // DXGI_COLOR_SPACE_RGB_FULL_G22_NONE_P709
                Fn<D_VPSetOutCS1>(videoCtx1, 70)(videoCtx1, vp, 8);      // DXGI_COLOR_SPACE_YCBCR_STUDIO_G22_LEFT_P709
            }
            else
            {
                uint inCs = 0u;     // Usage=0, RGB full 0-255
                uint outCs = 0x14u; // YCbCr_Matrix=BT.709 (bit 2) | Nominal_Range=16-235 (1 << 4)
                Fn<D_VPSetStreamCS>(videoCtx, 28)(videoCtx, vp, 0, ref inCs);
                Fn<D_VPSetOutCS>(videoCtx, 15)(videoCtx, vp, ref outCs);
            }

            // Create NV12 texture ring pool + cached output views
            nv12Pool = new IntPtr[PoolSize];
            vpOutViews = new IntPtr[PoolSize];
            var td = Marshal.AllocHGlobal(44);
            var ovd = Marshal.AllocHGlobal(16);
            try
            {
                // D3D11_BIND_RENDER_TARGET (0x20) | D3D11_BIND_SHADER_RESOURCE (0x8)
                uint bindFlags = 0x28;
                for (int i = 0; i < PoolSize; i++)
                {
                    FillTexDesc(td, dstW, dstH, 103, 0, bindFlags, 0, 0); // DXGI_FORMAT_NV12 = 103
                    int hr = Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out nv12Pool[i]);
                    if (hr < 0 && i == 0 && bindFlags == 0x28)
                    {
                        bindFlags = 0x20;
                        FillTexDesc(td, dstW, dstH, 103, 0, bindFlags, 0, 0);
                        hr = Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out nv12Pool[i]);
                    }
                    Check(hr, "CreateTexture2D(NV12)");

                    Marshal.WriteInt32(ovd, 0, 1); // D3D11_VPOV_DIMENSION_TEXTURE2D
                    Marshal.WriteInt32(ovd, 4, 0); // MipSlice
                    Marshal.WriteInt32(ovd, 8, 0);
                    Marshal.WriteInt32(ovd, 12, 0);
                    Check(Fn<D_CreateVPOV>(videoDev, 9)(videoDev, nv12Pool[i], vpEnum, ovd, out vpOutViews[i]), "CreateVideoProcessorOutputView");
                }

                if (DrawCursor || Hevc)
                {
                    FillTexDesc(td, srcW, srcH, 87, 0, 0x28, 0, 0); // BGRA clean copy (no cursor)
                    Check(Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out bgraClean), "CreateTexture2D(BGRA clean)");
                }
                if (DrawCursor)
                {
                    FillTexDesc(td, srcW, srcH, 87, 0, 0x28, 0, 0x200); // D3D11_RESOURCE_MISC_GDI_COMPATIBLE
                    Check(Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out bgraCursor), "CreateTexture2D(BGRA cursor)");
                }
            }
            finally
            {
                Marshal.FreeHGlobal(ovd);
                Marshal.FreeHGlobal(td);
            }
        }

        static void FillTexDesc(IntPtr td, int w, int h, int dxgiFmt, int usage, uint bind, uint cpuAccess, uint misc)
        {
            Marshal.WriteInt32(td, 0, w);
            Marshal.WriteInt32(td, 4, h);
            Marshal.WriteInt32(td, 8, 1);          // MipLevels
            Marshal.WriteInt32(td, 12, 1);         // ArraySize
            Marshal.WriteInt32(td, 16, dxgiFmt);
            Marshal.WriteInt32(td, 20, 1);         // SampleDesc.Count
            Marshal.WriteInt32(td, 24, 0);         // SampleDesc.Quality
            Marshal.WriteInt32(td, 28, usage);     // D3D11_USAGE_DEFAULT = 0
            Marshal.WriteInt32(td, 32, (int)bind);
            Marshal.WriteInt32(td, 36, (int)cpuAccess);
            Marshal.WriteInt32(td, 40, (int)misc);
        }

        void InitHardwareMft()
        {
            Check(MFCreateDXGIDeviceManager(out resetToken, out devMgr), "MFCreateDXGIDeviceManager");
            Check(Fn<D_ResetDev>(devMgr, 7)(devMgr, device, resetToken), "IMFDXGIDeviceManager::ResetDevice");

            var inInfo = new MFT_REGISTER_TYPE_INFO { Major = MFMediaType_Video, Sub = MFVideoFormat_NV12 };
            bool isAv1 = Codec == "av1";
            var outSub = isAv1 ? MFVideoFormat_AV1 : (Hevc ? MFVideoFormat_HEVC : MFVideoFormat_H264);
            string cn = isAv1 ? "AV1" : (Hevc ? "H.265" : "H.264");
            var outInfo = new MFT_REGISTER_TYPE_INFO { Major = MFMediaType_Video, Sub = outSub };
            Check(MFTEnumEx(MFT_CATEGORY_VIDEO_ENCODER, MFT_ENUM_FLAG_HARDWARE | MFT_ENUM_FLAG_SORTANDFILTER,
                ref inInfo, ref outInfo, out var activates, out uint count), $"MFTEnumEx(hardware {cn})");
            if (count == 0 || activates == IntPtr.Zero)
            {
                if (activates != IntPtr.Zero) CoTaskMemFree(activates);
                throw new InvalidOperationException($"no hardware {cn} encoder MFT found");
            }

            IntPtr chosen = IntPtr.Zero;
            string chosenName = "";
            try
            {
                // Prefer the MFT whose adapter LUID matches the capture GPU (important on dual-GPU PCs)
                int pick = -1;
                for (uint i = 0; i < count; i++)
                {
                    var act = Marshal.ReadIntPtr(activates, (int)(i * IntPtr.Size));
                    if (act == IntPtr.Zero) continue;
                    if (adapterLuid != 0 && Fn<D_AttrGetU64>(act, 8)(act, ref MFT_ENUM_ADAPTER_LUID, out ulong luid) >= 0)
                    {
                        if ((long)luid == adapterLuid) { pick = (int)i; break; }
                    }
                    else if (pick < 0) pick = (int)i;
                }
                if (pick < 0) pick = 0;

                chosen = Marshal.ReadIntPtr(activates, pick * IntPtr.Size);
                chosenName = ReadStringAttr(chosen, ref MFT_FRIENDLY_NAME_Attribute) ?? $"Hardware {cn} MFT";
                var mftIid = IID_IMFTransform;
                Check(Fn<D_ActivateObj>(chosen, 33)(chosen, ref mftIid, out mft), $"ActivateObject({chosenName})");
                EncoderName = chosenName;
            }
            finally
            {
                for (uint i = 0; i < count; i++)
                {
                    var act = Marshal.ReadIntPtr(activates, (int)(i * IntPtr.Size));
                    if (act != IntPtr.Zero) Marshal.Release(act);
                }
                CoTaskMemFree(activates);
            }

            // Unlock async hardware MFT & request low latency
            if (Fn<D_MftGetAttrs>(mft, 8)(mft, out var attrs) >= 0 && attrs != IntPtr.Zero)
            {
                try
                {
                    if (Fn<D_AttrGetU32>(attrs, 7)(attrs, ref MF_TRANSFORM_ASYNC, out uint isAsync) >= 0 && isAsync != 0)
                        Fn<D_AttrSetU32>(attrs, 21)(attrs, ref MF_TRANSFORM_ASYNC_UNLOCK, 1);
                    Fn<D_AttrSetU32>(attrs, 21)(attrs, ref MF_LOW_LATENCY, 1);
                }
                finally { Marshal.Release(attrs); }
            }

            var egIid = IID_IMFMediaEventGenerator;
            Check(Marshal.QueryInterface(mft, ref egIid, out eventGen), "IMFMediaEventGenerator");

            var sdIid = IID_IMFShutdown;
            Marshal.QueryInterface(mft, ref sdIid, out shutdownIf); // optional

            // Bind our shared D3D11 device BEFORE negotiating media types
            Check(Fn<D_MftProcMsg>(mft, 23)(mft, MFT_MESSAGE_SET_D3D_MANAGER, devMgr), "MFT_MESSAGE_SET_D3D_MANAGER");

            // Output type first: for H.264, try requested profile (High 100, Main 77, or Baseline 66)
            // with fallback chain down to Baseline/unspecified.
            // HEVC: Main profile (eAVEncH265VProfile_Main_420_8 = 1), what WebRTC decoders take.
            // AV1: unspecified profile (0) so hardware MFT picks Main 4:2:0 8-bit.
            int[] profiles = isAv1 ? new[] { 0 } : (Hevc ? new[] { 1, 0 } :
                (H264Profile == 100 ? new[] { 100, 77, 66, 0 } :
                 H264Profile == 77 ? new[] { 77, 66, 0 } :
                 H264Profile == 66 ? new[] { 66, 0 } :
                 (MainProfile ? new[] { 77, 66, 0 } : new[] { 66, 0 })));
            int usedProfile = 0;
            bool outOk = false;
            int lastHr = 0;
            foreach (int prof in profiles)
            {
                IntPtr ot = CreateMediaType(outSub, bitrate, prof);
                try
                {
                    lastHr = Fn<D_MftSetType>(mft, 16)(mft, 0, ot, 0);
                    if (lastHr >= 0) { usedProfile = prof; outOk = true; break; }
                }
                finally { Marshal.Release(ot); }
            }
            if (!outOk) Check(lastHr, $"SetOutputType({cn})");

            // Input type: NV12 progressive BT.709 limited range (matching VideoProcessor)
            IntPtr it = CreateMediaType(MFVideoFormat_NV12, 0, 0);
            try { Check(Fn<D_MftSetType>(mft, 15)(mft, 0, it, 0), "SetInputType(NV12)"); }
            finally { Marshal.Release(it); }

            // Low-latency rate-control tuning via ICodecAPI (best effort; older drivers may reject individual knobs)
            var caIid = IID_ICodecAPI;
            if (Marshal.QueryInterface(mft, ref caIid, out codecApi) >= 0)
            {
                SetCodecBool(CODECAPI_AVLowLatencyMode, true);
                SetCodecBool(CODECAPI_AVEncCommonRealTime, true);
                // Prefer CBR (0) / PeakVBR (1) with the configured bitrate instead of Quality (3)
                // (some NVIDIA drivers with AVLowLatencyMode + Quality/CQP emit corrupt/smeared
                // reference frames under forced keyframes).
                uint rcMode = RateControl == 0 ? 0u : 1u;
                uint rcFallback = RateControl == 0 ? 1u : 0u;
                if (SetCodecU32(CODECAPI_AVEncCommonRateControlMode, rcMode) < 0)
                    SetCodecU32(CODECAPI_AVEncCommonRateControlMode, rcFallback);
                BitrateHResult = SetCodecU32(CODECAPI_AVEncCommonMeanBitRate, (uint)bitrate);
                SetCodecU32(CODECAPI_AVEncCommonQualityVsSpeed, (uint)QualityVsSpeed);
                SetCodecU32(CODECAPI_AVEncMPVGOPSize, (uint)(fps * keySeconds));
                SetCodecU32(CODECAPI_AVEncMPVDefaultBPictureCount, 0u);        // 0 B-frames for minimal latency
                if (!Hevc && !isAv1) SetCodecBool(CODECAPI_AVEncH264CABACEnable, usedProfile != 66); // Baseline disallows CABAC; Main/High uses it for better quality at the same bitrate
            }

            UpdateOutputInfo();
            seqHeader = ReadSequenceHeader();
            Check(Fn<D_MftProcMsg>(mft, 23)(mft, MFT_MESSAGE_NOTIFY_BEGIN_STREAMING, IntPtr.Zero), "BEGIN_STREAMING");
            Check(Fn<D_MftProcMsg>(mft, 23)(mft, MFT_MESSAGE_NOTIFY_START_OF_STREAM, IntPtr.Zero), "START_OF_STREAM");
        }

        IntPtr CreateMediaType(Guid subtype, int avgBitrate, int profile)
        {
            Check(MFCreateMediaType(out var mt), "MFCreateMediaType");
            try
            {
                Fn<D_AttrSetGuid>(mt, 24)(mt, ref MF_MT_MAJOR_TYPE, ref MFMediaType_Video);
                Fn<D_AttrSetGuid>(mt, 24)(mt, ref MF_MT_SUBTYPE, ref subtype);
                Fn<D_AttrSetU64>(mt, 22)(mt, ref MF_MT_FRAME_SIZE, ((ulong)(uint)W << 32) | (uint)H);
                Fn<D_AttrSetU64>(mt, 22)(mt, ref MF_MT_FRAME_RATE, ((ulong)(uint)fps << 32) | 1u);
                Fn<D_AttrSetU64>(mt, 22)(mt, ref MF_MT_PIXEL_ASPECT_RATIO, (1ul << 32) | 1u);
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_INTERLACE_MODE, 2u); // progressive
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_YUV_MATRIX, 1u);     // BT.709
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_VIDEO_NOMINAL_RANGE, 2u); // limited 16-235
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_VIDEO_CHROMA_SITING, 5u); // MPEG2 (left/aligned)
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_VIDEO_PRIMARIES, 2u);     // BT.709
                Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_TRANSFER_FUNCTION, 5u);   // 709
                if (avgBitrate > 0) Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_AVG_BITRATE, (uint)avgBitrate);
                if (profile > 0) Fn<D_AttrSetU32>(mt, 21)(mt, ref MF_MT_MPEG2_PROFILE, (uint)profile);
                return mt;
            }
            catch { Marshal.Release(mt); throw; }
        }

        void SetCodecBool(Guid api, bool val)
        {
            if (codecApi == IntPtr.Zero) return;
            var v = new VARIANT { vt = 11 /* VT_BOOL */, data = val ? 0xFFFFul : 0ul };
            Fn<D_CodecSetVal>(codecApi, 9)(codecApi, ref api, ref v);
        }

        int SetCodecU32(Guid api, uint val)
        {
            if (codecApi == IntPtr.Zero) return -1;
            var v = new VARIANT { vt = 19 /* VT_UI4 */, data = val };
            return Fn<D_CodecSetVal>(codecApi, 9)(codecApi, ref api, ref v);
        }

        void UpdateOutputInfo()
        {
            var info = Marshal.AllocHGlobal(12);
            try
            {
                Check(Fn<D_MftGetOutInfo>(mft, 7)(mft, 0, info), "GetOutputStreamInfo");
                uint flags = (uint)Marshal.ReadInt32(info, 0);
                uint cb = (uint)Marshal.ReadInt32(info, 4);
                providesSamples = (flags & 0x100) != 0; // MFT_OUTPUT_STREAM_PROVIDES_SAMPLES
                outSize = Math.Max((int)cb, W * H * 3 / 2);
            }
            finally { Marshal.FreeHGlobal(info); }
        }

        byte[] ReadSequenceHeader()
        {
            if (Fn<D_MftGetCurType>(mft, 18)(mft, 0, out var tp) < 0 || tp == IntPtr.Zero) return new byte[0];
            try
            {
                if (Fn<D_AttrGetBlobSize>(tp, 14)(tp, ref MF_MT_MPEG_SEQUENCE_HEADER, out uint n) < 0 || n == 0) return new byte[0];
                var p = Marshal.AllocHGlobal((int)n);
                try
                {
                    if (Fn<D_AttrGetBlob>(tp, 15)(tp, ref MF_MT_MPEG_SEQUENCE_HEADER, p, n, out uint got) < 0 || got == 0) return new byte[0];
                    var b = new byte[got];
                    Marshal.Copy(p, b, 0, (int)got);
                    return b;
                }
                finally { Marshal.FreeHGlobal(p); }
            }
            finally { Marshal.Release(tp); }
        }

        static string ReadStringAttr(IntPtr attrs, ref Guid key)
        {
            if (Fn<D_AttrGetAllocStr>(attrs, 13)(attrs, ref key, out var p, out _) < 0 || p == IntPtr.Zero) return null;
            try { return Marshal.PtrToStringUni(p); }
            finally { CoTaskMemFree(p); }
        }

        public void KeyFrame() { Interlocked.Exchange(ref forceKey, 1); }

        /// <summary>
        /// Acquires the latest desktop frame on DeskThread, runs ID3D11VideoProcessorBlt on the GPU
        /// into an NV12 pool texture, and queues the slot for the hardware H.264 MFT.
        /// When <paramref name="repeatStatic"/> is true, unchanged ticks re-queue the last NV12
        /// GPU slot with zero copy / zero VideoProcessorBlt so frame pacing stays locked.
        /// Returns 1 when a frame was queued, 0 when nothing changed, -1 when DXGI needs reset.
        /// </summary>
        /// <summary>The last <see cref="Capture"/> had something new (not a repeat or a keepalive).</summary>
        public bool Fresh { get; private set; }

        public int Capture(bool force, int acquireWaitMs = 0, bool repeatStatic = false)
        {
            if (wc != null) return CaptureWindow(force, acquireWaitMs, repeatStatic);
            if (Failed || stopping || dup == null) return -1;
            var t0 = clock.Elapsed.TotalMilliseconds;
            int acquiredSlot = -1;

            try
            {
                int got = dup.Next(ref seenFrame, acquireWaitMs);
                var cp = System.Windows.Forms.Cursor.Position;
                bool moved = DrawCursor && cp != lastCursor;
                lastCursor = cp;
                Fresh = force || moved;
                bool keepalive = HasFrame && (DateTime.UtcNow - lastSubmit).TotalSeconds > 3;

                if (got == 0)
                {
                    // H.265 has no other capture to turn to, so until Desktop Duplication hands over
                    // its first picture (none comes from a still or sleeping screen), GDI's is encoded
                    if (Hevc && (Seeded || !HasFrame && (DateTime.UtcNow - openedAt).TotalMilliseconds >= SeedAfterMs))
                    {
                        if ((DateTime.UtcNow - lastSeed).TotalMilliseconds >= SeedEveryMs && Seed(cp))
                        {
                            Fresh = true;
                            CapMs = CapMs * 0.9 + (clock.Elapsed.TotalMilliseconds - t0) * 0.1;
                            return 1;
                        }
                        if (Seeded && !repeatStatic) return 0;
                    }
                    // Before the first desktop frame arrives, keep waiting rather than tearing down the pipeline.
                    if (!HasFrame) return 0;
                    if (!force && !moved && !keepalive && !repeatStatic) return 0;
                    // Re-submit last NV12 frame (or re-composite cursor onto clean BGRA copy when cursor moved/forced)
                    if (DrawCursor && (moved || force))
                    {
                        acquiredSlot = ConvertBgraToPool(bgraClean, cp);
                    }
                    else if (lastReadySlot >= 0)
                    {
                        acquiredSlot = QueueExistingSlot(lastReadySlot);
                    }
                    if (acquiredSlot < 0) return 0;
                    CapMs = CapMs * 0.9 + (clock.Elapsed.TotalMilliseconds - t0) * 0.1;
                    return 1;
                }
                if (got < 0)
                {
                    Error = dup.Error == "" ? "capture reset" : dup.Error;
                    return -1;
                }
                Fresh = true;
                Seeded = false;
                if (DrawCursor)
                {
                    Fn<D_Copy>(context, 47)(context, bgraClean, dup.Latest);
                    acquiredSlot = ConvertBgraToPool(bgraClean, cp);
                }
                else
                {
                    acquiredSlot = ConvertBgraToPool(dup.Latest, cp);
                }
            }
            catch (Exception e)
            {
                Error = e.Message;
                Failed = true;
                return -1;
            }

            if (acquiredSlot < 0) return 0;
            HasFrame = true;
            CapMs = CapMs * 0.9 + (clock.Elapsed.TotalMilliseconds - t0) * 0.1;
            return 1;
        }

        /// <summary>The picture being sent is GDI's: Desktop Duplication has handed over none yet.</summary>
        public bool Seeded { get; private set; }
        const int SeedAfterMs = 1000, SeedEveryMs = 100;
        readonly DateTime openedAt = DateTime.UtcNow;
        DateTime lastSeed;

        [DllImport("user32.dll")] static extern IntPtr GetDC(IntPtr hwnd);
        [DllImport("user32.dll")] static extern int ReleaseDC(IntPtr hwnd, IntPtr dc);
        [DllImport("gdi32.dll")] static extern bool BitBlt(IntPtr dst, int x, int y, int w, int h, IntPtr src, int sx, int sy, int rop);

        /// <summary>Takes the screen with GDI into the clean copy and queues it. False when GDI cannot.</summary>
        bool Seed(Point cursorPos)
        {
            if (bgraClean == IntPtr.Zero) return false;
            lastSeed = DateTime.UtcNow;
            var b = Bounds;
            using (var bm = new Bitmap(b.Width, b.Height, System.Drawing.Imaging.PixelFormat.Format32bppRgb))
            {
                using (var g = Graphics.FromImage(bm))
                {
                    var dst = g.GetHdc();
                    var src = GetDC(IntPtr.Zero);
                    bool ok;
                    try { ok = BitBlt(dst, 0, 0, b.Width, b.Height, src, b.X, b.Y, 0x00CC0020); }
                    finally { ReleaseDC(IntPtr.Zero, src); g.ReleaseHdc(dst); }
                    if (!ok) return false;
                }
                var d = bm.LockBits(new Rectangle(0, 0, b.Width, b.Height), System.Drawing.Imaging.ImageLockMode.ReadOnly, System.Drawing.Imaging.PixelFormat.Format32bppRgb);
                try { Fn<D_Update>(context, 48)(context, bgraClean, 0, IntPtr.Zero, d.Scan0, (uint)d.Stride, 0); }
                finally { bm.UnlockBits(d); }
            }
            if (ConvertBgraToPool(bgraClean, cursorPos) < 0) return false;
            Seeded = HasFrame = true;
            return true;
        }

        /// <summary><see cref="Capture"/> for one window's own picture.</summary>
        int CaptureWindow(bool force, int waitMs, bool repeatStatic)
        {
            if (Failed || stopping) return -1;
            var t0 = clock.Elapsed.TotalMilliseconds;
            try
            {
                var tex = wc.Next();
                while (tex == IntPtr.Zero && !wc.Resized && clock.Elapsed.TotalMilliseconds - t0 < waitMs) { Thread.Sleep(1); tex = wc.Next(); }
                if (wc.Resized) { Error = "the window changed size"; Failed = true; return -1; }
                int slot = -1;
                Fresh = tex != IntPtr.Zero;
                if (tex != IntPtr.Zero)
                {
                    try { slot = ConvertBgraToPool(tex, Point.Empty); }
                    finally { Marshal.Release(tex); }
                }
                else if (HasFrame && lastReadySlot >= 0 && (force || repeatStatic || (DateTime.UtcNow - lastSubmit).TotalSeconds > 3))
                    slot = QueueExistingSlot(lastReadySlot);
                if (slot < 0) return 0;
                HasFrame = true;
                CapMs = CapMs * 0.9 + (clock.Elapsed.TotalMilliseconds - t0) * 0.1;
                return 1;
            }
            catch (Exception e) { Error = e.Message; Failed = true; return -1; }
        }

        int PickFreeSlot()
        {
            lock (poolLock)
            {
                if (inFlightSlots.Count + pendingSlots.Count >= MaxInFlight) return -1;
                for (int k = 0; k < PoolSize; k++)
                {
                    int idx = (nextWriteSlot + k) % PoolSize;
                    if (slotRefs[idx] == 0 && idx != lastReadySlot)
                    {
                        slotRefs[idx] = 1;
                        nextWriteSlot = (idx + 1) % PoolSize;
                        return idx;
                    }
                }
            }
            return -1;
        }

        int QueueExistingSlot(int slot)
        {
            if (Raw) { FlushRaw(); if (lastRaw == null) return -1; rawFresh = true; lastSubmit = DateTime.UtcNow; return slot; }
            bool submitNow = false;
            lock (poolLock)
            {
                if (inFlightSlots.Count + pendingSlots.Count >= MaxInFlight) return -1;
                slotRefs[slot]++;
                slotEnqueueMs[slot] = clock.ElapsedMilliseconds;
                pendingSlots.Enqueue(slot);
                lastSubmit = DateTime.UtcNow;
                if (needInputTokens > 0) { needInputTokens--; submitNow = true; }
            }
            if (submitNow) SubmitNextFrame();
            return slot;
        }

        int ConvertBgraToPool(IntPtr bgraTex, Point cursorPos)
        {
            int slot = PickFreeSlot();
            if (slot < 0) return -1; // encoder temporarily full: drop frame rather than stall

            bool submitted = false;
            try
            {
                IntPtr srcTex = bgraTex;
                if (DrawCursor && bgraCursor != IntPtr.Zero)
                {
                    Fn<D_Copy>(context, 47)(context, bgraCursor, bgraTex);
                    DrawCursorOnTexture(bgraCursor, cursorPos);
                    srcTex = bgraCursor;
                }

                // Create transient input view for this DXGI swapchain texture and run VideoProcessorBlt
                var ivd = EnsureBuf(ref ivdBuf, 16);
                IntPtr inView = IntPtr.Zero;
                try
                {
                    Marshal.WriteInt32(ivd, 0, 0); // FourCC = 0
                    Marshal.WriteInt32(ivd, 4, 1); // D3D11_VPIV_DIMENSION_TEXTURE2D
                    Marshal.WriteInt32(ivd, 8, 0); // MipSlice
                    Marshal.WriteInt32(ivd, 12, 0); // ArraySlice
                    Check(Fn<D_CreateVPIV>(videoDev, 8)(videoDev, srcTex, vpEnum, ivd, out inView), "CreateVideoProcessorInputView");

                    var sbuf = EnsureBuf(ref vpStreamBuf, 72);
                    for (int i = 0; i < 72; i += 8) Marshal.WriteInt64(sbuf, i, 0);
                    Marshal.WriteInt32(sbuf, 0, 1);      // Enable = TRUE
                    Marshal.WriteIntPtr(sbuf, 32, inView); // pInputSurface (x64 offset 32)
                    Check(Fn<D_VPBlt>(videoCtx, 53)(videoCtx, vp, vpOutViews[slot], 0, 1, sbuf), "VideoProcessorBlt");

                    // Flush ensures the GPU finishes writing NV12 before the MFT thread reads it
                    Fn<D_VoidNoRet>(context, 111)(context); // ID3D11DeviceContext::Flush
                }
                finally
                {
                    if (inView != IntPtr.Zero) Marshal.Release(inView);
                }

                if (Raw)
                {
                    ReadBack(nv12Pool[slot]);
                    lock (poolLock) { lastReadySlot = slot; slotRefs[slot] = 0; }
                    lastSubmit = DateTime.UtcNow;
                    submitted = true;
                    return slot;
                }

                bool submitNow = false;
                lock (poolLock)
                {
                    lastReadySlot = slot;
                    slotEnqueueMs[slot] = clock.ElapsedMilliseconds;
                    pendingSlots.Enqueue(slot);
                    lastSubmit = DateTime.UtcNow;
                    if (needInputTokens > 0) { needInputTokens--; submitNow = true; }
                }
                submitted = true;
                if (submitNow) SubmitNextFrame();
                return slot;
            }
            finally
            {
                if (!submitted)
                {
                    lock (poolLock) if (slotRefs[slot] > 0) slotRefs[slot]--;
                }
            }
        }

        void DrawCursorOnTexture(IntPtr tex, Point cp)
        {
            if (!Bounds.Contains(cp)) return;
            var s1iid = IID_IDXGISurface1;
            if (Marshal.QueryInterface(tex, ref s1iid, out var s1) < 0) return;
            try
            {
                if (Fn<D_GetDC>(s1, 11)(s1, 0, out var hdc) < 0 || hdc == IntPtr.Zero) return;
                try
                {
                    var ci = new CURSORINFO { cbSize = Marshal.SizeOf(typeof(CURSORINFO)) };
                    if (GetCursorInfo(ref ci) && (ci.flags & 1) != 0 && ci.hCursor != IntPtr.Zero)
                    {
                        int hx = 0, hy = 0;
                        if (GetIconInfo(ci.hCursor, out var ii))
                        {
                            hx = ii.xHotspot; hy = ii.yHotspot;
                            if (ii.hbmMask != IntPtr.Zero) DeleteObject(ii.hbmMask);
                            if (ii.hbmColor != IntPtr.Zero) DeleteObject(ii.hbmColor);
                        }
                        DrawIconEx(hdc, cp.X - Bounds.X - hx, cp.Y - Bounds.Y - hy, ci.hCursor, 0, 0, 0, IntPtr.Zero, 3 /* DI_NORMAL */);
                    }
                }
                finally { Fn<D_RelDC>(s1, 12)(s1, IntPtr.Zero); }
            }
            finally { Marshal.Release(s1); }
        }

        /// <summary>Feeds a queued NV12 texture directly to the hardware H.264 MFT (zero CPU copy).</summary>
        void SubmitNextFrame()
        {
            lock (mftInLock)
            {
                if (stopping || Failed || mft == IntPtr.Zero) return;
                int slot;
                lock (poolLock)
                {
                    if (pendingSlots.Count == 0) return;
                    slot = pendingSlots.Dequeue();
                }

                if (Interlocked.Exchange(ref forceKey, 0) != 0)
                    SetCodecU32(CODECAPI_AVEncVideoForceKeyFrame, 1u);
                int pb = Interlocked.Exchange(ref pendingBitrate, 0);
                if (pb > 0 && pb != bitrate)
                {
                    if (SetCodecU32(CODECAPI_AVEncCommonMeanBitRate, (uint)pb) >= 0) bitrate = pb;
                }

                IntPtr buf = IntPtr.Zero, sample = IntPtr.Zero, buf2d = IntPtr.Zero;
                bool fed = false;
                try
                {
                    var tiid = IID_ID3D11Texture2D;
                    Check(MFCreateDXGISurfaceBuffer(ref tiid, nv12Pool[slot], 0, 0, out buf), "MFCreateDXGISurfaceBuffer");

                    // Setting current length from IMF2DBuffer::GetContiguousLength is required by Intel/NVIDIA MFTs
                    var b2iid = IID_IMF2DBuffer;
                    if (Marshal.QueryInterface(buf, ref b2iid, out buf2d) >= 0)
                    {
                        if (Fn<D_2DGetContigLen>(buf2d, 7)(buf2d, out uint len) >= 0 && len > 0)
                            Fn<D_BufSetLen>(buf, 6)(buf, len);
                    }

                    Check(MFCreateSample(out sample), "MFCreateSample");
                    Check(Fn<D_SampleAddBuf>(sample, 42)(sample, buf), "IMFSample::AddBuffer");
                    long t = frameNo * 10_000_000L / fps, d = 10_000_000L / fps;
                    frameNo++;
                    Fn<D_SampleSetI64>(sample, 36)(sample, t); // SetSampleTime
                    Fn<D_SampleSetI64>(sample, 38)(sample, d); // SetSampleDuration

                    int hr = Fn<D_MftProcIn>(mft, 24)(mft, 0, sample, 0);
                    if (hr == MF_E_NOTACCEPTING)
                    {
                        lock (poolLock) if (slotRefs[slot] > 0) slotRefs[slot]--;
                        return;
                    }
                    Check(hr, "ProcessInput");
                    fed = true;
                    lock (poolLock) inFlightSlots.Enqueue(slot);
                }
                finally
                {
                    if (!fed) { lock (poolLock) if (slotRefs[slot] > 0) slotRefs[slot]--; }
                    if (sample != IntPtr.Zero) Marshal.Release(sample);
                    if (buf2d != IntPtr.Zero) Marshal.Release(buf2d);
                    if (buf != IntPtr.Zero) Marshal.Release(buf);
                }
            }
        }

        void PullOutputFrame()
        {
            IntPtr s = IntPtr.Zero, b = IntPtr.Zero, got = IntPtr.Zero, contig = IntPtr.Zero;
            var db = EnsureBuf(ref outDataBuf, 32);
            for (int i = 0; i < 32; i += 8) Marshal.WriteInt64(db, i, 0);
            try
            {
                if (!providesSamples)
                {
                    Check(MFCreateSample(out s), "MFCreateSample(out)");
                    Check(MFCreateMemoryBuffer((uint)outSize, out b), "MFCreateMemoryBuffer(out)");
                    Check(Fn<D_SampleAddBuf>(s, 42)(s, b), "AddBuffer(out)");
                    Marshal.WriteIntPtr(db, 8, s); // pSample (x64 offset 8)
                }

                int hr = Fn<D_MftProcOut>(mft, 25)(mft, 0, 1, db, out _);
                if (hr == MF_E_TRANSFORM_NEED_MORE_INPUT) return;
                if (hr == MF_E_TRANSFORM_STREAM_CHANGE)
                {
                    if (Fn<D_MftGetAvailType>(mft, 14)(mft, 0, 0, out var nt) >= 0 && nt != IntPtr.Zero)
                    {
                        try { Check(Fn<D_MftSetType>(mft, 16)(mft, 0, nt, 0), "SetOutputType(stream change)"); }
                        finally { Marshal.Release(nt); }
                    }
                    UpdateOutputInfo();
                    seqHeader = ReadSequenceHeader();
                    inband = new byte[0];
                    return;
                }
                Check(hr, "ProcessOutput");

                got = providesSamples ? Marshal.ReadIntPtr(db, 8) : s;
                if (got != IntPtr.Zero)
                {
                    Check(Fn<D_SampleGetContig>(got, 41)(got, out contig), "ConvertToContiguousBuffer");
                    Check(Fn<D_BufLock>(contig, 3)(contig, out var p, out _, out uint len), "IMFMediaBuffer::Lock");
                    try
                    {
                        if (len > 0)
                        {
                            var raw = new byte[len];
                            Marshal.Copy(p, raw, 0, (int)len);
                            var frame = Hevc ? H264Encoder.WithHeadersHevc(raw, seqHeader, ref inband) : H264Encoder.WithHeaders(raw, seqHeader, ref inband);
                            // If consumer falls far behind, drop stale frames and force a clean keyframe
                            // instead of silently evicting a keyframe or referenced P-frame.
                            if (outq.Count >= 24)
                            {
                                while (outq.TryDequeue(out _)) { }
                                Interlocked.Exchange(ref droppedOutput, 1);
                                KeyFrame();
                            }
                            outq.Enqueue(frame);
                            try { outSig.Release(); } catch { }
                        }
                    }
                    finally { Fn<D_Void>(contig, 4)(contig); } // Unlock
                }

                lock (poolLock)
                {
                    if (inFlightSlots.Count > 0)
                    {
                        int doneSlot = inFlightSlots.Dequeue();
                        double dt = clock.ElapsedMilliseconds - slotEnqueueMs[doneSlot];
                        if (dt >= 0 && dt < 2000) EncMs = EncMs * 0.9 + dt * 0.1;
                        if (slotRefs[doneSlot] > 0) slotRefs[doneSlot]--;
                    }
                }
            }
            finally
            {
                var pEvt = Marshal.ReadIntPtr(db, 24);
                if (pEvt != IntPtr.Zero) Marshal.Release(pEvt);
                if (contig != IntPtr.Zero) Marshal.Release(contig);
                if (providesSamples && got != IntPtr.Zero) Marshal.Release(got);
                if (b != IntPtr.Zero) Marshal.Release(b);
                if (s != IntPtr.Zero) Marshal.Release(s);
            }
        }

        void EventLoop()
        {
            try
            {
                while (!stopping)
                {
                    // Block directly on the MFT event queue (0% idle CPU, zero polling jitter).
                    // Dispose() calls IMFShutdown::Shutdown() which unblocks GetEvent with MF_E_SHUTDOWN.
                    int hr = Fn<D_GetEvent>(eventGen, 3)(eventGen, 0, out var ev);
                    if (hr == MF_E_SHUTDOWN) break;
                    if (hr == MF_E_NO_EVENTS_AVAILABLE) continue;
                    Check(hr, "GetEvent");
                    try
                    {
                        Check(Fn<D_EvtGetType>(ev, 33)(ev, out uint evType), "GetType");
                        if (Fn<D_EvtGetStatus>(ev, 35)(ev, out int evStatus) >= 0 && evStatus < 0)
                            throw new InvalidOperationException($"MFT event {evType} status 0x{evStatus:X8}");

                        if (evType == METransformNeedInput)
                        {
                            bool submitNow = false;
                            lock (poolLock)
                            {
                                if (pendingSlots.Count > 0) submitNow = true;
                                else needInputTokens++;
                            }
                            if (submitNow) SubmitNextFrame();
                        }
                        else if (evType == METransformHaveOutput)
                        {
                            PullOutputFrame();
                        }
                        else if (evType == METransformDrainComplete)
                        {
                            if (stopping) break;
                        }
                    }
                    finally { Marshal.Release(ev); }
                }
            }
            catch (Exception e)
            {
                if (!stopping) { Error = e.Message; Failed = true; }
            }
            finally
            {
                try { outSig.Release(); } catch { }
            }
        }

        /// <summary>Updates encoder target bitrate dynamically via ICodecAPI on the next frame without reopening D3D11/MFT.</summary>
        public void SetBitrate(int newBitrate)
        {
            if (newBitrate > 0) Interlocked.Exchange(ref pendingBitrate, newBitrate);
        }

        /// <summary>Waits up to <paramref name="ms"/> for encoded Annex-B frames.</summary>
        public async Task<List<byte[]>> TakeAsync(int ms)
        {
            var list = new List<byte[]>();
            while (outq.TryDequeue(out var f)) list.Add(f);
            if (list.Count == 0 && !Failed && !stopping)
            {
                try { await outSig.WaitAsync(ms); } catch { }
                while (outq.TryDequeue(out var f)) list.Add(f);
            }
            while (outSig.CurrentCount > 0 && outSig.Wait(0)) { }
            return list;
        }

        public void Dispose()
        {
            stopping = true;
            lock (mftInLock)
            {
                try
                {
                    if (mft != IntPtr.Zero) Fn<D_MftProcMsg>(mft, 23)(mft, MFT_MESSAGE_COMMAND_FLUSH, IntPtr.Zero);
                }
                catch { }
                try
                {
                    if (shutdownIf != IntPtr.Zero) Fn<D_Void>(shutdownIf, 3)(shutdownIf);
                }
                catch { }
            }
            if (evtThread != null)
            {
                try { evtThread.Join(2000); } catch { }
                evtThread = null;
            }
            try { if (mft != IntPtr.Zero) Fn<D_MftProcMsg>(mft, 23)(mft, MFT_MESSAGE_NOTIFY_END_STREAMING, IntPtr.Zero); } catch { }

            Rel(ref shutdownIf);
            Rel(ref codecApi);
            Rel(ref eventGen);
            Rel(ref mft);
            Rel(ref devMgr);

            RelArr(ref vpOutViews);
            RelArr(ref nv12Pool);
            Rel(ref bgraCursor);
            Rel(ref staging);
            Rel(ref staging2);
            FreeBuf(ref mapBuf);
            Rel(ref bgraClean);
            Rel(ref vp);
            Rel(ref vpEnum);
            Rel(ref videoCtx1);
            Rel(ref videoCtx);
            Rel(ref videoDev);
            wc?.Dispose(); wc = null;
            Rel(ref context);
            Rel(ref device);
            if (dup != null) { dup.Release(); dup = null; }

            FreeBuf(ref texDesc);
            FreeBuf(ref ivdBuf);
            FreeBuf(ref vpStreamBuf);
            FreeBuf(ref outDataBuf);
            if (timerRaised) { timerRaised = false; try { timeEndPeriod(1); } catch { } }
            try { outSig.Dispose(); } catch { }
        }
    }
}
