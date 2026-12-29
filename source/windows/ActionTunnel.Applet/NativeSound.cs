using System;
using System.Diagnostics;
using System.Globalization;
using System.Runtime.InteropServices;
using System.Threading;

namespace ActionTunnel.Applet
{
    /// <summary>
    /// Plays the game's sound (48 kHz stereo, 16-bit) straight to the default speakers, by the
    /// shortest path they offer, keeping only a few milliseconds waiting. How much waits follows the
    /// connection: more after a gap was heard, slowly less again while there is none.
    /// </summary>
    internal sealed class NativeSound : IDisposable
    {
        const int PerMs = SoundOut.Rate / 1000;
        const int Most = 60 * PerMs;       // more than this waiting here is old: cut
        const int Fade = 3 * PerMs;        // a cut is blended over this much, so it does not click
        const double FloorMin = 2, FloorMax = 10; // ms left at the lowest moment, beyond the step Windows takes next

        readonly float[] ring = new float[SoundOut.Rate * 2]; // interleaved, the oldest first
        int waiting; // stereo pairs in it
        readonly object gate = new object();
        const int VoiceStart = 25 * PerMs, VoiceMost = 90 * PerMs; // the voice chat waits a little before it starts
        readonly float[] voice = new float[VoiceMost * 2];
        int voiceWaiting; bool voiceOn;
        long voicePieces;
        readonly Thread th;
        readonly Action<string> report;
        readonly bool alone;
        readonly string wanted;
        string device; // the one in use now; null: the default
        volatile bool stopping;

        /// <summary>Gets what is played, 10 ms of 16-bit mono at a time, while the microphone is open: the page takes
        /// it out of what the microphone hears.</summary>
        public volatile Action<byte[]> Heard;
        readonly byte[] heard = new byte[PerMs * 10 * 2]; int heardAt;
        void Tap(float[] s, int from, int n)
        {
            var to = Heard;
            if (to == null) { heardAt = 0; return; }
            for (int i = from; i < from + n; i++)
            {
                float f = s == null ? 0 : (s[i * 2] + s[i * 2 + 1]) * 0.5f;
                int v = (int)(Math.Max(-1f, Math.Min(1f, f)) * 32767);
                heard[heardAt++] = (byte)v; heard[heardAt++] = (byte)(v >> 8);
                if (heardAt == heard.Length) { heardAt = 0; try { to((byte[])heard.Clone()); } catch { } }
            }
        }

        // since the last report
        double hopSum, hopMax, gapMax, lastAdd; int hops;

        /// <param name="report">Called about once a second with a line of JSON: how long sound waits at each stage.</param>
        /// <param name="alone">Take the speakers for the game alone: the shortest way, but nothing else is heard meanwhile.</param>
        /// <param name="wanted">The name of the speakers chosen; the default ones are used while they are not there.</param>
        public NativeSound(Action<string> report, bool alone, string wanted = null)
        {
            this.report = report; this.alone = alone; this.wanted = wanted;
            th = new Thread(Run) { IsBackground = true, Name = "game-sound", Priority = ThreadPriority.Highest };
            th.SetApartmentState(ApartmentState.MTA);
        }

        public void Start() => th.Start();
        public void Dispose() { stopping = true; try { th.Join(500); } catch { } }

        [DllImport("kernel32.dll")] static extern void GetSystemTimePreciseAsFileTime(out long t);
        [DllImport("winmm.dll")] static extern int timeBeginPeriod(int ms);
        [DllImport("avrt.dll", CharSet = CharSet.Unicode)] static extern IntPtr AvSetMmThreadCharacteristics(string task, ref int index);
        /// <summary>Milliseconds since 1970, as the page's clock.</summary>
        static double Now() { GetSystemTimePreciseAsFileTime(out var t); return t / 10000.0 - 11644473600000.0; }

        /// <param name="sent">The page's clock when it handed this piece over; 0 where it does not say.</param>
        public void Add(byte[] pcm, double sent)
        {
            int n = pcm.Length / 4;
            if (n == 0 || pcm.Length % 4 != 0 || n > ring.Length / 4) return;
            lock (gate)
            {
                double now = Now();
                if (sent > 0) { double h = now - sent; hopSum += h; hops++; hopMax = Math.Max(hopMax, h); }
                if (lastAdd > 0) gapMax = Math.Max(gapMax, now - lastAdd);
                lastAdd = now;
                if (waiting + n > Most) Cut(waiting + n - Most);
                for (int i = 0, o = waiting * 2; i < n * 2; i++) ring[o + i] = (short)(pcm[i * 2] | pcm[i * 2 + 1] << 8) / 32768f;
                waiting += n;
            }
        }

        /// <summary>The voice chat's sound, mixed into the game's.</summary>
        public void AddVoice(byte[] pcm)
        {
            int n = pcm.Length / 4;
            if (n == 0 || pcm.Length % 4 != 0 || n > VoiceMost / 2) return;
            lock (gate)
            {
                voicePieces++;
                if (voiceWaiting + n > VoiceMost) { int drop = voiceWaiting + n - VoiceMost / 2; drop = Math.Min(drop, voiceWaiting); Array.Copy(voice, drop * 2, voice, 0, (voiceWaiting - drop) * 2); voiceWaiting -= drop; }
                for (int i = 0, o = voiceWaiting * 2; i < n * 2; i++) voice[o + i] = (short)(pcm[i * 2] | pcm[i * 2 + 1] << 8) / 32768f;
                voiceWaiting += n;
            }
        }

        void MixVoice(float[] s, int n)
        {
            if (!voiceOn && voiceWaiting < VoiceStart) return;
            voiceOn = true;
            int m = Math.Min(n, voiceWaiting);
            for (int i = 0; i < m * 2; i++) s[i] += voice[i];
            Array.Copy(voice, m * 2, voice, 0, (voiceWaiting - m) * 2);
            voiceWaiting -= m;
            if (m < n) voiceOn = false; // ran out: they stopped talking, or it is late
        }

        /// <summary>Leaves out the oldest <paramref name="n"/> pairs, blending what is before into what is after.</summary>
        int Cut(int n)
        {
            n = Math.Min(n, waiting);
            int f = Math.Min(Fade, waiting - n);
            for (int i = 0; i < f; i++)
            {
                float t = (i + 1f) / (f + 1);
                for (int c = 0; c < 2; c++) { int k = (n + i) * 2 + c; ring[k] = ring[i * 2 + c] * (1 - t) + ring[k] * t; }
            }
            Array.Copy(ring, n * 2, ring, 0, (waiting - n) * 2);
            waiting -= n;
            return n;
        }

        void Run()
        {
            int task = 0;
            try { AvSetMmThreadCharacteristics("Pro Audio", ref task); } catch { } // on time also while a game keeps the PC busy
            int failed = 0;
            while (!stopping)
            {
                try { Play(); failed = 0; }
                catch (Exception e)
                {
                    // no speakers, or they changed; after a while the page plays the sound itself
                    if (++failed == 5) Tell("{\"error\":\"" + e.GetType().Name + " " + e.HResult.ToString("x") + "\"}");
                    for (int i = 0; i < 4 && !stopping; i++) Thread.Sleep(50);
                }
            }
        }

        void Tell(string s) { try { report?.Invoke(s); } catch { } }

        SoundOut Open()
        {
            foreach (var m in new[] { SoundOut.Mode.ExclusiveTimer, SoundOut.Mode.LowRaw, SoundOut.Mode.Raw, SoundOut.Mode.Low })
                if (alone || m != SoundOut.Mode.ExclusiveTimer)
                    try { return new SoundOut(m, device); } catch { }
            return new SoundOut(SoundOut.Mode.Plain, device);
        }

        void Play()
        {
            device = SoundOut.FindId(wanted);
            var id = device ?? SoundOut.DefaultId();
            using (var wifi = new WifiQuiet())
            using (var o = Open())
            {
                // Windows takes one step at a time and wakes this thread after each
                bool timer = o.How == SoundOut.Mode.ExclusiveTimer; // here nothing wakes it: look every millisecond
                int least = timer ? 4 * PerMs : o.Period;
                int ahead = Math.Min(o.Size, timer ? 7 * PerMs : o.Period + Math.Max(o.Period / 4, 2 * PerMs));
                if (timer) timeBeginPeriod(1);
                var made = new Conceal(); double madeMs = 0; int volume = Environment.TickCount;
                var buf = new float[o.Size * 2];
                o.Start();
                int looked = Environment.TickCount, seen = looked, told = looked, calm = looked;
                bool started = false; long played = 0; var ran = Stopwatch.StartNew();
                int lowest = int.MaxValue, gaps = 0, cut = 0, turns = 0; bool dry = true;
                double floor = FloorMin, waitSum = 0, waitMax = 0, waitMin = 1e9, delaySum = 0;
                while (!stopping)
                {
                    if (timer) Thread.Sleep(1); else o.Ready.WaitOne(20);
                    int padding = o.Padding, left, tick = Environment.TickCount;
                    lock (gate)
                    {
                        int n = Math.Min(ahead - padding, waiting);
                        if (n > 0)
                        {
                            Array.Copy(ring, buf, n * 2);
                            Array.Copy(ring, n * 2, ring, 0, (waiting - n) * 2);
                            waiting -= n; padding += n;
                        }
                        else n = 0;
                        int real = n;
                        made.Real(buf, n);
                        left = waiting + padding;
                        int need = least - padding; // still too little: made up, so no hole is heard
                        if (need > 0 && started) { need = Math.Min(need + PerMs, o.Size - padding); made.Fake(buf, n, need); n += need; madeMs += need / (double)PerMs; }
                        if (n > 0 && left > 0) started = true;
                        if (n > 0) MixVoice(buf, n);
                        // the speakers go on without sound: so does what is heard, or the two would drift apart
                        long hole = Heard == null ? 0 : ran.ElapsedMilliseconds * PerMs - played - n;
                        if (Heard == null) played = ran.ElapsedMilliseconds * PerMs; else played += n;
                        if (hole > 5 * PerMs) { Tap(null, 0, (int)Math.Min(hole, 100 * PerMs)); played += hole; }
                        Tap(buf, 0, n);
                        o.Write(buf, n);
                        if (left < least) // less than Windows takes next: a gap is heard
                        {
                            if (!dry) { gaps++; floor = Math.Min(FloorMax, floor + 3); calm = tick; lowest = int.MaxValue; }
                            seen = tick - 440; // soon after the sound is back, what piled up is cut
                            dry = true;
                        }
                        else { if (real > 0) dry = false; lowest = Math.Min(lowest, left); }
                        // what never came down in half a second (a burst, two clocks drifting) is cut
                        if (tick - seen >= 500)
                        {
                            int over = lowest - least - (int)(floor * PerMs);
                            if (over > 2 * PerMs && lowest != int.MaxValue) cut += Cut(Math.Min(over, Math.Max(0, waiting - Fade)));
                            lowest = int.MaxValue; seen = tick;
                        }
                        if (tick - calm >= 3000) { calm = tick; floor = Math.Max(FloorMin, floor - 1); }
                    }
                    if (tick - volume >= 100) { volume = tick; o.FollowVolume(); }
                    double ms = left / (double)PerMs;
                    turns++; waitSum += ms; waitMax = Math.Max(waitMax, ms); waitMin = Math.Min(waitMin, ms); delaySum += o.Delay() + (left - padding) / (double)PerMs;
                    if (tick - told >= 1000)
                    {
                        told = tick;
                        string s;
                        lock (gate)
                        {
                            s = string.Format(CultureInfo.InvariantCulture,
                                "{{\"hears\":true,\"mode\":\"{0}\",\"format\":\"{1}\",\"queueAvg\":{2:0.0},\"queueMin\":{3:0.0},\"queueMax\":{4:0.0},\"totalAvg\":{5:0.0},\"gaps\":{6},\"cutMs\":{7:0.0},\"floor\":{8:0},\"hopAvg\":{9:0.0},\"hopMax\":{10:0.0},\"arriveGapMax\":{11:0.0},\"wifi\":\"{12}\",\"madeUpMs\":{13:0.0},\"voice\":{14}}}",
                                o.How, o.Format, waitSum / turns, waitMin, waitMax, delaySum / turns, gaps, cut / (double)PerMs, floor,
                                hops > 0 ? hopSum / hops : 0, hopMax, gapMax, wifi.Result, madeMs, voicePieces);
                            hopSum = hopMax = gapMax = 0; hops = 0;
                        }
                        Tell(s);
                        turns = gaps = cut = 0; madeMs = 0; waitSum = waitMax = delaySum = 0; waitMin = 1e9;
                    }
                    if (tick - looked >= 2000)
                    {
                        looked = tick;
                        if ((SoundOut.FindId(wanted) ?? SoundOut.DefaultId()) != id) break; // other speakers or headphones: follow them
                    }
                }
            }
        }
    }
}
