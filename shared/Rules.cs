using System;
using System.IO;
using System.Web.Script.Serialization;

namespace CodexProxy
{
    internal static class Rules
    {
        sealed class Rule
        {
            public string Endpoint { get; set; }
            public string Proxy { get; set; }
            public string HTTP { get; set; }
            public string[] WebSocket { get; set; }
            public string WebSocketPrefix { get; set; }
            public string Advice { get; set; }
        }

        static string Resource(string name)
        {
            using (var stream = typeof(Rules).Assembly.GetManifestResourceStream(name))
            using (var reader = new StreamReader(stream))
                return reader.ReadToEnd();
        }

        internal static readonly string RecentSql = Resource("recent.sql");
        static readonly Rule[] Advice = new JavaScriptSerializer().Deserialize<Rule[]>(Resource("advice.json"));

        internal static string Recommend(string endpoint, string proxy, string http, string ws)
        {
            foreach (var rule in Advice)
            {
                if (rule.Endpoint != null && rule.Endpoint != endpoint) continue;
                if (rule.Proxy != null && rule.Proxy != proxy) continue;
                if (rule.HTTP != null && rule.HTTP != http) continue;
                if (rule.WebSocket != null && Array.IndexOf(rule.WebSocket, ws) < 0) continue;
                if (rule.WebSocketPrefix != null && !ws.StartsWith(rule.WebSocketPrefix, StringComparison.Ordinal)) continue;
                return rule.Advice;
            }
            return "";
        }
    }
}
