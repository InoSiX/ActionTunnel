using System;
using System.Runtime.InteropServices;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// One window's own picture (Windows.Graphics.Capture, Windows 10 1903 or newer), as browsers
    /// share a window: what covers it is not in it. A minimised window draws nothing. Called
    /// through the raw WinRT ABI, like the rest of the capture code; it takes and gives Direct3D 11
    /// objects of the caller's device, so a frame goes to the encoder without leaving the graphics
    /// card. Not available to the SYSTEM account: the tray app runs it.
    /// </summary>
    internal sealed class WindowCapture : IDisposable
    {
        [StructLayout(LayoutKind.Sequential)] struct SizeInt32 { public int W, H; }
        [StructLayout(LayoutKind.Sequential)] struct RECT { public int L, T, R, B; }
        [DllImport("dwmapi.dll")] static extern int DwmGetWindowAttribute(IntPtr h, int attr, out RECT r, int size);

        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_ForWindow(IntPtr self, IntPtr hwnd, ref Guid iid, out IntPtr item);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Size(IntPtr self, out SizeInt32 size);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_CreatePool(IntPtr self, IntPtr device, int format, int buffers, SizeInt32 size, out IntPtr pool);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Out(IntPtr self, out IntPtr o);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Session(IntPtr self, IntPtr item, out IntPtr session);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Do(IntPtr self);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Bool(IntPtr self, byte value);
        [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Iface(IntPtr self, ref Guid iid, out IntPtr o);

        [DllImport("d3d11.dll")] static extern int CreateDirect3D11DeviceFromDXGIDevice(IntPtr dxgiDevice, out IntPtr inspectable);
        [DllImport("combase.dll", CharSet = CharSet.Unicode)] static extern int WindowsCreateString(string s, int length, out IntPtr h);
        [DllImport("combase.dll")] static extern int WindowsDeleteString(IntPtr h);
        [DllImport("combase.dll")] static extern int RoGetActivationFactory(IntPtr classId, ref Guid iid, out IntPtr factory);

        static T Fn<T>(IntPtr obj, int slot) where T : Delegate => Marshal.GetDelegateForFunctionPointer<T>(Marshal.ReadIntPtr(Marshal.ReadIntPtr(obj), slot * IntPtr.Size));
        static void Check(int hr, string what) { if (hr < 0) throw new InvalidOperationException($"{what} 0x{hr:X8}"); }
        static void Rel(ref IntPtr p) { if (p != IntPtr.Zero) { Marshal.Release(p); p = IntPtr.Zero; } }
        static IntPtr As(IntPtr o, string iid)
        {
            var g = new Guid(iid);
            return Marshal.QueryInterface(o, ref g, out var r) >= 0 ? r : IntPtr.Zero;
        }
        static IntPtr Factory(string name, string iid)
        {
            Check(WindowsCreateString(name, name.Length, out var h), "WindowsCreateString");
            try { var g = new Guid(iid); Check(RoGetActivationFactory(h, ref g, out var f), name); return f; }
            finally { WindowsDeleteString(h); }
        }

        IntPtr item, pool, session, winrtDevice, frame, surface;

        /// <summary>The window's size as captured, fixed for this capture.</summary>
        public int Width { get; private set; }
        public int Height { get; private set; }
        /// <summary>The window changed size: open another capture.</summary>
        public bool Resized { get; private set; }

        public WindowCapture(long hwnd, IntPtr d3dDevice, bool cursor)
        {
            IntPtr interop = IntPtr.Zero, dxgi = IntPtr.Zero, statics = IntPtr.Zero;
            try
            {
                interop = Factory("Windows.Graphics.Capture.GraphicsCaptureItem", "3628e81b-3cac-4c60-b7f4-23ce0e0c3356");
                var itemId = new Guid("79c3f95b-31f7-4ec2-a464-632ef5d30760");
                Check(Fn<D_ForWindow>(interop, 3)(interop, new IntPtr(hwnd), ref itemId, out item), "this window cannot be captured");
                Check(Fn<D_Size>(item, 7)(item, out var size), "window size");
                // a maximized window's item counts its invisible border, which the frames leave out:
                // sized to the visible frame, or every frame looks like a change of size
                if (DwmGetWindowAttribute(new IntPtr(hwnd), 9, out var vis, 16) == 0 && vis.R - vis.L >= 16 && vis.B - vis.T >= 16) { size.W = vis.R - vis.L; size.H = vis.B - vis.T; }
                Width = size.W; Height = size.H;
                if (Width < 16 || Height < 16) throw new InvalidOperationException("the window is too small");
                dxgi = As(d3dDevice, "54ec77fa-1377-44e6-8c32-88fd5f44c84c"); // IDXGIDevice
                Check(CreateDirect3D11DeviceFromDXGIDevice(dxgi, out winrtDevice), "WinRT device");
                statics = Factory("Windows.Graphics.Capture.Direct3D11CaptureFramePool", "589b103f-6bbc-5df5-a991-02e28b3b66d5");
                Check(Fn<D_CreatePool>(statics, 6)(statics, winrtDevice, 87 /* BGRA8 */, 2, size, out pool), "frame pool");
                Check(Fn<D_Session>(pool, 10)(pool, item, out session), "capture session");
                var s2 = As(session, "2c39ae40-7d2e-5044-804e-8b6799d4cf9e");
                if (s2 != IntPtr.Zero) { Fn<D_Bool>(s2, 7)(s2, (byte)(cursor ? 1 : 0)); Marshal.Release(s2); }
                // the yellow frame round the window goes where Windows allows it (Windows 11)
                var s3 = As(session, "f2cdd966-22ae-5ea1-9596-3a289344c3be");
                if (s3 != IntPtr.Zero) { Fn<D_Bool>(s3, 7)(s3, 0); Marshal.Release(s3); }
                Check(Fn<D_Do>(session, 6)(session), "start of the capture");
            }
            catch { Dispose(); throw; }
            finally { Rel(ref interop); Rel(ref dxgi); Rel(ref statics); }
        }

        /// <summary>
        /// The newest frame's texture (ID3D11Texture2D, the caller releases it), or zero when the
        /// window has drawn nothing new. It stays valid until the next call.
        /// </summary>
        public IntPtr Next()
        {
            IntPtr newest = IntPtr.Zero;
            while (Fn<D_Out>(pool, 7)(pool, out var f) >= 0 && f != IntPtr.Zero) // TryGetNextFrame
            {
                Close(ref newest);
                newest = f;
            }
            if (newest == IntPtr.Zero) return IntPtr.Zero;
            Close(ref surface);
            Close(ref frame);
            frame = newest;
            if (Fn<D_Size>(frame, 8)(frame, out var size) >= 0 && (size.W != Width || size.H != Height)) { Resized = true; return IntPtr.Zero; }
            Check(Fn<D_Out>(frame, 6)(frame, out surface), "frame surface");
            var access = As(surface, "a9b3d012-3df2-4ee3-b8d1-8695f457d3c1"); // IDirect3DDxgiInterfaceAccess
            if (access == IntPtr.Zero) return IntPtr.Zero;
            try
            {
                var tex = new Guid("6f15aaf2-d208-4e89-9ab4-489535d34f9c");
                Check(Fn<D_Iface>(access, 3)(access, ref tex, out var t), "frame texture");
                return t;
            }
            finally { Marshal.Release(access); }
        }

        /// <summary>IClosable.Close, then the reference goes.</summary>
        static void Close(ref IntPtr o)
        {
            if (o == IntPtr.Zero) return;
            var c = As(o, "30d5a829-7fa4-4026-83bb-d75bae4ea99e");
            if (c != IntPtr.Zero) { Fn<D_Do>(c, 6)(c); Marshal.Release(c); }
            Rel(ref o);
        }

        public void Dispose()
        {
            Close(ref surface);
            Close(ref frame);
            Close(ref session);
            Close(ref pool);
            Rel(ref item);
            Close(ref winrtDevice);
        }
    }
}
