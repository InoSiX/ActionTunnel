using System;
using System.Drawing;
using System.Runtime.InteropServices;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// After 1.0.3, raw mode: the same Desktop Duplication and video processor as the H.264
    /// path (scaled and turned into NV12 on the graphics chip), then read back once into
    /// memory for an encoder that runs on the processor (VP9, AV1, VP8).
    /// </summary>
    internal sealed partial class ZeroCopyH264
    {
        bool Raw;
        IntPtr staging, mapBuf;
        byte[] lastRaw;
        bool rawFresh;

        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_MapTex(IntPtr self, IntPtr res, int sub, int type, int flags, IntPtr mapped);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_UnmapTex(IntPtr self, IntPtr res, int sub);

        public static ZeroCopyH264 OpenRaw(Rectangle bounds, int monitor, int dstW, int dstH, int fps, bool drawCursor, out string why)
        {
            why = "";
            if (monitor < 0) { why = "all screens mode uses software capture"; return null; }
            var zc = new ZeroCopyH264
            {
                Raw = true, W = Math.Max(2, dstW & ~1), H = Math.Max(2, dstH & ~1), Monitor = monitor, Bounds = bounds,
                DrawCursor = drawCursor, fps = Math.Max(1, Math.Min(60, fps))
            };
            try { zc.Init(bounds); return zc; }
            catch (Exception e) { why = e.Message; zc.Dispose(); return null; }
        }

        /// <summary>The picture of the last <see cref="Capture"/> (NV12), once; null when there is no new one.</summary>
        public byte[] TakeRaw()
        {
            if (!rawFresh) return null;
            rawFresh = false;
            return lastRaw;
        }

        void InitStaging()
        {
            var td = Marshal.AllocHGlobal(44);
            try
            {
                FillTexDesc(td, W, H, 103, 3 /* STAGING */, 0, 0x20000 /* CPU_ACCESS_READ */, 0);
                Check(Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out staging), "CreateTexture2D(staging NV12)");
            }
            finally { Marshal.FreeHGlobal(td); }
        }

        void ReadBack(IntPtr tex)
        {
            Fn<D_Copy>(context, 47)(context, staging, tex); // CopyResource
            var m = EnsureBuf(ref mapBuf, 16);
            Check(Fn<D_MapTex>(context, 14)(context, staging, 0, 1 /* MAP_READ */, 0, m), "Map(NV12)");
            try
            {
                var data = Marshal.ReadIntPtr(m, 0);
                int pitch = Marshal.ReadInt32(m, IntPtr.Size);
                // a fresh array each time: the encoder's writer thread may still hold the last one
                var buf = new byte[W * H * 3 / 2];
                for (int y = 0; y < H + H / 2; y++) Marshal.Copy(data + y * pitch, buf, y * W, W);
                lastRaw = buf; rawFresh = true;
            }
            finally { Fn<D_UnmapTex>(context, 15)(context, staging, 0); }
        }
    }
}
