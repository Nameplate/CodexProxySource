using System;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;

namespace CodexProxy
{
    internal static class Recent
    {
        const string Unavailable = "日志不可用";
        const string Failed = "读取失败";
        internal static string Read(string home)
        {
            IntPtr db = IntPtr.Zero, stmt = IntPtr.Zero;
            Stopwatch timer = Stopwatch.StartNew();
            Progress stop = delegate { return timer.ElapsedMilliseconds >= 1000 ? 1 : 0; };
            try
            {
                if (String.IsNullOrWhiteSpace(home) || !Path.IsPathRooted(home)) return Unavailable;
                string path = Path.Combine(home, "logs_2.sqlite");
                // File.Exists also returns false for access errors, which are not missing logs.
                File.GetAttributes(path);
                const int ReadOnly = 1, Row = 100;
                if (sqlite3_open_v2(Encoding.UTF8.GetBytes(path + "\0"), out db, ReadOnly, IntPtr.Zero) != 0)
                    return Failed;
                sqlite3_busy_timeout(db, 100);
                sqlite3_progress_handler(db, 1000, stop, IntPtr.Zero);
                if (sqlite3_prepare_v2(db, Rules.RecentSql, -1, out stmt, IntPtr.Zero) != 0 || sqlite3_step(stmt) != Row)
                    return Failed;
                long retries = sqlite3_column_int64(stmt, 0), fallback = sqlite3_column_int64(stmt, 1);
                if (retries == 0 && fallback == 0) return "未发现重试或回退";
                return String.Format("重试 {0} 次 · 回退 HTTP {1} 次", retries, fallback);
            }
            catch (FileNotFoundException) { return Unavailable; }
            catch (DirectoryNotFoundException) { return Unavailable; }
            catch { return Failed; }
            finally
            {
                if (stmt != IntPtr.Zero) sqlite3_finalize(stmt);
                if (db != IntPtr.Zero) sqlite3_close(db);
                GC.KeepAlive(stop);
            }
        }

        const string Lib = "winsqlite3.dll";
        const CallingConvention Cdecl = CallingConvention.Cdecl;
        [UnmanagedFunctionPointer(Cdecl)] delegate int Progress(IntPtr context);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_open_v2(byte[] path, out IntPtr db, int flags, IntPtr vfs);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_busy_timeout(IntPtr db, int ms);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern void sqlite3_progress_handler(IntPtr db, int steps, Progress callback, IntPtr context);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_prepare_v2(IntPtr db, string sql, int length, out IntPtr stmt, IntPtr tail);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_step(IntPtr stmt);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern long sqlite3_column_int64(IntPtr stmt, int index);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_finalize(IntPtr stmt);
        [DllImport(Lib, CallingConvention=Cdecl)] static extern int sqlite3_close(IntPtr db);
    }
}
