using System;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;

namespace CodexProxy
{
    internal static class Settings
    {
        private const string Feature = "respect_system_proxy";
        private const string BackupSuffix = ".proxy-switch.bak";
        private static readonly UTF8Encoding Utf8 = new UTF8Encoding(false, true);
        private static readonly Regex Flag = new Regex(
            @"(?<![\w-])['""]?respect_system_proxy['""]?[ \t]*=[ \t]*(?<value>true|false)\b");
        private static readonly Regex Value = new Regex(
            @"(?m)^[ \t]*respect_system_proxy[ \t]+[^\r\n]*?[ \t]+(true|false)[ \t]*\r?$");
        private static readonly Regex InlineFeatures = new Regex(
            @"(?m)^\uFEFF?[ \t]*['""]?features['""]?[ \t]*=[ \t]*\{[ \t]*");

        internal static bool Read(string home, string cli)
        {
            string file = ConfigPath(home);
            using (var staged = new StagedConfig(cli))
                return staged.Read(Load(file) ?? "");
        }

        internal static void Write(string home, string cli, bool enabled)
        {
            string file = ConfigPath(home);
            using (var gate = new Mutex(false, @"Local\CodexProxy.RespectSystemProxy"))
            {
                try
                {
                    if (!gate.WaitOne(12000))
                        throw new IOException("配置正在保存，请稍后重试。");
                }
                catch (AbandonedMutexException) { }
                try
                {
                    string original = Load(file);
                    string before = original ?? "";
                    using (var staged = new StagedConfig(cli))
                    {
                        if (staged.Read(before) == enabled) return;
                        string result = Edit(staged, file, before, enabled);
                        Commit(file, original, result);
                    }
                }
                finally { gate.ReleaseMutex(); }
            }
        }

        private static string ConfigPath(string home)
        {
            if (String.IsNullOrWhiteSpace(home) || !Path.IsPathRooted(home))
                throw new IOException("未找到 Codex 配置目录。");
            return Path.Combine(Path.GetFullPath(home), "config.toml");
        }

        private static string Load(string path)
        {
            try
            {
                if ((File.GetAttributes(path) & FileAttributes.ReparsePoint) != 0)
                    throw new IOException("配置文件是链接，无法安全替换。");
                return Utf8.GetString(File.ReadAllBytes(path));
            }
            catch (FileNotFoundException) { return null; }
            catch (DirectoryNotFoundException) { return null; }
        }

        private static string Edit(StagedConfig staged, string file, string before, bool enabled)
        {
            // Restore a pristine original only when the sole difference is our insertion.
            if (!enabled)
            {
                string previous = Load(file + BackupSuffix) ?? "";
                if ((ApplyInsertion(previous, before) == before || InlineInsertion(previous) == before) &&
                    !staged.Read(previous))
                    return previous;
            }

            // Keep inline comments, quoted keys and spacing. Codex itself verifies the
            // effective value, so a match in a comment or multiline string is ignored.
            int attempts = 0;
            foreach (Match match in Flag.Matches(before))
            {
                Group val = match.Groups["value"];
                if (val.Value == (enabled ? "true" : "false")) continue;
                if (++attempts > 12) break;
                string candidate = before.Substring(0, val.Index) + (enabled ? "true" : "false") +
                    before.Substring(val.Index + val.Length);
                if (staged.Read(candidate) == enabled) return candidate;
            }
            if (enabled)
            {
                string candidate = ApplyInsertion(before, staged.Enable(before)) ?? InlineInsertion(before);
                if (candidate != null && staged.Read(candidate)) return candidate;
            }
            throw new IOException("无法单独更新系统代理选项，请检查 Codex 配置。");
        }

        private static string InlineInsertion(string text)
        {
            Match match = InlineFeatures.Match(text);
            int index = match.Index + match.Length;
            if (!match.Success || index >= text.Length) return null;
            return text.Insert(index, Feature + " = true" + (text[index] == '}' ? "" : ", "));
        }

        private static string Normalize(string text)
        {
            string s = text.TrimStart('\uFEFF').Replace("\r\n", "\n");
            return s.Length == 0 || s.EndsWith("\n", StringComparison.Ordinal) ? s : s + "\n";
        }

        // Codex's TOML editor normalizes line endings. Copy only an isolated feature
        // insertion back into the source, preserving the original UTF-8 bytes elsewhere.
        private static string ApplyInsertion(string source, string edited)
        {
            string old = Normalize(source), next = Normalize(edited);
            int extra = next.Length - old.Length;
            if (extra <= 0) return null;
            int first = 0;
            while (first < old.Length && old[first] == next[first]) first++;
            int pos = first == 0 ? 0 : old.LastIndexOf('\n', first - 1) + 1;
            // A leading blank line may have matched the first line of the suffix.
            for (int pass = 0; pass < 2; pass++)
            {
                string addition = next.Substring(pos, extra);
                if (Regex.IsMatch(addition, @"\A(?:\n?\[features\]\n)?(?:features\.)?respect_system_proxy = true\n\z") &&
                    old.Insert(pos, addition) == next)
                {
                    string nl = source.IndexOf("\r\n", StringComparison.Ordinal) >= 0 ? "\r\n" : "\n";
                    int offset = source.StartsWith("\uFEFF", StringComparison.Ordinal) ? 1 : 0;
                    int index = offset;
                    for (int i = 0; i < pos && index < source.Length; i++, index++)
                        if (source[index] == '\r' && index + 1 < source.Length && source[index + 1] == '\n')
                            index++;
                    if (index == source.Length && index > offset && source[index - 1] != '\n')
                        addition = "\n" + addition.TrimEnd('\n');
                    return source.Insert(index, addition.Replace("\n", nl));
                }
                if (pos == 0) break;
                pos = pos == 1 ? 0 : old.LastIndexOf('\n', pos - 2) + 1;
            }
            return null;
        }

        private static void Commit(string file, string original, string result)
        {
            string temp = file + "." + Guid.NewGuid().ToString("N") + ".tmp";
            string backup = file + BackupSuffix;
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            try
            {
                byte[] data = Utf8.GetBytes(result);
                using (var writer = new FileStream(temp, FileMode.CreateNew, FileAccess.Write, FileShare.None))
                {
                    writer.Write(data, 0, data.Length);
                    writer.Flush(true);
                }
                if (original == null)
                {
                    File.Move(temp, file);
                    return;
                }
                if (File.Exists(backup) && (File.GetAttributes(backup) & FileAttributes.ReparsePoint) != 0)
                    throw new IOException("备份文件是链接，无法安全替换。");
                using (var guard = new FileStream(file, FileMode.Open, FileAccess.Read, FileShare.Read | FileShare.Delete))
                {
                    if (Load(file) != original)
                        throw new IOException("Codex 配置已被其他程序更新，请刷新后重试。");
                    File.Replace(temp, file, backup);
                }
            }
            finally { try { File.Delete(temp); } catch (IOException) { } catch (UnauthorizedAccessException) { } }
        }

        // Keep the real CODEX_HOME out of both the child environment and its working directory.
        private sealed class StagedConfig : IDisposable
        {
            private readonly string cli, directory, file;

            internal StagedConfig(string executable)
            {
                if (String.IsNullOrWhiteSpace(executable) || !Path.IsPathRooted(executable) || !File.Exists(executable))
                    throw new FileNotFoundException("未找到 Codex，请先打开 Codex。");
                cli = Path.GetFullPath(executable);
                directory = Path.Combine(Path.GetTempPath(), "CodexProxy-" + Guid.NewGuid().ToString("N"));
                file = Path.Combine(directory, "config.toml");
                Directory.CreateDirectory(directory);
            }

            internal bool Read(string text)
            {
                File.WriteAllBytes(file, Utf8.GetBytes(text));
                Match match = Value.Match(Run("features list"));
                if (!match.Success) throw new IOException("当前 Codex 版本不支持系统代理选项。");
                return match.Groups[1].Value == "true";
            }

            internal string Enable(string text)
            {
                File.WriteAllBytes(file, Utf8.GetBytes(text));
                Run("features enable " + Feature);
                return Utf8.GetString(File.ReadAllBytes(file));
            }

            private string Run(string args)
            {
                var options = new ProcessStartInfo(cli, args) {
                    WorkingDirectory = directory, CreateNoWindow = true, UseShellExecute = false,
                    RedirectStandardOutput = true, RedirectStandardError = true
                };
                options.EnvironmentVariables["CODEX_HOME"] = directory;
                options.EnvironmentVariables["NO_COLOR"] = "1";
                using (var process = Process.Start(options))
                {
                    var output = process.StandardOutput.ReadToEndAsync();
                    process.BeginErrorReadLine();
                    if (!process.WaitForExit(12000))
                    {
                        try { process.Kill(); process.WaitForExit(1500); } catch (InvalidOperationException) { }
                        throw new IOException("Codex 读取配置超时，请稍后重试。");
                    }
                    if (process.ExitCode != 0)
                        throw new IOException("Codex 无法解析配置，请检查 config.toml。");
                    return output.GetAwaiter().GetResult();
                }
            }

            public void Dispose()
            {
                try { Directory.Delete(directory, true); }
                catch (IOException) { }
                catch (UnauthorizedAccessException) { }
            }
        }
    }
}
