using System;
using System.Collections.Generic;
using System.Globalization;
using System.Text;
using System.Threading;
using LibreHardwareMonitor.Hardware;

namespace ActionTunnel.Sensors
{
    internal sealed class UpdateVisitor : IVisitor
    {
        public void VisitComputer(IComputer computer)
        {
            foreach (var hw in computer.Hardware)
                try { hw.Accept(this); } catch { }
        }
        public void VisitHardware(IHardware hardware)
        {
            try { hardware.Update(); } catch { }
            try
            {
                foreach (var sub in hardware.SubHardware)
                    try { sub.Accept(this); } catch { }
            }
            catch { }
        }
        public void VisitSensor(ISensor sensor) { }
        public void VisitParameter(IParameter parameter) { }
    }

    internal static class Program
    {
        static string Kind(SensorType t)
        {
            switch (t)
            {
                case SensorType.Temperature: return "temp";
                case SensorType.Fan: return "fan";
                case SensorType.Load: return "load";
                case SensorType.Power: return "power";
                case SensorType.Voltage: return "volt";
                case SensorType.Clock: return "clock";
                case SensorType.Data:
                case SensorType.SmallData: return "data";
                case SensorType.Level: return "level";
                case SensorType.Throughput: return "throughput";
                case SensorType.Control: return "control";
                default: return null;
            }
        }

        static void Esc(StringBuilder sb, string s)
        {
            sb.Append('"');
            foreach (var c in s ?? "")
            {
                if (c == '"' || c == '\\') sb.Append('\\').Append(c);
                else if (c < 32) sb.AppendFormat("\\u{0:x4}", (int)c);
                else sb.Append(c);
            }
            sb.Append('"');
        }

        static void Collect(IHardware hw, StringBuilder sb, ref bool first)
        {
            try
            {
                foreach (var s in hw.Sensors)
                {
                    var k = Kind(s.SensorType);
                    if (k == null || !s.Value.HasValue) continue;
                    float v = s.Value.Value;
                    if (float.IsNaN(v) || float.IsInfinity(v)) continue;
                    if (!first) sb.Append(',');
                    first = false;
                    sb.Append("{\"hw\":"); Esc(sb, hw.Name);
                    sb.Append(",\"name\":"); Esc(sb, s.Name);
                    sb.Append(",\"kind\":\"").Append(k).Append("\",\"value\":");
                    sb.Append(Math.Round(v, 2).ToString(CultureInfo.InvariantCulture)).Append('}');
                }
            }
            catch { }
            try
            {
                foreach (var sub in hw.SubHardware) Collect(sub, sb, ref first);
            }
            catch { }
        }

        static int Main(string[] args)
        {
            int interval = 2;
            for (int i = 0; i < args.Length - 1; i++)
                if (args[i] == "--interval") int.TryParse(args[i + 1], out interval);
            bool once = Array.IndexOf(args, "--once") >= 0;
            var computer = new Computer
            {
                IsCpuEnabled = true, IsGpuEnabled = true, IsMemoryEnabled = true, IsMotherboardEnabled = true,
                IsControllerEnabled = true, IsStorageEnabled = true, IsNetworkEnabled = false, IsBatteryEnabled = true, IsPsuEnabled = true
            };
            try { computer.Open(); }
            catch (Exception e) { Console.Error.WriteLine("cannot open sensors: " + e.Message); return 2; }
            // the service writes a number of seconds here to read faster (someone is looking) or slower
            var wake = new AutoResetEvent(false);
            var pace = new Thread(() =>
            {
                try
                {
                    string line;
                    while ((line = Console.In.ReadLine()) != null)
                        if (int.TryParse(line.Trim(), out var n) && n >= 1) { Volatile.Write(ref interval, n); wake.Set(); }
                }
                catch (System.IO.IOException) { }
            }) { IsBackground = true };
            if (!once) pace.Start();
            var visitor = new UpdateVisitor();
            var stdout = Console.OpenStandardOutput();
            try
            {
                while (true)
                {
                    computer.Accept(visitor);
                    var sb = new StringBuilder("{\"sensors\":[");
                    bool first = true;
                    foreach (var hw in computer.Hardware) Collect(hw, sb, ref first);
                    sb.Append("]}\n");
                    var b = Encoding.UTF8.GetBytes(sb.ToString());
                    stdout.Write(b, 0, b.Length);
                    stdout.Flush();
                    if (once) break;
                    wake.WaitOne(Math.Max(1, Volatile.Read(ref interval)) * 1000);
                }
            }
            catch (System.IO.IOException) { /* the service went away */ }
            finally { computer.Close(); }
            return 0;
        }
    }
}
