using System;
using System.Globalization;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Runtime.Versioning;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Markup;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Windows.Threading;
using Path=System.IO.Path;

[assembly: AssemblyTitle("Codex 代理开关")]
[assembly: AssemblyDescription("管理 Codex 的 Windows 系统代理选项")]
[assembly: AssemblyProduct("Codex 代理开关")]
[assembly: AssemblyVersion("1.1.0.0")]
[assembly: TargetFramework(".NETFramework,Version=v4.8")]
[assembly: DefaultDllImportSearchPaths(DllImportSearchPath.System32)]

namespace CodexProxy
{
    internal sealed class App
    {
        readonly Window window;
        readonly Motion motion;
        readonly string home;
        readonly ToggleButton toggle;
        readonly Button refresh,check,copy;
        readonly CheckBox history;
        readonly TextBlock note,result,http,port,address,time,version,counts;
        readonly StackPanel addressGroup,portGroup;
        readonly DispatcherTimer watch,saveHint,copyHint;
        Endpoint endpoint;
        Report report;
        string cli,recentEvents;
        bool enabled,valid,busy,saving,closing,readingHistory,showingAdvice;
        string stamp;
        string savedNote,configError;
        long cliStamp,historyRequest;
        CancellationTokenSource probeJob;
        const string DefaultNote="切换后，请完全退出并重新打开 Codex。";
        const string CheckHint="检查 Codex 的 HTTP 访问和 WebSocket 握手";
        const string Green="#0C8C69", Red="#C4473E", Muted="#697078";
        T Pick<T>(string name) where T:class {return (T)window.FindName(name);}
        static Brush Paint(string text) {return (Brush)new BrushConverter().ConvertFromString(text);}
        static string Home()
        {
            string value=Environment.GetEnvironmentVariable("CODEX_HOME");
            if(String.IsNullOrWhiteSpace(value)) return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),".codex");
            if(!Path.IsPathRooted(value)) throw new InvalidOperationException();
            return Path.GetFullPath(value);
        }

        [STAThread]
        static void Main()
        {
            try
            {
                Application application=new Application();
                App app=new App(Home());
                application.Startup+=async delegate
                {
                    await app.ReadSettings(false);
                    app.window.Show();
                };
                application.Run();
            }
            catch(Exception)
            {
                MessageBox.Show("启动失败，请检查 Codex 的配置目录和系统运行环境。","Codex 代理开关",MessageBoxButton.OK,MessageBoxImage.Warning);
            }
        }

        App(string dir)
        {
            home=dir;
            Assembly assembly=Assembly.GetExecutingAssembly();
            using(Stream layout=assembly.GetManifestResourceStream("Window.xaml"))
                window=(Window)XamlReader.Load(layout);
            motion=new Motion(window);
            using(Stream stream=assembly.GetManifestResourceStream("Switch.ico"))
            {
                IconBitmapDecoder decoder=new IconBitmapDecoder(stream,BitmapCreateOptions.None,BitmapCacheOption.OnLoad);
                BitmapFrame frame=decoder.Frames[decoder.Frames.Count-1];
                window.Icon=frame;
            }
            toggle=Pick<ToggleButton>("Switch");
            toggle.IsChecked=null;
            check=Pick<Button>("Check");
            copy=Pick<Button>("Copy");
            history=Pick<CheckBox>("History");
            refresh=Pick<Button>("Reload");
            note=Pick<TextBlock>("Note");
            result=Pick<TextBlock>("Result");
            http=Pick<TextBlock>("Http");
            port=Pick<TextBlock>("Port");
            address=Pick<TextBlock>("Address");
            portGroup=Pick<StackPanel>("PortGroup");
            addressGroup=Pick<StackPanel>("AddressGroup");
            time=Pick<TextBlock>("Time");
            version=Pick<TextBlock>("Version");
            version.Visibility=Visibility.Collapsed;
            counts=Pick<TextBlock>("Counts");
            counts.Text="所有会话";
            ToolTipService.SetShowsToolTipOnKeyboardFocus(address,true);
            window.DpiChanged+=delegate { if(endpoint!=null) ShowAddress(); };
            Pick<Button>("Exit").Click+=delegate { window.Close(); };
            Pick<Button>("Minimize").Click+=delegate { window.WindowState=WindowState.Minimized; };
            toggle.Click+=delegate { Change(!enabled); };
            refresh.Click+=delegate { Read(true); };
            check.Click+=delegate { Verify(); };
            copy.Click+=delegate { CopySummary(); };
            history.Checked+=delegate { UpdateHistory(); };
            history.Unchecked+=delegate { UpdateHistory(); };
            saveHint=new DispatcherTimer { Interval=TimeSpan.FromMilliseconds(180) };
            saveHint.Tick+=delegate
            {
                saveHint.Stop();
                if(saving) Notify(enabled?"正在关闭…":"正在开启…",Muted);
            };
            copyHint=new DispatcherTimer { Interval=TimeSpan.FromMilliseconds(1500) };
            copyHint.Tick+=delegate { copyHint.Stop();copy.Content="复制摘要"; };
            window.Closing+=delegate(object sender,System.ComponentModel.CancelEventArgs args)
            {
                if(saving){args.Cancel=true;Notify("正在保存，请稍候。",Muted);return;}
                closing=true;
                if(probeJob!=null) probeJob.Cancel();
                watch.Stop();
                saveHint.Stop();
                copyHint.Stop();
                motion.Dispose();
            };
            watch=new DispatcherTimer { Interval=TimeSpan.FromSeconds(2) };
            watch.Tick+=delegate
            {
                if(busy || closing || window.WindowState==WindowState.Minimized) return;
                if(UpdateEndpoint()) ResetCheck();
                if(valid && Stamp()!=stamp) Read(false);
            };
            window.Loaded+=delegate { watch.Start(); };
        }

        string Stamp()
        {
            try
            {
                var f=new FileInfo(Path.Combine(home,"config.toml"));
                return f.Exists?f.Length.ToString()+":"+f.LastWriteTimeUtc.Ticks.ToString():"-";
            }
            catch {return "?";}
        }
        void ReadyCli()
        {
            if(cli!=null && File.Exists(cli) && File.GetLastWriteTimeUtc(cli).Ticks==cliStamp) return;
            cli=Locator.FindCli();
            if(String.IsNullOrEmpty(cli)) throw new InvalidOperationException("未找到可用的官方 Codex。请打开 Codex 后刷新。");
            cliStamp=File.GetLastWriteTimeUtc(cli).Ticks;
        }
        async void ShowVersion(Report value)
        {
            version.Text="Codex "+value.Result.Version;
            version.Visibility=Visibility.Visible;
            if(value.Result.Version!="未知" || String.IsNullOrEmpty(cli)) return;
            string path=cli;
            string number=await Task.Run(()=>Network.Version(home,path));
            if(closing || report!=value || cli!=path || number=="未知") return;
            value.Result.Version=number;
            version.Text="Codex "+number;
        }
        void ShowAddress()
        {
            string full=endpoint.Text;
            address.ToolTip=full;
            AutomationProperties.SetName(address,full);
            var face=new Typeface(address.FontFamily,address.FontStyle,address.FontWeight,address.FontStretch);
            double dpi=VisualTreeHelper.GetDpi(address).PixelsPerDip;
            Func<string,double> width=text=>new FormattedText(text,CultureInfo.CurrentUICulture,FlowDirection.LeftToRight,
                face,address.FontSize,address.Foreground,null,TextOptions.GetTextFormattingMode(address),dpi).Width;
            double size=width(full);
            // Reserve the separator and the longest listener label even before a check.
            const double inlineWidth=118, wrappedWidth=211;
            bool secondLine=size>inlineWidth;
            Grid.SetRow(addressGroup,secondLine?1:0);
            Grid.SetColumn(addressGroup,secondLine?0:1);
            Grid.SetColumnSpan(addressGroup,secondLine?2:1);
            address.MaxWidth=secondLine?wrappedWidth:inlineWidth;
            if(size<=address.MaxWidth){address.Text=full;return;}

            // Keep both the host prefix and the port, without splitting a Unicode character.
            var parts=new StringInfo(full);
            int lo=1,hi=parts.LengthInTextElements;
            string best="…";
            while(lo<hi)
            {
                int n=(lo+hi)/2;
                string candidate=parts.SubstringByTextElements(0,n/2)+"…"+parts.SubstringByTextElements(parts.LengthInTextElements-(n+1)/2);
                if(width(candidate)<=address.MaxWidth){best=candidate;lo=n+1;}
                else hi=n;
            }
            address.Text=best;
        }
        bool UpdateEndpoint()
        {
            var ep=Endpoint.Current();
            if(endpoint!=null && endpoint.Stamp==ep.Stamp) return false;
            endpoint=ep;
            ShowAddress();
            return true;
        }
        void Reading(TextBlock label,string text,bool? success)
        {
            label.Text=text;
            label.Foreground=Paint(success==true?Green:success==false?Red:Muted);
            if(label==port)
                portGroup.Visibility=String.IsNullOrEmpty(text) || text==address.Text?Visibility.Collapsed:Visibility.Visible;
            else
                Pick<System.Windows.Shapes.Path>(label.Name+"Mark").Data=
                    (Geometry)window.FindResource(success==true?"Success":success==false?"Failure":"Neutral");
        }
        void SetHistory(string value)
        {
            recentEvents=value;
            counts.Text=history.IsChecked==true?(value??"统计中…"):"所有会话";
            counts.ToolTip=counts.Text;
            if(report==null) return;
            report.RecentEvents=value;
            if(!busy && showingAdvice) Advice();
        }
        async void UpdateHistory()
        {
            // The log query has its own lifetime. Rechecking while it runs reuses the current read.
            if(closing) return;
            if(history.IsChecked!=true)
            {
                historyRequest++;
                readingHistory=false;
                SetHistory(null);
                return;
            }
            if(readingHistory) return;
            long request=++historyRequest;
            readingHistory=true;
            SetHistory(null);
            string value=await Task.Run(()=>Recent.Read(home));
            if(closing || request!=historyRequest || history.IsChecked!=true) return;
            readingHistory=false;
            SetHistory(value);
        }
        void ResetCheck()
        {
            ClearCheck(false);
        }
        void ClearCheck(bool checking)
        {
            var active=probeJob;
            probeJob=null;
            if(active!=null) active.Cancel();
            report=null;
            motion.SetChecking(checking);
            check.Content=checking?"检查中…":"检查连接";
            check.ToolTip=checking?"停止本次连接检查":CheckHint;
            copyHint.Stop();
            copy.Content="复制摘要";
            copy.IsEnabled=false;
            time.Text="";
            version.Visibility=Visibility.Collapsed;
            Reading(port,"",null);
            Reading(http,checking?"检查中…":"未检查",null);
            Reading(result,checking?"检查中…":"未检查",null);
            if(!busy) Footnote();
        }
        void Lock(bool state)
        {
            busy=state;
            toggle.IsEnabled=valid && !state;
            check.IsEnabled=!state && !String.IsNullOrEmpty(cli);
            copy.IsEnabled=!state && report!=null;
            history.IsEnabled=!state;
            refresh.IsEnabled=!state;
        }
        void Notify(string text,string tone)
        {
            showingAdvice=false;
            note.Text=text;
            note.Foreground=Paint(tone);
            note.ToolTip=text;
        }
        void Footnote()
        {
            if(configError!=null) Notify(configError,Red);
            else Notify(savedNote??DefaultNote,Muted);
        }
        void Mode(bool on)
        {
            enabled=on;
            toggle.IsChecked=on;
            motion.SetMode(on,saving);
        }
        static string Explain(Exception e)
        {
            if(e is UnauthorizedAccessException) return "没有权限访问 Codex 配置，请检查目录权限。";
            // Only our own fixed messages may reach the interface. OS errors can include private paths.
            switch(e.Message)
            {
                case "未找到可用的官方 Codex。请打开 Codex 后刷新。":
                case "配置已在其他位置更新，请刷新后再切换。":
                case "配置有变化，请刷新后重试。":
                case "配置正在保存，请稍后重试。":
                case "未找到 Codex 配置目录。":
                case "配置文件是链接，无法安全替换。":
                case "无法单独更新系统代理选项，请检查 Codex 配置。":
                case "备份文件是链接，无法安全替换。":
                case "Codex 配置已被其他程序更新，请刷新后重试。":
                case "未找到 Codex，请先打开 Codex。":
                case "当前 Codex 版本不支持系统代理选项。":
                case "Codex 读取配置超时，请稍后重试。":
                case "Codex 无法解析配置，请检查 config.toml。":
                    return e.Message;
            }
            if(e is IOException) return "配置文件正被占用或无法访问，请稍后刷新。";
            return "无法读取或保存设置，请检查 Codex 配置后刷新。";
        }
        bool ReadCurrent(out string observed)
        {
            ReadyCli();
            for(int attempt=0;attempt<2;attempt++)
            {
                observed=Stamp();
                bool on=Settings.Read(home,cli);
                if(observed!="?" && observed==Stamp()) return on;
            }
            throw new InvalidOperationException("配置有变化，请刷新后重试。");
        }
        async void Read(bool retry) {await ReadSettings(retry);}

        async Task ReadSettings(bool retry)
        {
            if(busy || closing) return;
            Lock(true);
            UpdateEndpoint();
            ResetCheck();
            if(retry)
            {
                cli=null;
                Notify("正在读取设置…",Muted);
                if(history.IsChecked==true) UpdateHistory();
            }
            try
            {
                string observed=null;
                bool on=await Task.Run(()=>ReadCurrent(out observed));
                if(closing) return;
                stamp=observed;
                if(!valid || enabled!=on) savedNote=null;
                configError=null;
                valid=true;Mode(on);Footnote();
            }
            catch(Exception e)
            {
                if(closing) return;
                valid=false;stamp=Stamp();toggle.IsChecked=null;
                motion.SetMode(false,false);
                configError=Explain(e);
                Footnote();
            }
            finally {if(!closing) Lock(false);}
        }

        async void Change(bool on)
        {
            if(busy || !valid || closing || on==enabled) return;
            bool focused=toggle.IsKeyboardFocused;
            saving=true;
            Lock(true);
            // Cancel outstanding work, but keep a completed report until the change is confirmed.
            if(probeJob!=null) ResetCheck();
            saveHint.Start();
            string prev=stamp,path=cli,observed=null;
            long originalCli=cliStamp;
            string failure=null;
            try
            {
                await Task.Run(()=>{
                    ReadyCli();
                    if(Stamp()!=prev && Settings.Read(home,cli)!=enabled)
                        throw new InvalidOperationException("配置已在其他位置更新，请刷新后再切换。");
                    Settings.Write(home,cli,on);
                    if(ReadCurrent(out observed)!=on)
                        throw new InvalidOperationException("配置有变化，请刷新后重试。");
                });
            }
            catch(Exception e) {failure=Explain(e);}
            if(failure==null)
            {
                stamp=observed;
                configError=null;
                UpdateEndpoint();
                ResetCheck();
                Mode(on);
                savedNote="已保存，请完全退出并重新打开 Codex 使设置生效。";
            }
            else
            {
                bool actual=enabled;
                try {actual=await Task.Run(()=>ReadCurrent(out observed));}
                catch {valid=false;}
                if(UpdateEndpoint() || !valid || observed!=prev || actual!=enabled || cli!=path || cliStamp!=originalCli)
                    ResetCheck();
                if(!valid || actual!=enabled) savedNote=null;
                stamp=valid?observed:Stamp();
                enabled=actual;
                toggle.IsChecked=valid?(bool?)actual:null;
                motion.SetMode(actual,false);
                configError=valid?failure:failure+"请刷新确认当前设置。";
            }
            saveHint.Stop();
            Footnote();
            saving=false;Lock(false);
            if(focused && valid && window.IsActive && (Keyboard.FocusedElement==null || Keyboard.FocusedElement==window))
                toggle.Focus();
        }

        bool InputsUnchanged(string original)
        {
            if(Stamp()!=original || !File.Exists(cli) || File.GetLastWriteTimeUtc(cli).Ticks!=cliStamp)
            {
                Read(true);
                return false;
            }
            if(!UpdateEndpoint()) return true;
            ResetCheck();
            Notify("代理设置已更改，请重新检查。",Muted);
            return false;
        }

        void CopySummary()
        {
            if(busy || closing || report==null || !InputsUnchanged(stamp)) return;
            copyHint.Stop();
            try
            {
                Clipboard.SetText(report.Summary());
                copy.Content="已复制";
                copyHint.Start();
            }
            catch { copy.Content="重新复制"; }
        }

        void Display(Report value)
        {
            report=value;
            report.RecentEvents=history.IsChecked==true?recentEvents:null;
            Doctor d=value.Result;
            bool socketOK=d.WebSocket.StartsWith("握手成功",StringComparison.Ordinal);
            bool httpOK=d.Http=="可达";
            Reading(http,d.Http,d.Http=="未知" || d.Http=="未检测"?(bool?)null:httpOK);
            Reading(result,d.WebSocket,d.WebSocket=="未知" || d.WebSocket=="未启用"?(bool?)null:socketOK);
            switch(value.WindowsProxy)
            {
                case "本机端口有监听": Reading(port,"监听中",true);break;
                case "本机端口未监听": Reading(port,"未监听",false);break;
                case "未检测到手动代理或脚本": Reading(port,"未启用",null);break;
                case "无法读取": Reading(port,"无法读取",false);break;
                case "本机代理": Reading(port,"未知",null);break;
                default: Reading(port,"未检测",null);break;
            }
            time.Text=value.Time;
            ShowVersion(value);
            Advice();
            motion.SetChecking(false);
            check.Content="重新检查";
            check.ToolTip=CheckHint;
            copy.IsEnabled=!busy;
        }
        void Advice()
        {
            Doctor d=report.Result;
            bool mismatch=valid && (d.Proxy=="已开启" || d.Proxy=="已关闭") && (d.Proxy=="已开启")!=enabled;
            if(mismatch) d.Advice="诊断读取的代理开关与保存状态不一致。请刷新并核对 Codex 配置目录。";
            bool failed=d.Http!="可达" || (!d.WebSocket.StartsWith("握手成功",StringComparison.Ordinal) && d.WebSocket!="未启用");
            Notify(report.Message(),failed || mismatch?Red:Muted);
            showingAdvice=true;
        }

        async void Verify()
        {
            if(busy || closing || String.IsNullOrEmpty(cli)) return;
            if(probeJob!=null){ResetCheck();return;}
            UpdateEndpoint();
            if(!InputsUnchanged(stamp)) return;
            ClearCheck(true);
            if(history.IsChecked==true) UpdateHistory();
            var job=new CancellationTokenSource();
            probeJob=job;
            string orig=stamp;
            string path=cli;
            Endpoint current=endpoint;
            try
            {
                var probe=await Task.Run(()=>Network.Check(home,path,current,false,job.Token));
                if(closing || probeJob!=job || !InputsUnchanged(orig)) return;
                Display(probe);
            }
            catch
            {
                if(!closing && probeJob==job)
                {
                    ResetCheck();
                    Notify("未能完成连接检查，请刷新后重试。",Red);
                }
            }
            finally
            {
                if(probeJob==job) probeJob=null;
                job.Dispose();
            }
        }
    }
}
