using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Security.Cryptography.X509Certificates;
using System.Text.RegularExpressions;
using Microsoft.Win32;

namespace CodexProxy
{
    internal static class Locator
    {
        const string Repository = @"Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages";
        static readonly StringComparer Names = StringComparer.OrdinalIgnoreCase;

        internal static string FindCli()
        {
            var running = new HashSet<string>(Names);
            try
            {
                foreach (Process p in Process.GetProcessesByName("codex"))
                {
                    using (p)
                    {
                        try { running.Add(p.MainModule.FileName); }
                        catch { } // Another session, or the process has just exited.
                    }
                }
            }
            catch { }

            var paths = new List<string>();
            string local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            if (!String.IsNullOrEmpty(local))
            {
                try
                {
                    var bin = new DirectoryInfo(Path.Combine(local, "OpenAI", "Codex", "bin"));
                    if (bin.Exists)
                    {
                        paths.AddRange(bin.GetDirectories()
                            .Where(d => Regex.IsMatch(d.Name, @"\A[0-9a-fA-F]{8,64}\z"))
                            .Where(d => (d.Attributes & FileAttributes.ReparsePoint) == 0)
                            .Select(d => new FileInfo(Path.Combine(d.FullName, "codex.exe")))
                            .Where(f => f.Exists)
                            .OrderByDescending(f => f.LastWriteTimeUtc)
                            .Select(f => f.FullName));
                    }
                }
                catch { }
            }

            try
            {
                using (var repo = Registry.CurrentUser.OpenSubKey(Repository))
                {
                    if (repo != null)
                    {
                        var packages = new List<KeyValuePair<Version, string>>();
                        foreach (string id in repo.GetSubKeyNames())
                        {
                            if (!id.StartsWith("OpenAI.Codex_", StringComparison.OrdinalIgnoreCase)
                                || !id.EndsWith("__2p2nqsd0c76g0", StringComparison.OrdinalIgnoreCase)) continue;
                            Version version;
                            if (!Version.TryParse(id.Split('_')[1], out version)) continue;
                            using (var package = repo.OpenSubKey(id))
                            {
                                string root = package == null ? null : package.GetValue("PackageRootFolder") as string;
                                if (root == null || !Regex.IsMatch(root, @"\A[a-zA-Z]:\\")
                                    || !Names.Equals(Path.GetFileName(root), id)) continue;
                                string path = Path.Combine(root, "app", "resources", "codex.exe");
                                packages.Add(new KeyValuePair<Version, string>(version, path));
                            }
                        }
                        paths.AddRange(packages.OrderByDescending(p => p.Key).Select(p => p.Value));
                    }
                }
            }
            catch { }

            // An app update can leave an older cached executable until the next app launch.
            return paths.Distinct(Names)
                .OrderByDescending(p => running.Contains(p))
                .ThenByDescending(Modified)
                .FirstOrDefault(Trusted);
        }

        static DateTime Modified(string path)
        {
            try { return File.GetLastWriteTimeUtc(path); }
            catch { return DateTime.MinValue; }
        }

        // Trust only installed, signed OpenAI binaries. Never search PATH or the working directory.
        static bool Trusted(string path)
        {
            try
            {
                if (!File.Exists(path) || (File.GetAttributes(path) & FileAttributes.ReparsePoint) != 0) return false;
                using (var raw = X509Certificate.CreateFromSignedFile(path))
                using (var cert = new X509Certificate2(raw))
                {
                    string name = cert.GetNameInfo(X509NameType.SimpleName, false);
                    if (!Names.Equals(name, "OpenAI OpCo, LLC") && !Names.Equals(name, "OpenAI, L.L.C.")) return false;
                }
                var action = new Guid("00AAC56B-CD44-11D0-8CC2-00C04FC295EE");
                var file = new TrustFile { Size = (uint)Marshal.SizeOf(typeof(TrustFile)), Path = path };
                IntPtr block = Marshal.AllocHGlobal((int)file.Size);
                try
                {
                    Marshal.StructureToPtr(file, block, false);
                    var data = new TrustData {
                        Size = (uint)Marshal.SizeOf(typeof(TrustData)), UI = 2, Choice = 1,
                        File = block, Flags = 0x1010 // Cache-only signature validation, no network fetch.
                    };
                    return WinVerifyTrust(new IntPtr(-1), ref action, ref data) == 0;
                }
                finally
                {
                    Marshal.DestroyStructure(block, typeof(TrustFile));
                    Marshal.FreeHGlobal(block);
                }
            }
            catch { return false; }
        }

        [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
        struct TrustFile
        {
            public uint Size;
            [MarshalAs(UnmanagedType.LPWStr)] public string Path;
            public IntPtr Handle, Subject;
        }

        [StructLayout(LayoutKind.Sequential)]
        struct TrustData
        {
            public uint Size;
            public IntPtr Policy, Client;
            public uint UI, Revocation, Choice;
            public IntPtr File;
            public uint StateAction;
            public IntPtr StateData, Url;
            public uint Flags, Context;
            public IntPtr SignatureSettings;
        }

        [DllImport("wintrust.dll", ExactSpelling = true)]
        static extern int WinVerifyTrust(IntPtr window, ref Guid action, ref TrustData data);
    }
}
