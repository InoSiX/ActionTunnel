using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Threading.Tasks;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// 0.8.0: screen capture with DXGI Desktop Duplication, the way Windows' own remote tools
    /// capture. GDI (BitBlt / StretchBlt from the screen) reads the composed desktop back from
    /// the graphics card on every frame and scales it on the processor: 30-90 ms a frame on a
    /// large screen, which held the remote screen near 10 frames a second. Duplication hands
    /// over the desktop the card already composed (a copy on the card, then one read), and
    /// says when nothing changed. Run as SYSTEM (the remote-screen agent), it also captures the
    /// lock and sign-in screens, where GDI returns black.
    ///
    /// Everything runs on the capture thread (DeskThread), which follows the input desktop:
    /// duplication must be made there and is made again when the desktop switches (lock,
    /// UAC). Any failure returns null and the caller falls back to GDI.
    ///
    /// The COM calls go through the interfaces' function tables by slot number, so no
    /// wrapper library is needed.
    /// </summary>
    internal sealed class DxgiCapture : IDisposable
    {
        IntPtr device, context, dupl, staging;
        int texW, texH;
        Rectangle outRect;
        public string Error = "";
        public bool HasFrame;
        DateTime retryAfter = DateTime.MinValue;

        // ---------- function-table calls ----------
        static T Fn<T>(IntPtr obj, int slot) where T : Delegate => Marshal.GetDelegateForFunctionPointer<T>(Marshal.ReadIntPtr(Marshal.ReadIntPtr(obj), slot * IntPtr.Size));
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Idx(IntPtr self, int i, out IntPtr o);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Buf(IntPtr self, IntPtr buf);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Dup(IntPtr self, IntPtr dev, out IntPtr o);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Acq(IntPtr self, int ms, IntPtr info, out IntPtr res);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Void(IntPtr self);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_DescV(IntPtr self, IntPtr desc);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Tex(IntPtr self, IntPtr desc, IntPtr init, out IntPtr tex);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_Copy(IntPtr self, IntPtr dst, IntPtr src);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Map(IntPtr self, IntPtr res, int sub, int type, int flags, IntPtr mapped);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_Unmap(IntPtr self, IntPtr res, int sub);

        [DllImport("dxgi.dll")] static extern int CreateDXGIFactory1(ref Guid iid, out IntPtr factory);
        [DllImport("d3d11.dll")] static extern int D3D11CreateDevice(IntPtr adapter, int driverType, IntPtr soft, uint flags, IntPtr levels, int nLevels, int sdk, out IntPtr device, out int level, out IntPtr context);

        static readonly Guid IID_IDXGIFactory1 = new Guid("770aae78-f26f-4dba-a829-253c83d1b387");
        static readonly Guid IID_IDXGIOutput1 = new Guid("00cd7c6c-7d93-4c25-8c4d-2b5e4b3fcd8d");
        static readonly Guid IID_ID3D11Texture2D = new Guid("6f15aaf2-d208-4e89-9ab4-489535d34f9c");

        const int WAIT_TIMEOUT = unchecked((int)0x887A0027), ACCESS_LOST = unchecked((int)0x887A0026);

        static void Rel(ref IntPtr p) { if (p != IntPtr.Zero) { Marshal.Release(p); p = IntPtr.Zero; } }

        void Reset()
        {
            Rel(ref staging); Rel(ref dupl); Rel(ref context); Rel(ref device);
            HasFrame = false; texW = texH = 0;
        }

        /// <summary>Sets up duplication of the output that shows <paramref name="screen"/>.</summary>
        bool Open(Rectangle screen)
        {
            Reset();
            IntPtr factory = IntPtr.Zero;
            try
            {
                var iid = IID_IDXGIFactory1;
                int hr = CreateDXGIFactory1(ref iid, out factory);
                if (hr < 0) { Error = $"DXGI factory 0x{hr:X8}"; return false; }
                var desc = Marshal.AllocHGlobal(128);
                try
                {
                    for (int a = 0; ; a++)
                    {
                        if (Fn<D_Idx>(factory, 12)(factory, a, out var adapter) < 0) break; // EnumAdapters1
                        try
                        {
                            for (int o = 0; ; o++)
                            {
                                if (Fn<D_Idx>(adapter, 7)(adapter, o, out var output) < 0) break; // EnumOutputs
                                try
                                {
                                    if (Fn<D_Buf>(output, 7)(output, desc) < 0) continue; // GetDesc
                                    var r = Rectangle.FromLTRB(Marshal.ReadInt32(desc, 64), Marshal.ReadInt32(desc, 68), Marshal.ReadInt32(desc, 72), Marshal.ReadInt32(desc, 76));
                                    int rot = Marshal.ReadInt32(desc, 84);
                                    if (r != screen) continue;
                                    if (rot > 1) { Error = "the screen is rotated"; return false; } // GDI handles rotation
                                    // D3D_DRIVER_TYPE_UNKNOWN with this adapter; BGRA support
                                    hr = D3D11CreateDevice(adapter, 0, IntPtr.Zero, 0x20, IntPtr.Zero, 0, 7, out device, out _, out context);
                                    if (hr < 0) { Error = $"Direct3D device 0x{hr:X8}"; return false; }
                                    var o1iid = IID_IDXGIOutput1;
                                    if (Marshal.QueryInterface(output, ref o1iid, out var out1) < 0) { Error = "no IDXGIOutput1 (Windows 7?)"; return false; }
                                    try
                                    {
                                        hr = Fn<D_Dup>(out1, 22)(out1, device, out dupl); // DuplicateOutput
                                        if (hr < 0) { Error = $"DuplicateOutput 0x{hr:X8}" + (hr == unchecked((int)0x80070005) ? " (access denied: the secure desktop needs the SYSTEM agent)" : ""); Reset(); return false; }
                                    }
                                    finally { Marshal.Release(out1); }
                                    outRect = r;
                                    Error = "";
                                    return true;
                                }
                                finally { Marshal.Release(output); }
                            }
                        }
                        finally { Marshal.Release(adapter); }
                    }
                }
                finally { Marshal.FreeHGlobal(desc); }
                Error = "no graphics output shows this screen";
                return false;
            }
            catch (Exception e) { Error = e.Message; Reset(); return false; }
            finally { if (factory != IntPtr.Zero) Marshal.Release(factory); }
        }

        /// <summary>
        /// Takes the newest desktop picture into the staging copy. Returns 1 when it changed,
        /// 0 when it did not, -1 when duplication cannot be used now (use GDI).
        /// </summary>
        public int Acquire(Rectangle screen)
        {
            if (dupl == IntPtr.Zero || outRect != screen)
            {
                if (DateTime.UtcNow < retryAfter) return -1;
                if (!Open(screen)) { retryAfter = DateTime.UtcNow.AddSeconds(3); return -1; }
            }
            var info = Marshal.AllocHGlobal(64);
            try
            {
                int hr = Fn<D_Acq>(dupl, 8)(dupl, 0, info, out var res); // AcquireNextFrame
                if (hr == WAIT_TIMEOUT) return HasFrame ? 0 : -1;
                if (hr == ACCESS_LOST || hr < 0) { Error = hr == ACCESS_LOST ? "desktop switched" : $"AcquireNextFrame 0x{hr:X8}"; Reset(); return -1; }
                try
                {
                    long lastPresent = Marshal.ReadInt64(info, 0);
                    if (lastPresent == 0 && HasFrame) return 0; // only the pointer moved
                    var tiid = IID_ID3D11Texture2D;
                    if (Marshal.QueryInterface(res, ref tiid, out var tex) < 0) return -1;
                    try
                    {
                        if (staging == IntPtr.Zero)
                        {
                            var d = Marshal.AllocHGlobal(44);
                            try
                            {
                                Fn<D_DescV>(tex, 10)(tex, d); // ID3D11Texture2D::GetDesc
                                texW = Marshal.ReadInt32(d, 0); texH = Marshal.ReadInt32(d, 4);
                                Marshal.WriteInt32(d, 8, 1);  // MipLevels
                                Marshal.WriteInt32(d, 12, 1); // ArraySize
                                Marshal.WriteInt32(d, 20, 1); Marshal.WriteInt32(d, 24, 0); // SampleDesc
                                Marshal.WriteInt32(d, 28, 3); // D3D11_USAGE_STAGING
                                Marshal.WriteInt32(d, 32, 0); // BindFlags
                                Marshal.WriteInt32(d, 36, 0x20000); // D3D11_CPU_ACCESS_READ
                                Marshal.WriteInt32(d, 40, 0); // MiscFlags
                                hr = Fn<D_Tex>(device, 5)(device, d, IntPtr.Zero, out staging); // CreateTexture2D
                                if (hr < 0) { Error = $"CreateTexture2D 0x{hr:X8}"; staging = IntPtr.Zero; return -1; }
                            }
                            finally { Marshal.FreeHGlobal(d); }
                        }
                        Fn<D_Copy>(context, 47)(context, staging, tex); // CopyResource
                        HasFrame = true;
                        return 1;
                    }
                    finally { Marshal.Release(tex); }
                }
                finally
                {
                    Marshal.Release(res);
                    Fn<D_Void>(dupl, 14)(dupl); // ReleaseFrame
                }
            }
            catch (Exception e) { Error = e.Message; Reset(); return -1; }
            finally { Marshal.FreeHGlobal(info); }
        }

        /// <summary>The last picture, scaled to w × h (an area average, so text stays legible).</summary>
        public unsafe Bitmap Read(int w, int h)
        {
            if (!HasFrame || staging == IntPtr.Zero) return null;
            var m = Marshal.AllocHGlobal(16);
            try
            {
                int hr = Fn<D_Map>(context, 14)(context, staging, 0, 1, 0, m); // Map, D3D11_MAP_READ
                if (hr < 0) { Error = $"Map 0x{hr:X8}"; return null; }
                try
                {
                    byte* src = (byte*)Marshal.ReadIntPtr(m, 0);
                    int pitch = Marshal.ReadInt32(m, 8);
                    var bmp = new Bitmap(w, h, PixelFormat.Format32bppRgb);
                    var bd = bmp.LockBits(new Rectangle(0, 0, w, h), ImageLockMode.WriteOnly, PixelFormat.Format32bppRgb);
                    try { Scale(src, pitch, texW, texH, (byte*)bd.Scan0, bd.Stride, w, h); }
                    finally { bmp.UnlockBits(bd); }
                    return bmp;
                }
                finally { Fn<D_Unmap>(context, 15)(context, staging, 0); }
            }
            catch (Exception e) { Error = e.Message; return null; }
            finally { Marshal.FreeHGlobal(m); }
        }

        /// <summary>Box filter: each picture pixel is the average of the screen pixels it covers. Rows run in parallel.</summary>
        static unsafe void Scale(byte* src, int sp, int sw, int sh, byte* dst, int dp, int dw, int dh)
        {
            if (dw == sw && dh == sh)
            {
                long s0 = (long)src, d0 = (long)dst;
                Parallel.For(0, dh, y => Buffer.MemoryCopy((byte*)s0 + (long)y * sp, (byte*)d0 + (long)y * dp, dp, dw * 4));
                return;
            }
            var x0 = new int[dw]; var x1 = new int[dw];
            for (int x = 0; x < dw; x++) { x0[x] = (int)((long)x * sw / dw); x1[x] = Math.Max(x0[x] + 1, (int)((long)(x + 1) * sw / dw)); }
            long sa = (long)src, da = (long)dst;
            Parallel.For(0, dh, y =>
            {
                byte* s = (byte*)sa; byte* drow = (byte*)da + (long)y * dp;
                int y0 = (int)((long)y * sh / dh), y1 = Math.Max(y0 + 1, (int)((long)(y + 1) * sh / dh));
                for (int x = 0; x < dw; x++)
                {
                    int b = 0, g = 0, r = 0, n = 0;
                    for (int yy = y0; yy < y1; yy++)
                    {
                        byte* p = s + (long)yy * sp + x0[x] * 4;
                        for (int xx = x0[x]; xx < x1[x]; xx++, p += 4) { b += p[0]; g += p[1]; r += p[2]; n++; }
                    }
                    byte* q = drow + x * 4;
                    q[0] = (byte)(b / n); q[1] = (byte)(g / n); q[2] = (byte)(r / n); q[3] = 255;
                }
            });
        }

        public void Dispose() => Reset();
    }
}
