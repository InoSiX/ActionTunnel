using System;
using System.Linq;
using System.Collections.Generic;
using System.Drawing;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace ActionTunnel.Desktop
{
    /// <summary>
    /// Windows lets one process duplicate a screen only once (a second DuplicateOutput fails
    /// with E_INVALIDARG), so everyone watching the same screen shares one Desktop Duplication
    /// and its D3D11 device. Each viewer keeps its own video processor and encoder (H.265 or
    /// H.264, whatever their browser takes) and copies the newest picture from here.
    /// </summary>
    internal sealed partial class ZeroCopyH264
    {
        sealed class SharedDup
        {
            static readonly Dictionary<Rectangle, SharedDup> all = new Dictionary<Rectangle, SharedDup>();
            /// <summary>Longest one viewer waits for a new picture while others share the screen.</summary>
            const int SharedWaitMs = 4;

            /// <summary>One device per graphics card, so the screens' pictures can be put together.</summary>
            sealed class Gpu { public IntPtr Device, Context; public int Users; }
            static readonly Dictionary<long, Gpu> gpus = new Dictionary<long, Gpu>(); // guarded by "all"
            Gpu gpu;

            // "All screens": the screens' own duplications, drawn into one picture on the card
            SharedDup[] parts;
            long[] partSeen;
            bool[] partDrawn;
            bool dirty;
            readonly System.Diagnostics.Stopwatch age = System.Diagnostics.Stopwatch.StartNew();
            [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate void D_CopyAt(IntPtr self, IntPtr dst, int dstSub, int x, int y, int z, IntPtr src, int srcSub, IntPtr box);
            [UnmanagedFunctionPointer(CallingConvention.StdCall)] delegate int D_Removed(IntPtr self);

            readonly object sync = new object();
            readonly Rectangle screen;
            IntPtr dupl, latest, info, desc;
            int users;      // guarded by "all"
            long serial;    // counts the pictures put into Latest
            volatile bool dead;

            public IntPtr Device, Context;
            public long AdapterLuid;
            /// <summary>The newest picture of the screen (BGRA, full size).</summary>
            public IntPtr Latest => latest;
            public string Error { get; private set; } = "";

            SharedDup(Rectangle screen) { this.screen = screen; }

            /// <summary>
            /// The duplication of this screen, opened on the first use. Call on DeskThread.
            /// Without <paramref name="duplicate"/> (a window is shared, which has its own
            /// picture) only a device on the screen's adapter, for this viewer alone.
            /// </summary>
            public static SharedDup Open(Rectangle screen, bool duplicate)
            {
                if (!duplicate)
                {
                    var own = new SharedDup(screen) { users = 1 };
                    try { own.Init(false); }
                    catch { own.Free(); throw; }
                    return own;
                }
                lock (all)
                {
                    if (all.TryGetValue(screen, out var have) && !have.dead) { have.users++; return have; }
                    var s = new SharedDup(screen);
                    try
                    {
                        // more than one screen and this is not one of them: those inside it together
                        if (Screen.AllScreens.Length > 1 && !Screen.AllScreens.Any(x => x.Bounds == screen) &&
                            Screen.AllScreens.Count(x => screen.Contains(x.Bounds)) > 1) s.InitAll();
                        else s.Init(true);
                    }
                    catch { s.Free(); throw; }
                    s.users = 1;
                    all[screen] = s;
                    return s;
                }
            }

            public void Release()
            {
                lock (all)
                {
                    if (--users > 0) return;
                    if (all.TryGetValue(screen, out var cur) && cur == this) all.Remove(screen);
                    Free();
                }
            }

            /// <summary>
            /// 1 when <see cref="Latest"/> holds a picture this viewer has not had yet (someone
            /// joining a still screen gets the last one at once), 0 when nothing new, -1 when
            /// the duplication is lost and has to be opened again.
            /// </summary>
            public int Next(ref long seen, int waitMs)
            {
                lock (sync)
                {
                    if (dead) return -1;
                    if (serial != seen) { seen = serial; return 1; }
                    if (parts != null) return NextAll(ref seen, waitMs);
                    if (users > 1) waitMs = Math.Min(waitMs, SharedWaitMs);
                    int hr = Fn<D_Acq>(dupl, 8)(dupl, Math.Max(0, waitMs), info, out var res); // AcquireNextFrame
                    if (hr == WAIT_TIMEOUT) return 0;
                    if (hr < 0) return Lost(hr == ACCESS_LOST ? "desktop switched" : $"AcquireNextFrame 0x{hr:X8}");
                    try
                    {
                        // a pointer-only update carries no new picture (and before the first real
                        // one its texture was never drawn: black)
                        if (Marshal.ReadInt64(info, 0) == 0) return 0;
                        var tiid = IID_ID3D11Texture2D;
                        if (Marshal.QueryInterface(res, ref tiid, out var tex) < 0) return Lost("no texture in the frame");
                        try
                        {
                            Fn<D_DescV>(tex, 10)(tex, desc);
                            int w = Marshal.ReadInt32(desc, 0), h = Marshal.ReadInt32(desc, 4), fmt = Marshal.ReadInt32(desc, 16);
                            if (fmt != 87) return Lost($"unsupported DXGI format {fmt}");
                            if (w != screen.Width || h != screen.Height) return Lost("desktop resolution changed");
                            Fn<D_Copy>(Context, 47)(Context, latest, tex);
                        }
                        finally { Marshal.Release(tex); }
                        seen = ++serial;
                        return 1;
                    }
                    finally
                    {
                        Marshal.Release(res);
                        if (dupl != IntPtr.Zero) Fn<D_Void>(dupl, 14)(dupl); // ReleaseFrame
                    }
                }
            }

            int NextAll(ref long seen, int waitMs)
            {
                if (users > 1) waitMs = Math.Min(waitMs, SharedWaitMs);
                var t = System.Diagnostics.Stopwatch.StartNew();
                while (true)
                {
                    bool complete = true;
                    for (int i = 0; i < parts.Length; i++)
                    {
                        var p = parts[i];
                        int got = p.Next(ref partSeen[i], 0);
                        if (got < 0) return Lost(p.Error);
                        if (got > 0)
                        {
                            Fn<D_CopyAt>(Context, 46)(Context, latest, 0, p.screen.X - screen.X, p.screen.Y - screen.Y, 0, p.latest, 0, IntPtr.Zero); // CopySubresourceRegion
                            partDrawn[i] = dirty = true;
                        }
                        complete &= partDrawn[i];
                    }
                    // the first picture waits (a second at most) until every screen is in it
                    if (dirty && (complete || age.ElapsedMilliseconds > 1000))
                    {
                        dirty = false;
                        seen = ++serial;
                        return 1;
                    }
                    if (t.ElapsedMilliseconds >= waitMs) return 0;
                    System.Threading.Thread.Sleep(1);
                }
            }

            void InitAll()
            {
                var screens = Screen.AllScreens.Where(x => screen.Contains(x.Bounds)).ToArray();
                parts = new SharedDup[screens.Length];
                partSeen = new long[screens.Length];
                partDrawn = new bool[screens.Length];
                for (int i = 0; i < screens.Length; i++)
                {
                    parts[i] = Open(screens[i].Bounds, true);
                    if (parts[i].AdapterLuid != parts[0].AdapterLuid) throw new InvalidOperationException("the screens are on different graphics cards");
                }
                Device = parts[0].Device; Context = parts[0].Context; AdapterLuid = parts[0].AdapterLuid;
                Marshal.AddRef(Device); Marshal.AddRef(Context);
                var d = Marshal.AllocHGlobal(44);
                try
                {
                    FillTexDesc(d, screen.Width, screen.Height, 87, 0, 0x28, 0, 0);
                    Check(Fn<D_Tex>(Device, 5)(Device, d, IntPtr.Zero, out latest), "CreateTexture2D(all screens)");
                }
                finally { Marshal.FreeHGlobal(d); }
            }

            // the duplication goes at once, so whoever reopens first can make a new one (the
            // device stays until the last viewer of the lost one has let go)
            int Lost(string why)
            {
                Error = why;
                dead = true;
                Rel(ref dupl);
                return -1;
            }

            void Free()
            {
                lock (sync)
                {
                    dead = true;
                    Rel(ref dupl);
                    Rel(ref latest);
                    Rel(ref Context);
                    Rel(ref Device);
                    lock (all)
                    {
                        if (parts != null) { foreach (var p in parts) p?.Release(); parts = null; }
                        if (gpu != null && --gpu.Users == 0)
                        {
                            Rel(ref gpu.Context); Rel(ref gpu.Device);
                            if (gpus.TryGetValue(AdapterLuid, out var cur) && cur == gpu) gpus.Remove(AdapterLuid);
                        }
                        gpu = null;
                    }
                    FreeBuf(ref info);
                    FreeBuf(ref desc);
                }
            }

            void Init(bool duplicate)
            {
                IntPtr factory = IntPtr.Zero;
                var outDesc = Marshal.AllocHGlobal(128);
                var adapDesc = Marshal.AllocHGlobal(320);
                try
                {
                    var fiid = IID_IDXGIFactory1;
                    Check(CreateDXGIFactory1(ref fiid, out factory), "CreateDXGIFactory1");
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
                                    if (Fn<D_Buf>(output, 7)(output, outDesc) < 0) continue; // GetDesc
                                    var r = Rectangle.FromLTRB(
                                        Marshal.ReadInt32(outDesc, 64), Marshal.ReadInt32(outDesc, 68),
                                        Marshal.ReadInt32(outDesc, 72), Marshal.ReadInt32(outDesc, 76));
                                    if (r != screen) continue;
                                    int rot = Marshal.ReadInt32(outDesc, 84);
                                    if (rot > 1) throw new InvalidOperationException("the screen is rotated");

                                    // Adapter LUID so MFTEnumEx picks the matching GPU on multi-GPU PCs
                                    if (Fn<D_Buf>(adapter, 8)(adapter, adapDesc) >= 0) // IDXGIAdapter::GetDesc
                                        AdapterLuid = Marshal.ReadInt64(adapDesc, 296);

                                    int hr;
                                    // a screen's device is the card's one; a window's viewer has its own
                                    if (duplicate && gpus.TryGetValue(AdapterLuid, out var g) && Fn<D_Removed>(g.Device, 39)(g.Device) >= 0)
                                    {
                                        gpu = g; g.Users++;
                                        Device = g.Device; Context = g.Context;
                                        Marshal.AddRef(Device); Marshal.AddRef(Context);
                                    }
                                    else
                                    {
                                    // D3D11_CREATE_DEVICE_BGRA_SUPPORT (0x20) | D3D11_CREATE_DEVICE_VIDEO_SUPPORT (0x800)
                                    hr = D3D11CreateDevice(adapter, 0, IntPtr.Zero, 0x820, IntPtr.Zero, 0, 7, out Device, out _, out Context);
                                    if (hr < 0) hr = D3D11CreateDevice(adapter, 0, IntPtr.Zero, 0x20, IntPtr.Zero, 0, 7, out Device, out _, out Context);
                                    Check(hr, "D3D11CreateDevice");

                                    // Protect the immediate context: every viewer's DeskThread and MFT thread use it
                                    var mtiid = IID_ID3D10Multithread;
                                    if (Marshal.QueryInterface(Device, ref mtiid, out var mt) >= 0)
                                    {
                                        try { Fn<D_SetBool>(mt, 5)(mt, 1); } // SetMultithreadProtected(TRUE)
                                        finally { Marshal.Release(mt); }
                                    }

                                    if (duplicate)
                                    {
                                        gpu = gpus[AdapterLuid] = new Gpu { Device = Device, Context = Context, Users = 1 };
                                        Marshal.AddRef(Device); Marshal.AddRef(Context);
                                    }
                                    }

                                    if (!duplicate) return;
                                    var o1iid = IID_IDXGIOutput1;
                                    Check(Marshal.QueryInterface(output, ref o1iid, out var out1), "IDXGIOutput1");
                                    try
                                    {
                                        hr = Fn<D_Dup>(out1, 22)(out1, Device, out dupl); // DuplicateOutput
                                        if (hr == unchecked((int)0x80070005))
                                            throw new InvalidOperationException("DuplicateOutput access denied (secure desktop needs SYSTEM agent)");
                                        Check(hr, "DuplicateOutput");
                                    }
                                    finally { Marshal.Release(out1); }

                                    info = Marshal.AllocHGlobal(64);
                                    desc = Marshal.AllocHGlobal(44);
                                    FillTexDesc(desc, screen.Width, screen.Height, 87, 0, 0x28, 0, 0);
                                    Check(Fn<D_Tex>(Device, 5)(Device, desc, IntPtr.Zero, out latest), "CreateTexture2D(shared BGRA)");
                                    return;
                                }
                                finally { Marshal.Release(output); }
                            }
                        }
                        finally { Marshal.Release(adapter); }
                    }
                    throw new InvalidOperationException("no graphics output shows this screen");
                }
                finally
                {
                    Marshal.FreeHGlobal(adapDesc);
                    Marshal.FreeHGlobal(outDesc);
                    if (factory != IntPtr.Zero) Marshal.Release(factory);
                }
            }
        }
    }
}
