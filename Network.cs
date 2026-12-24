using System;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.NetworkInformation;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using Microsoft.Win32;

namespace CodexProxy
{
    internal sealed class Endpoint
    {
        internal string Text = "未启用", Stamp = "";
        internal bool HasProxy;
        string description = "未检测到手动代理或脚本";
        int localPort;
        IPAddress loopback;

        internal static Endpoint Current()
        {
            try
            {
                using (var key = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Internet Settings"))
                {
                    var ep = new Endpoint();
                    if (key == null) return ep;
                    bool active = Convert.ToInt32(key.GetValue("ProxyEnable", 0)) != 0;
                    string script = Convert.ToString(key.GetValue("AutoConfigURL", "")).Trim();
                    string server = active ? Convert.ToString(key.GetValue("ProxyServer", "")).Trim() : "";
                    // Track route changes without retaining credentials, bypass rules or PAC URLs.
                    string settings = script + "\0" + server + "\0" + key.GetValue("ProxyOverride", "");
                    using (var hash = SHA256.Create())
                        ep.Stamp = Convert.ToBase64String(hash.ComputeHash(Encoding.UTF8.GetBytes(settings)));
                    ep.HasProxy = script.Length > 0 || server.Length > 0;
                    if (script.Length > 0) ep.Text = ep.description = "自动配置脚本";
                    else if (server.Length > 0) ep.SetServer(server);
                    return ep;
                }
            }
            catch { return new Endpoint { Text = "无法读取", description = "无法读取", Stamp = "unknown" }; }
        }

        void SetServer(string value)
        {
            Text = description = "手动配置";
            if (value.Contains("="))
            {
                var match = Regex.Match(value, @"(?:^|;)\s*https\s*=\s*([^;]+)", RegexOptions.IgnoreCase);
                if (!match.Success) { Text = description = "按协议配置"; return; }
                value = match.Groups[1].Value.Trim();
            }
            Uri proxy;
            if (!Uri.TryCreate(value.Contains("://") ? value : "http://" + value, UriKind.Absolute, out proxy)
                || proxy.HostNameType == UriHostNameType.Unknown || String.IsNullOrEmpty(proxy.Host)) return;
            Text = proxy.Host + (proxy.Port > 0 ? ":" + proxy.Port : "");
            if (!proxy.IsLoopback || proxy.Port < 1) return;
            localPort = proxy.Port;
            IPAddress.TryParse(proxy.Host.Trim('[', ']'), out loopback);
        }

        // Only the worker performing an explicit check enumerates local listeners.
        internal string Describe()
        {
            if (localPort == 0) return description;
            try
            {
                foreach (var listener in IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners())
                {
                    if (listener.Port != localPort) continue;
                    var address = listener.Address;
                    if (address.Equals(IPAddress.IPv6Any) || address.Equals(loopback)
                        || (address.Equals(IPAddress.Any) && (loopback == null || loopback.AddressFamily == address.AddressFamily))
                        || (loopback == null && IPAddress.IsLoopback(address))) return "本机端口有监听";
                }
                return "本机端口未监听";
            }
            catch { return "本机代理"; }
        }
    }

    internal sealed class Report
    {
        internal string WindowsProxy, RecentEvents, Time;
        internal Doctor Result;

        internal string Message()
        {
            if (RecentEvents != null && Regex.IsMatch(RecentEvents, @"回退 HTTP [1-9]"))
                return "近 15 分钟内有会话改用 HTTP。" + Result.Advice;
            return Result.Advice;
        }

        internal string Summary()
        {
            return String.Join(Environment.NewLine, new[] {
                "Codex " + Result.Version + "  ·  " + Time,
                "Windows 代理  " + WindowsProxy,
                "跟随系统代理  " + Result.Proxy,
                "HTTP 访问  " + Result.Http,
                "WebSocket  " + Result.WebSocket,
                (RecentEvents == null ? "" : "近 15 分钟（所有会话）  " + RecentEvents + Environment.NewLine) + Message()
            });
        }
    }

    internal static class Network
    {
        static ProcessStartInfo Options(string home, string cli, string arguments)
        {
            var options = new ProcessStartInfo(cli, arguments) {
                WorkingDirectory = Directory.Exists(home) ? home : Path.GetDirectoryName(cli),
                CreateNoWindow = true, UseShellExecute = false,
                RedirectStandardOutput = true, RedirectStandardError = true, StandardOutputEncoding = Encoding.UTF8
            };
            options.EnvironmentVariables["CODEX_HOME"] = home;
            return options;
        }

        // The version label must not require a network diagnostic on startup.
        internal static string Version(string home, string cli)
        {
            try
            {
                using (var p = Process.Start(Options(home, cli, "--version")))
                {
                    var output = p.StandardOutput.ReadToEndAsync();
                    p.BeginErrorReadLine();
                    if (!p.WaitForExit(3000)) p.Kill();
                    else if (p.ExitCode == 0 && output.Wait(500))
                        return Doctor.ParseVersion(output.Result.Trim());
                }
            }
            catch { }
            return "未知";
        }

        static Doctor Invoke(string home, string cli, string endpoint, CancellationToken token)
        {
            if (String.IsNullOrWhiteSpace(cli) || !Path.IsPathRooted(cli) || !File.Exists(cli))
                return Missing("未找到可用的官方 Codex。请先打开桌面端，再重新检查。");
            var options = Options(home, cli, "doctor --network-only --json");
            token.ThrowIfCancellationRequested();
            using (var p = Process.Start(options))
            {
                var output = p.StandardOutput.ReadToEndAsync();
                p.BeginErrorReadLine();
                var timer = Stopwatch.StartNew();
                while (!p.WaitForExit(100))
                {
                    if (!token.IsCancellationRequested && timer.ElapsedMilliseconds < 50000) continue;
                    try { p.Kill(); p.WaitForExit(1000); } catch { }
                    token.ThrowIfCancellationRequested();
                    return Missing("网络检查未在 50 秒内完成。请检查网络和代理后重试。");
                }
                token.ThrowIfCancellationRequested();
                if (output.Wait(2000) && !String.IsNullOrWhiteSpace(output.Result))
                    return Doctor.Parse(output.Result, endpoint);
                return Missing("Codex 未返回诊断结果。请确认版本支持网络检查。");
            }
        }

        static Doctor Missing(string message)
        {
            return new Doctor { Advice = message };
        }

        internal static Report Check(string home, string cli, Endpoint endpoint, bool history, CancellationToken token)
        {
            token.ThrowIfCancellationRequested();
            var report = new Report { WindowsProxy = endpoint.Describe() };
            bool ready = Path.IsPathRooted(home) && Directory.Exists(home);
            if (history) report.RecentEvents = ready ? Recent.Read(home) : "日志不可用";
            try
            {
                report.Result = ready ? Invoke(home, cli, report.WindowsProxy, token) : Missing("未找到配置目录。请先打开 Codex 并完成登录。");
            }
            catch (OperationCanceledException) { throw; }
            catch { report.Result = Missing("无法读取网络诊断结果。请确认 Codex 可以正常启动并支持网络检查。"); }
            token.ThrowIfCancellationRequested();
            report.Time = DateTime.Now.ToString("HH:mm:ss");
            return report;
        }
    }
}
