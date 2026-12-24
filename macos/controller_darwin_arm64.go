package main

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
)

const (
	idle = iota
	loading
	saving
	probing
)

type configStamp struct {
	exists  bool
	size    int64
	changed time.Time
}

func fileStamp(path string) configStamp {
	if path != "" {
		if f, err := os.Lstat(path); err == nil {
			return configStamp{true, f.Size(), f.ModTime()}
		}
	}
	return configStamp{}
}

type outcome struct {
	cli             string
	valid, enabled  bool
	stamp, cliStamp configStamp
	err             error
	report          Report
}

type diagnosticRow struct {
	y            float64
	badge, value id
}

// All AppKit objects and operation state belong to the main thread. Workers
// receive snapshots and send plain values; cancelling detaches the old result.
type controller struct {
	versionResult                                                       chan string
	cancelVersion                                                       context.CancelFunc
	restart                                                             bool
	target, window, content, toggle, version, timer, platform, listener id
	address, history, counts, reload, copy, check, note, details, info  id
	buttons                                                             map[id]*actionButton
	footerExtra                                                         float64
	rows                                                                [2]diagnosticRow
	art                                                                 panelArt
	motion                                                              motion
	cancelRecent                                                        context.CancelFunc
	recentResult                                                        chan recentReading
	recent                                                              recentReading
	report                                                              *Report
	savingAt, copyUntil                                                 time.Time
	home, cli                                                           string
	stamp, cliStamp                                                     configStamp
	ep                                                                  Endpoint
	enabled, valid                                                      bool
	mode                                                                int
	closing, presented                                                  bool
	nextWatch                                                           time.Time
	result                                                              chan outcome
	cancel                                                              context.CancelFunc
	baseNote                                                            string
	baseError                                                           bool
}

func newController() *controller {
	return &controller{baseNote: "切换后，请完全退出并重新打开 Codex。"}
}

func (u *controller) attach() {
	action := func(name string, fn func()) objc.MethodDef {
		return objc.MethodDef{Cmd: objc.RegisterName(name + ":"), Fn: func(id, sel, id) {
			if !u.closing {
				fn()
			}
		}}
	}
	cls, err := objc.RegisterClass("CPProxyController", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		action("toggle", u.toggleSetting), action("probe", u.probe), action("history", u.historyChanged),
		action("copyReport", u.copyReport), action("reload", u.refresh), action("tick", u.tick),
		action("slowSave", u.slowSave), action("copyDone", u.copyDone),
		action("windowDidChangeOcclusionState", u.visibility),
		action("windowDidMiniaturize", u.visibility),
		action("windowDidDeminiaturize", u.visibility),
		action("windowDidResignKey", u.cancelPress),
		action("applicationDidHide", u.visibility),
		action("applicationDidUnhide", u.visibility),
		{Cmd: objc.RegisterName("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(id, sel, id) bool { return true }},
		{Cmd: objc.RegisterName("windowShouldClose:"), Fn: func(id, sel, id) bool { return u.mayQuit() }},
		{Cmd: objc.RegisterName("applicationShouldTerminate:"), Fn: func(id, sel, id) uint64 {
			if u.mayQuit() {
				return 1
			}
			return 0
		}},
		{Cmd: objc.RegisterName("applicationWillTerminate:"), Fn: func(id, sel, id) {
			u.closing = true
			if u.cancelVersion != nil {
				u.cancelVersion()
			}
			u.stop()
			u.stopRecent()
			u.visibility()
			send(u.timer, "invalidate")
			send(u.window, "makeFirstResponder:", id(0))
			send(u.window, "setContentView:", id(0))
			send(class("NSObject"), "cancelPreviousPerformRequestsWithTarget:", u.target)
		}},
	})
	if err != nil {
		panic(err)
	}
	u.target = send(id(cls), "new")
}
func (u *controller) mayQuit() bool {
	if u.mode == saving {
		u.message("正在保存，请稍候。", false)
		return false
	}
	return true
}
func (u *controller) start() {
	u.timer = send(class("NSTimer"), "scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:",
		2.0, u.target, objc.RegisterName("tick:"), id(0), true)
	u.visibility()
	u.refresh()
}

func (u *controller) controls() {
	active := u.mode == idle || u.mode == probing
	enable(u.toggle, u.valid && active)
	enable(u.reload, active)
	enable(u.history, u.home != "" && active)
	enable(u.check, u.cli != "" && active)
	copyable := u.mode == idle && u.report != nil
	enable(u.copy, copyable)
	defer transaction()()
	for v := range u.buttons {
		u.paintButton(v)
	}
	opacity := float32(.56)
	if u.home != "" && active {
		opacity = 1
	}
	send(u.art.box, "setOpacity:", opacity)
}
func cellWidth(field id) float64 {
	return math.Ceil(objc.Send[size](send(field, "cell"), objc.RegisterName("cellSize")).W)
}
func (u *controller) message(s string, warn bool) {
	tint := secondary
	if warn {
		tint = alert
	}
	text(u.note, s)
	send(u.note, "setToolTip:", ns(s))
	send(u.note, "setTextColor:", color(tint))
	defer transaction()()
	send(u.info, "setStrokeColor:", cg(tint))
	u.layoutFooter()
}
func (u *controller) row(index int, s string, tint int) {
	row := u.rows[index]
	icon := "neutral"
	switch tint {
	case success:
		icon = "success"
	case alert:
		icon = "failure"
	}
	text(row.value, s)
	badge, value := resultFrames(row.y, cellWidth(row.value))
	send(row.value, "setFrame:", value)
	send(row.value, "setTextColor:", color(tint))
	send(row.value, "setToolTip:", ns(s))
	defer transaction()()
	send(row.badge, "setFrame:", badge)
	setGlyph(row.badge, icon, tint)
}

// Reserve listener space before the first result. The address never moves
// on completion, even when an IPv6 address needs the second line.
func (u *controller) addressLabel(status string, tint int) {
	value := u.ep.Text
	text(u.address, value)
	measured := cellWidth(u.address)
	text(u.platform, "macOS 代理  ·")
	x, y := 103.+cellWidth(u.platform)+4, 103.5
	limit := 315. - x
	if measured > limit {
		text(u.platform, "macOS 代理")
		x, y, limit = 103, 124, 211
	}
	send(u.platform, "setFrame:", frame(103, 103.5, cellWidth(u.platform), 19))
	send(u.address, "setFrame:", frame(x, y, min(limit, measured), 19))
	send(u.address, "setToolTip:", ns(value))
	send(u.address, "setAccessibilityLabel:", ns(value))
	send(u.listener, "setHidden:", status == "")
	if status != "" {
		send(u.listener, "setFrame:", frame(x+min(limit, measured)+3, y, 66, 19))
		send(u.listener, "setTextColor:", color(tint))
		text(u.listener, "·  "+status)
	}
}
func (u *controller) clear() {
	u.report = nil
	u.copyUntil = time.Time{}
	u.title(u.copy, "复制摘要")
	u.title(u.check, "检查连接")
	send(u.check, "setToolTip:", id(0))
	u.progress()
	text(u.details, "")
	u.addressLabel("", secondary)
	u.row(0, "未检查", secondary)
	u.row(1, "未检查", secondary)
	u.message(u.baseNote, u.baseError)
	u.controls()
}
func (u *controller) slowSave() {
	if u.mode == saving && time.Since(u.savingAt) >= 180*time.Millisecond {
		u.tick()
		if u.mode == saving {
			u.message("正在保存设置…", false)
		}
	}
}
func (u *controller) stop() {
	if u.cancel != nil {
		u.cancel()
	}
	u.cancel = nil
	u.result = nil
	u.mode = idle
}
func (u *controller) begin(mode int, work func(context.Context) outcome) {
	u.stop()
	u.mode = mode
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan outcome, 1)
	u.cancel = cancel
	u.result = ch
	if mode == saving {
		u.savingAt = time.Now()
		u.controls()
		send(u.target, "performSelector:withObject:afterDelay:", objc.RegisterName("slowSave:"), id(0), .18)
	} else {
		u.clear()
		if mode == loading {
			u.route(false)
		}
	}
	target := u.target
	go func() {
		result := work(ctx)
		if ctx.Err() != nil {
			return
		}
		ch <- result
		wake(target)
	}()
}
func wake(target id) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer send(pool(), "drain")
	send(target, "performSelectorOnMainThread:withObject:waitUntilDone:", objc.RegisterName("tick:"), id(0), false)
}
func locate(ctx context.Context) (string, error) {
	limit, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cli, err := findCLI(limit)
	if limit.Err() != nil {
		return "", errors.New("查找 Codex 超时，请稍后刷新。")
	}
	return cli, err
}
func (u *controller) requestVersion() {
	if u.cancelVersion != nil {
		u.cancelVersion()
	}
	u.versionResult = nil
	text(u.version, "Codex 未知")
	send(u.version, "setToolTip:", id(0))
	if u.cli == "" || fileStamp(u.cli) != u.cliStamp {
		return
	}
	home, cli := u.home, u.cli
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	u.cancelVersion = cancel
	ch := make(chan string, 1)
	u.versionResult = ch
	target := u.target
	go func() {
		defer cancel()
		out, err := runCLI(ctx, home, cli, "--version")
		value := ""
		if m := doctorVersion.FindSubmatch(bytes.TrimSpace(out)); err == nil && m != nil {
			value = string(m[1])
		}
		ch <- value
		if ctx.Err() == nil {
			wake(target)
		}
	}()
}

func (u *controller) showVersion(s string) {
	if s != "" && s != "未知" {
		text(u.version, "Codex "+s)
		send(u.version, "setToolTip:", ns("Codex "+s))
		if u.report != nil {
			u.layoutFooter()
		}
	}
}

func (r *outcome) readCurrent(ctx context.Context, home string) {
	path := filepath.Join(home, "config.toml")
	for i := 0; i < 2; i++ {
		r.stamp = fileStamp(path)
		on, err := readSetting(ctx, home, r.cli)
		if fileStamp(path) != r.stamp {
			continue
		}
		r.valid, r.enabled = err == nil, on
		if r.err == nil {
			r.err = err
		}
		return
	}
	r.err = errSettingChanged
}

func (u *controller) refresh() {
	if u.mode == saving || u.mode == loading {
		return
	}
	u.stopRecent()
	u.home, _ = homeDir()
	home := u.home
	u.ep = currentEndpoint()
	u.begin(loading, func(ctx context.Context) outcome {
		var r outcome
		if home == "" {
			r.err = errors.New("未找到有效的 Codex 配置目录。")
			return r
		}
		r.cli, r.err = locate(ctx)
		r.cliStamp = fileStamp(r.cli)
		r.stamp = fileStamp(filepath.Join(home, "config.toml"))
		if r.err == nil {
			r.readCurrent(ctx, home)
		}
		return r
	})
}

func (u *controller) toggleSetting() {
	state(u.toggle, u.enabled)
	if !u.valid || (u.mode != idle && u.mode != probing) {
		return
	}
	if u.mode == probing {
		u.stop()
		u.clear()
	}
	want := !u.enabled
	home, stamp := u.home, u.stamp
	u.begin(saving, func(ctx context.Context) outcome {
		var r outcome
		path := filepath.Join(home, "config.toml")
		r.cli, r.err = locate(ctx)
		r.cliStamp = fileStamp(r.cli)
		if r.err == nil {
			if fileStamp(path) != stamp {
				r.err = errSettingChanged
			} else {
				r.err = writeSetting(ctx, home, r.cli, want)
			}
		}
		r.stamp = fileStamp(path)
		if r.cli != "" {
			r.readCurrent(ctx, home)
			if r.err == nil && r.enabled != want {
				r.err = errSettingChanged
			}
		}
		return r
	})
}

func (u *controller) changed() bool {
	if u.home == "" {
		return false
	}
	if fileStamp(filepath.Join(u.home, "config.toml")) != u.stamp || fileStamp(u.cli) != u.cliStamp {
		u.refresh()
		return true
	}
	ep := currentEndpoint()
	if ep.Stamp != u.ep.Stamp {
		u.stop()
		u.ep = ep
		u.clear()
		return true
	}
	return false
}
func (u *controller) probe() {
	if u.mode == probing {
		u.stop()
		u.clear()
		return
	}
	if u.mode != idle || u.cli == "" {
		return
	}
	u.changed()
	if u.mode != idle {
		return
	}
	home, ep := u.home, u.ep
	u.begin(probing, func(ctx context.Context) outcome {
		cli, err := locate(ctx)
		if err != nil {
			return outcome{err: err}
		}
		// Statistics can be switched independently, even during a network probe.
		return outcome{cli: cli, report: diagnose(ctx, home, cli, ep, false)}
	})
	u.title(u.check, "检查中…")
	send(u.check, "setToolTip:", ns("停止本次连接检查"))
	u.row(0, "检查中…", secondary)
	u.row(1, "检查中…", secondary)
	if checked(u.history) && u.recentResult == nil {
		u.readRecent()
	}
}

// Each change of scope gets a fresh channel. A late SQLite read has no
// route back into a newer result or a different configuration directory.
type recentReading struct {
	counts   string
	fallback bool
}

func (u *controller) stopRecent() {
	if u.cancelRecent != nil {
		u.cancelRecent()
	}
	u.cancelRecent = nil
	u.recentResult = nil
}
func (u *controller) historyChanged() {
	u.markHistory()
	u.readRecent()
}
func (u *controller) readRecent() {
	u.stopRecent()
	u.recent = recentReading{}
	if !checked(u.history) {
		u.updateCounts("所有会话")
		return
	}
	if u.home == "" {
		u.updateCounts("日志不可用")
		return
	}
	u.updateCounts("统计中…")
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan recentReading, 1)
	u.cancelRecent, u.recentResult = cancel, ch
	home, target := u.home, u.target
	go func() {
		counts, fallback := recentCounts(ctx, home)
		if ctx.Err() == nil {
			ch <- recentReading{counts, fallback}
			wake(target)
		}
	}()
}
func (u *controller) updateCounts(s string) {
	text(u.counts, s)
	h := min(48, fieldHeight(u.counts, 21))
	send(u.counts, "setFrame:", rightColumn(294.5-(h-21)/2, countsWidth, h))
	send(u.counts, "setToolTip:", ns(s))
	if u.report != nil {
		u.reportAdvice()
	}
}
func (u *controller) currentReport() Report {
	r := *u.report
	r.Recent = u.recent.counts
	if u.recent.fallback {
		r.Advice = "近 15 分钟内有会话改用 HTTP。" + r.Advice
	}
	return r
}
func (u *controller) reportAdvice() {
	r := u.currentReport()
	send(u.check, "setToolTip:", ns(r.Advice))
	if u.baseError {
		u.message(u.baseNote, true)
		return
	}
	if u.mode == saving {
		return
	}
	warn := !strings.HasPrefix(r.WebSocket, "握手成功") && r.WebSocket != "未启用" || r.HTTP != "可达" || strings.Contains(r.Advice, "状态不一致")
	u.message(r.Advice, warn)
}

func (u *controller) showReport(r Report) {
	ok := strings.HasPrefix(r.WebSocket, "握手成功")
	field := func(index int, s string, ok bool) {
		tint := alert
		if ok {
			tint = success
		} else if s == "未知" || s == "未启用" || s == "未检测" {
			tint = secondary
		}
		u.row(index, s, tint)
	}
	switch r.SystemProxy {
	case "本机端口有监听":
		u.addressLabel("监听中", success)
	case "本机端口未监听":
		u.addressLabel("未监听", alert)
	case "本机端口不可达":
		u.addressLabel("不可达", alert)
	default:
		u.addressLabel("未检测", secondary)
	}
	field(0, r.HTTP, r.HTTP == "可达")
	field(1, r.WebSocket, ok)

	mismatch := u.valid && (r.Proxy == "已开启" || r.Proxy == "已关闭") && (r.Proxy == "已开启") != u.enabled
	if mismatch {
		r.Advice = "诊断读取的系统代理开关与保存状态不一致，请刷新并核对配置目录。"
	}
	u.report = &r
	u.title(u.check, "重新检查")
	u.progress()
	u.reportAdvice()
	text(u.details, r.Time)

	u.showVersion(r.Version)
	u.controls()
}

func (u *controller) copyDone() {
	if !u.copyUntil.IsZero() && time.Now().After(u.copyUntil) {
		u.title(u.copy, "复制摘要")
		u.copyUntil = time.Time{}
	}
}
func (u *controller) tick() {
	u.visibility()
	u.copyDone()
	select {
	case recent := <-u.recentResult:
		u.stopRecent()
		if checked(u.history) {
			u.recent = recent
			u.updateCounts(recent.counts)
		}
	default:
	}
	select {
	case version := <-u.versionResult:
		u.versionResult = nil
		if stringOf(send(u.version, "stringValue")) == "Codex 未知" && fileStamp(u.cli) == u.cliStamp {
			u.showVersion(version)
		}
	default:
	}
	select {
	case r := <-u.result:
		mode := u.mode
		u.stop()
		if mode == probing {
			if u.changed() {
				return
			}
			if r.err != nil {
				u.clear()
				u.message(r.err.Error(), true)
				return
			}
			if r.cli != u.cli {
				u.refresh()
				return
			}
			u.showReport(r.report)
		} else {
			if r.valid && (fileStamp(filepath.Join(u.home, "config.toml")) != r.stamp || fileStamp(r.cli) != r.cliStamp) {
				r.valid = false
				r.err = errSettingChanged
			}
			ep := currentEndpoint()
			keep := mode == saving && r.err != nil && r.valid && r.enabled == u.enabled && r.stamp == u.stamp &&
				ep.Stamp == u.ep.Stamp && r.cli == u.cli && fileStamp(r.cli) == u.cliStamp
			refreshVersion := u.cli != r.cli || u.cliStamp != r.cliStamp || (mode == loading && stringOf(send(u.version, "stringValue")) == "Codex 未知")
			u.cli, u.stamp, u.cliStamp = r.cli, r.stamp, r.cliStamp
			if refreshVersion {
				u.requestVersion()
			}
			if !r.valid || (r.enabled != u.enabled && mode != saving) {
				u.restart = false
			}
			if r.valid || mode != saving {
				u.enabled = r.enabled
			}
			u.valid, u.ep = r.valid, ep
			if r.err != nil {
				u.baseNote, u.baseError = r.err.Error(), true
			} else {
				u.restart = u.restart || mode == saving
				u.baseNote, u.baseError = "切换后，请完全退出并重新打开 Codex。", false
				if u.restart {
					u.baseNote = "已保存，请完全退出并重新打开 Codex 使设置生效。"
				}
			}
			if keep {
				u.message(u.baseNote, true)
				u.controls()
			} else {
				u.clear()
			}
			if !keep {
				u.readRecent()
			}
			u.route(mode == saving && r.err == nil)
			if !u.presented {
				u.presented = true
				send(u.window, "makeKeyAndOrderFront:", id(0))
				send(send(class("NSApplication"), "sharedApplication"), "activateIgnoringOtherApps:", true)
			}
		}
	default:
	}
	if time.Now().After(u.nextWatch) && (u.mode == idle || u.mode == probing) {
		u.nextWatch = time.Now().Add(2 * time.Second)
		u.changed()
	}
}

func (u *controller) copyReport() {
	if u.mode != idle || u.report == nil || u.changed() {
		return
	}
	u.copyUntil = time.Now().Add(1500 * time.Millisecond)
	send(u.target, "performSelector:withObject:afterDelay:", objc.RegisterName("copyDone:"), id(0), 1.5)
	board := send(class("NSPasteboard"), "generalPasteboard")
	send(board, "clearContents")
	if objc.Send[bool](board, objc.RegisterName("setString:forType:"), ns(u.currentReport().Summary()), ns("public.utf8-plain-text")) {
		u.title(u.copy, "已复制")
	} else {
		u.title(u.copy, "重新复制")
	}
}
