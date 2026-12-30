using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;

namespace ActionTunnel.Remote
{
    /// <summary>A recently used connection. Passwords and codes are never kept.</summary>
    [DataContract]
    internal sealed class Profile
    {
        [DataMember] public string Address { get; set; }
        [DataMember] public string User { get; set; }
        /// <summary>SHA-256 of a self-signed certificate the person accepted, or null.</summary>
        [DataMember] public string CertSha256 { get; set; }

        public override string ToString() => User + "  @  " + new Uri(Address).Authority;
        public bool Same(Profile o) => o != null && string.Equals(Address, o.Address, StringComparison.OrdinalIgnoreCase)
            && string.Equals(User, o.User, StringComparison.OrdinalIgnoreCase);
    }

    /// <summary>The list, newest first. Kept next to the program so that it travels with it;
    /// in the user's own folder when that place cannot be written.</summary>
    internal static class Profiles
    {
        const string FileName = "ActionTunnelRemote.json";
        const int Keep = 12;

        static string Beside => Path.Combine(Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location), FileName);
        static string Fallback => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ActionTunnelRemote", FileName);

        public static List<Profile> Load()
        {
            foreach (var path in new[] { Beside, Fallback })
            {
                try
                {
                    if (!File.Exists(path)) continue;
                    using (var fs = File.OpenRead(path))
                        return ((List<Profile>)new DataContractJsonSerializer(typeof(List<Profile>)).ReadObject(fs))
                            .Where(p => p != null && p.User != null && Uri.TryCreate(p.Address, UriKind.Absolute, out _)).ToList();
                }
                catch { /* a damaged list is not worth stopping for */ }
            }
            return new List<Profile>();
        }

        static void Save(List<Profile> list)
        {
            foreach (var path in new[] { Beside, Fallback })
            {
                try
                {
                    Directory.CreateDirectory(Path.GetDirectoryName(path));
                    using (var fs = File.Create(path))
                        new DataContractJsonSerializer(typeof(List<Profile>)).WriteObject(fs, list);
                    // only one copy, so that a deleted entry cannot come back from the other
                    var other = path == Beside ? Fallback : Beside;
                    try { File.Delete(other); } catch { }
                    return;
                }
                catch { }
            }
        }

        public static void Put(Profile p)
        {
            var list = Load();
            list.RemoveAll(p.Same);
            list.Insert(0, p);
            if (list.Count > Keep) list.RemoveRange(Keep, list.Count - Keep);
            Save(list);
        }

        public static void Remove(Profile p)
        {
            var list = Load();
            list.RemoveAll(p.Same);
            Save(list);
        }
    }
}
