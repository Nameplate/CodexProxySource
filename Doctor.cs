using System;
using System.Collections.Generic;
using System.Text.RegularExpressions;
using System.Web.Script.Serialization;
using Row = System.Collections.Generic.IDictionary<string, object>;

namespace CodexProxy
{
    internal sealed class Doctor
    {
        internal string Version = "未知", Proxy = "未知", Http = "未知", WebSocket = "未知", Advice;
        const RegexOptions Options = RegexOptions.IgnoreCase | RegexOptions.CultureInvariant | RegexOptions.Multiline;

        static object Get(Row row, params string[] keys)
        {
            object value;
            foreach (string key in keys)
                if (row.TryGetValue(key, out value) && value != null) return value;
            return null;
        }

        static string Lines(object value)
        {
            var array = value as object[];
            if (array != null) return String.Join("\n", Array.ConvertAll(array, Lines));
            var map = value as Row;
            if (map == null) return Convert.ToString(value) ?? "";
            var lines = new List<string>();
            foreach (var p in map) lines.Add(p.Key + ": " + Lines(p.Value));
            return String.Join("\n", lines);
        }

        internal static string ParseVersion(string version)
        {
            var m = Regex.Match(version ?? "", @"\A(?:codex-cli )?v?([0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,6}(?:-(?:alpha|beta|rc)(?:\.[0-9]{1,5}){0,3})?)\z");
            return m.Success ? m.Groups[1].Value : "未知";
        }

        internal static Doctor Parse(string json, string endpoint)
        {
            var root = new JavaScriptSerializer().DeserializeObject(json.TrimStart('\uFEFF')) as Row;
            if (root == null) throw new FormatException();
            var result = new Doctor();
            result.Version = ParseVersion(Get(root, "codexVersion", "codex_version", "version") as string);
            var checks = Get(root, "checks");
            if (checks is Row)
                foreach (var pair in (Row)checks) result.Read(pair.Key, pair.Value as Row);
            else if (checks is object[])
                foreach (var row in (object[])checks) result.Read("", row as Row);
            else throw new FormatException();
            result.Advice = Rules.Recommend(endpoint, result.Proxy, result.Http, result.WebSocket);
            return result;
        }

        static bool Has(string text, string pattern) { return Regex.IsMatch(text, pattern, Options); }

        void Read(string key, Row row)
        {
            if (row == null) return;
            string id = (Get(row, "id", "name") as string) ?? key;
            string category = Get(row, "category") as string ?? "";
            string status = Get(row, "status") as string ?? "";
            string summary = Get(row, "summary", "message") as string ?? "";
            string info = summary + "\n" + Lines(Get(row, "details", "detail"));
            bool ok = Has(status, @"\A(ok|success|pass)\z");
            bool fail = Has(status, @"\A(fail|failed|error)\z");
            if (Has(id, @"\A(network\.)?(env|environment|network|config)\z") || category == "network")
            {
                var flag = Get(row, "respectSystemProxy", "respect_system_proxy");
                if (flag is bool) Proxy = (bool)flag ? "已开启" : "已关闭";
                var setting = Regex.Match(info, @"^[ \t]*respect[ _]?system[ _]?proxy[ \t]*[:=][ \t]*(enabled|disabled|true|false)[ \t]*\r?$", Options);
                if (setting.Success) Proxy = Has(setting.Groups[1].Value, "enabled|true") ? "已开启" : "已关闭";
            }
            if (Has(id, @"\A(network\.)?(provider[._-]?reachability|reachability|http)\z") || category == "reachability")
            {
                if (Has(summary, "no HTTP endpoint|not configured|skipped")) Http = "未检测";
                else if (ok) Http = "可达";
                else if (Has(info, "proxy authentication required|HTTP 407")) Http = "代理需认证";
                else if (Has(info, "TLS handshake|certificate validation")) Http = "证书或 TLS 异常";
                else if (Has(info, "timed out")) Http = "连接超时";
                else if (fail) Http = "检查失败";
                else if (Has(status, "^warn(ing)?$")) Http = "部分异常";
            }
            if (!Has(id, @"\A(network\.)?websocket([._-]?reachability)?\z") && category != "websocket") return;
            // A disabled provider reports OK too. Only accept positive handshake evidence.
            info = Regex.Replace(info, @"^(?:endpoint|model provider|provider name|connect timeout|[a-z_]+proxy):[^\n]*", "", Options);
            var code = Regex.Match(info, @"(?:\bHTTP(?:/[12](?:\.\d)?)?|handshake (?:API )?error:|(?:HTTP|handshake)[ _]?status:)[ \t]+([45][0-9]{2})\b", Options);
            if (Has(info, "closed immediately|immediate close code:|immediately closed")) WebSocket = "握手后立即断开";
            else if (Has(summary, "not enabled|not supported|disabled") || Has(info, "^supports[ _]?websockets?: false")) WebSocket = "未启用";
            else if (Has(info, "proxy authentication required") || code.Groups[1].Value == "407") WebSocket = "代理需认证 (407)";
            else if (Has(info, "not logged in|not signed in|login required|sign in to|authentication required")) WebSocket = "需登录";
            else if (code.Success) WebSocket = "HTTP " + code.Groups[1].Value;
            else if (Has(info, @"timed out|(?:error|handshake|websocket)[: ]+timeout\b|^timeout$")) WebSocket = "握手超时";
            else if (ok && Has(info, @"^handshake[ _]?(?:result|status): (?:HTTP )?101\b")) WebSocket = "握手成功 (101)";
            else if (ok && Has(summary, "handshake succeeded|websocket connected|^connected$")) WebSocket = "握手成功";
            else if (fail || Has(info, "handshake .*error|websocket failed|connection failed|setup failed")) WebSocket = "连接失败";
        }
    }
}
