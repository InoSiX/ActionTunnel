using System;
using System.Drawing;
using System.Runtime.InteropServices;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// After 1.0.3, raw mode: the same Desktop Duplication and video processor as the H.264
    /// path (scaled and turned into NV12 on the graphics chip), then read back once into
    /// memory for an encoder that runs on the processor (VP9, AV1, VP8). The read back runs one
    /// picture behind, so it does not wait for the graphics chip to finish the newest one.
    /// </summary>
    internal sealed partial class ZeroCopyH264
    {
        bool Raw;
        IntPtr staging, staging2, mapBuf;
        bool waiting; int slotNow;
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
                Raw = true, W = Math.Max(2, dstW & ~1), H = Math.Max(2, dstH & ~1), Monitor = monitor, Bounds = bounds, Crop = bounds,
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
                Check(Fn<D_Tex>(device, 5)(device, td, IntPtr.Zero, out staging2), "CreateTexture2D(staging NV12 2)");
            }
            finally { Marshal.FreeHGlobal(td); }
        }

        void ReadBack(IntPtr tex)
        {
            // the copy of the last picture is finished by now, so mapping it does not wait
            var into = slotNow == 0 ? staging : staging2;
            var last = slotNow == 0 ? staging2 : staging;
            Fn<D_Copy>(context, 47)(context, into, tex);
            Fn<D_VoidNoRet>(context, 111)(context); // Flush
            if (waiting) MapOut(last);
            waiting = true; slotNow ^= 1;
        }

        /// <summary>The screen stopped changing: hand out the picture still waiting.</summary>
        public void FlushRaw()
        {
            if (!waiting) return;
            waiting = false;
            MapOut(slotNow == 0 ? staging2 : staging);
        }

        void MapOut(IntPtr stage)
        {
            var m = EnsureBuf(ref mapBuf, 16);
            Check(Fn<D_MapTex>(context, 14)(context, stage, 0, 1 /* MAP_READ */, 0, m), "Map(NV12)");
            try
            {
                var data = Marshal.ReadIntPtr(m, 0);
                int pitch = Marshal.ReadInt32(m, IntPtr.Size);
                // a fresh array each time: the encoder's writer thread may still hold the last one
                var buf = new byte[W * H * 3 / 2];
                for (int y = 0; y < H + H / 2; y++) Marshal.Copy(data + y * pitch, buf, y * W, W);
                lastRaw = buf; rawFresh = true;
            }
            finally { Fn<D_UnmapTex>(context, 15)(context, stage, 0); }
        }
    }
}
