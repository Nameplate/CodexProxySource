package main

import (
	"runtime"
	"strings"
	"structs"
	"unicode"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type id = objc.ID
type sel = objc.SEL

type point struct {
	_    structs.HostLayout
	X, Y float64
}
type size struct {
	_    structs.HostLayout
	W, H float64
}
type rectangle struct {
	_      structs.HostLayout
	Origin point
	Size   size
}

const (
	width          = 460
	height         = 460
	headerY        = 41 // Leave a full line of space for the native traffic lights.
	resultMaxWidth = 197
	countsWidth    = 248

	// NSTextAlignmentRight uses the arm64 ABI value. On this target 1 is center.
	alignRight = 2
)

// Layout coordinates start at the top left of the content area.
func frame(x, y, w, h float64) rectangle {
	return rectangle{Origin: point{X: x, Y: height - y - h}, Size: size{W: w, H: h}}
}

func rightColumn(y, w, h float64) rectangle {
	// NSTextField insets its text by 2 points, placing the last glyph at x=433.
	return frame(435-w, y, w, h)
}

func resultFrames(y, measured float64) (badge, value rectangle) {
	const iconSize, gap = 16, 5
	value = rightColumn(y-8, min(measured, resultMaxWidth), 20)
	badge = frame(value.Origin.X-gap-iconSize, y-iconSize/2, iconSize, iconSize)
	return badge, value
}

func init()                                  { runtime.LockOSThread() }
func class(name string) id                   { return id(objc.GetClass(name)) }
func send(v id, name string, args ...any) id { return v.Send(objc.RegisterName(name), args...) }
func flag(v id, name string) bool            { return objc.Send[bool](v, objc.RegisterName(name)) }
func ns(s string) id                         { return send(class("NSString"), "stringWithUTF8String:", s) }
func stringOf(v id) string {
	if v == 0 {
		return ""
	}
	return objc.Send[string](send(v, "description"), objc.RegisterName("UTF8String"))
}

const (
	ink       = 0x1C2124
	secondary = 0x697078
	white     = 0xFFFFFF
	success   = 0x0C8C69
	alert     = 0xC4473E
	semibold  = 0.30
)

func rgba(rgb int, alpha float64) id {
	return send(class("NSColor"), "colorWithSRGBRed:green:blue:alpha:", float64(rgb>>16)/255, float64(rgb>>8&255)/255, float64(rgb&255)/255, alpha)
}
func color(rgb int) id { return rgba(rgb, 1) }
func cg(rgb int) id    { return send(color(rgb), "CGColor") }
func font(s string, sz, weight float64) id {
	// Use the Windows faces when installed, without bundling platform fonts.
	latin, han, fallback := "SegoeUI", "MicrosoftYaHeiUI", "PingFangSC-Regular"
	if weight >= semibold {
		latin, han, fallback = "SegoeUI-Semibold", "MicrosoftYaHeiUI-Bold", "PingFangSC-Semibold"
	}
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		if f := send(class("NSFont"), "fontWithName:size:", ns(han), sz); f != 0 {
			return f
		}
		if !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Latin, r) }) {
			if f := send(class("NSFont"), "fontWithName:size:", ns(fallback), sz); f != 0 {
				return f
			}
		}
	}
	if f := send(class("NSFont"), "fontWithName:size:", ns(latin), sz); f != 0 {
		return f
	}
	return send(class("NSFont"), "systemFontOfSize:weight:", sz, weight)
}
func digits(sz float64) id {
	if f := send(class("NSFont"), "fontWithName:size:", ns("Consolas"), sz); f != 0 {
		return f
	}
	return send(class("NSFont"), "monospacedSystemFontOfSize:weight:", sz, 0.0)
}
func text(field id, s string)   { send(field, "setStringValue:", ns(s)) }
func enable(control id, b bool) { send(control, "setEnabled:", b) }
func state(control id, b bool) {
	n := 0
	if b {
		n = 1
	}
	send(control, "setState:", n)
}
func checked(control id) bool { return send(control, "state") == 1 }

var copyProxies func(store id) id

func currentEndpoint() Endpoint {
	// A NULL dynamic store asks SystemConfiguration for a temporary session.
	d := copyProxies(0)
	if d == 0 {
		return Endpoint{Text: "无法读取"}
	}
	defer send(d, "release")
	keys := []string{"HTTPEnable", "HTTPProxy", "HTTPPort", "HTTPSEnable", "HTTPSProxy", "HTTPSPort",
		"SOCKSEnable", "SOCKSProxy", "SOCKSPort", "ProxyAutoConfigEnable", "ProxyAutoDiscoveryEnable"}
	m := make(map[string]string, len(keys))
	for _, k := range keys {
		m[k] = stringOf(send(d, "objectForKey:", ns(k)))
	}
	return parseProxy(m, stringOf(d))
}

func pool() id { return send(class("NSAutoreleasePool"), "new") }
func (u *controller) add(v id, rect rectangle) id {
	send(v, "setFrame:", rect)
	send(u.content, "addSubview:", v)
	return v
}
func (u *controller) label(s string, rect rectangle, sz, weight float64, align, tint int) id {
	v := send(class("NSTextField"), "labelWithString:", ns(s))
	send(v, "setFont:", font(s, sz, weight))
	send(v, "setAlignment:", align)
	send(v, "setLineBreakMode:", 4)
	send(v, "setTextColor:", color(tint))
	return u.add(v, rect)
}

func wrapField(field id, width float64, lines int) {
	send(field, "setPreferredMaxLayoutWidth:", width)
	send(field, "setMaximumNumberOfLines:", lines)
	cell := send(field, "cell")
	send(cell, "setUsesSingleLineMode:", false)
	send(cell, "setWraps:", true)
	send(cell, "setLineBreakMode:", 0)
}

func menuItem(menu id, name, action, key string, target id) id {
	v := send(menu, "addItemWithTitle:action:keyEquivalent:", ns(name), objc.RegisterName(action), ns(key))
	send(v, "setTarget:", target)
	return v
}
func (u *controller) menu(app id) {
	bar := send(class("NSMenu"), "new")
	submenu := func(name string) id {
		item := send(bar, "addItemWithTitle:action:keyEquivalent:", ns(name), sel(0), ns(""))
		sub := send(send(class("NSMenu"), "alloc"), "initWithTitle:", ns(name))
		send(item, "setSubmenu:", sub)
		send(sub, "release")
		return sub
	}
	main := submenu("Codex 代理开关")
	menuItem(main, "关于 Codex 代理开关", "orderFrontStandardAboutPanel:", "", app)
	send(main, "addItem:", send(class("NSMenuItem"), "separatorItem"))
	menuItem(main, "隐藏 Codex 代理开关", "hide:", "h", app)
	menuItem(main, "退出 Codex 代理开关", "terminate:", "q", app)
	window := submenu("窗口")
	menuItem(window, "刷新设置", "reload:", "r", u.target)
	menuItem(window, "拷贝摘要", "copyReport:", "c", u.target)
	send(window, "addItem:", send(class("NSMenuItem"), "separatorItem"))
	menuItem(window, "最小化", "performMiniaturize:", "m", u.window)
	menuItem(window, "关闭", "performClose:", "w", u.window)
	send(app, "setMainMenu:", bar)
	send(bar, "release")
}

func (u *controller) layout(app id) {
	// Keep AppKit's titlebar controls, without a second title bar.
	const fullSizeContentView = 1 << 15
	win := send(send(class("NSWindow"), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		frame(0, 0, width, height), 7|fullSizeContentView, 2, false)
	u.window = win
	send(win, "setReleasedWhenClosed:", false)
	send(win, "setTitle:", ns("Codex 代理开关"))
	send(win, "setTitleVisibility:", 1)
	send(win, "setTitlebarAppearsTransparent:", true)
	send(win, "setBackgroundColor:", color(white))
	send(win, "setDelegate:", u.target)
	send(win, "setMovableByWindowBackground:", true)
	// Keep the artwork and controls in one top-anchored coordinate system.
	// Only the footer extends below it if a message needs more lines.
	root := send(win, "contentView")
	u.content = send(send(class("NSView"), "alloc"), "initWithFrame:", frame(0, 0, width, height))
	send(root, "addSubview:", u.content)
	send(u.content, "release")
	u.menu(app)
	commit := transaction()
	u.drawPanel()
	glyph(u.art.root, "terminal", 32.5, headerY, 0x1B2926)
	u.label("Codex 代理开关", frame(52, headerY-10, 220, 22), 15, semibold, 0, ink)

	u.label("跟随系统代理", frame(103, 74.5, 237, 28), 20, semibold, 0, ink)
	u.platform = u.label("macOS 代理  ·", frame(103, 103.5, 101, 20), 13, 0, 0, secondary)
	u.address = u.label("", frame(186, 103.5, 145, 20), 13.5, 0, 0, secondary)
	send(u.address, "setFont:", digits(13.5))
	send(u.address, "setLineBreakMode:", 5)
	send(u.address, "setSelectable:", true)
	u.listener = u.label("", frame(310, 103.5, 66, 20), 12.5, 0, 0, secondary)

	u.label("连接诊断", frame(21, 161.5, 175, 22), 15, semibold, 0, ink)
	u.details = u.label("", rightColumn(163, 79, 21), 13, 0, alignRight, secondary)
	send(u.details, "setFont:", digits(13))
	for i, row := range []struct {
		name, icon string
		y          float64
	}{
		{"HTTP 访问", "http", 204},
		{"WebSocket", "websocket", 244},
	} {
		glyph(u.art.root, row.icon, 34, row.y, 0x525E5B)
		u.label(row.name, frame(65, row.y-8.5, 143, 21), 14.5, 0, 0, ink)
		badge, value := resultFrames(row.y, resultMaxWidth)
		u.rows[i] = diagnosticRow{
			y:     row.y,
			badge: glyph(u.art.root, "neutral", badge.Origin.X+8, row.y, secondary),
			value: u.label("", value, 14, 0, alignRight, secondary),
		}
	}
	u.label("统计近 15 分钟重连", frame(48, 294, 136, 21), 14, 0, 0, ink)
	u.counts = u.label("所有会话", rightColumn(294.5, countsWidth, 21), 13, 0, alignRight, secondary)
	wrapField(u.counts, countsWidth, 2)
	u.switches()
	u.info = glyph(u.art.root, "info", 31.5, 426.5, secondary)
	u.note = footerLabel(root, "", 13)
	u.version = footerLabel(root, "Codex 未知", 12)
	send(u.version, "setHidden:", true)
	commit()
	send(win, "setAutorecalculatesKeyViewLoop:", false)
	keys := []id{u.reload, u.toggle, u.address, u.history, u.copy, u.check}
	for i, v := range keys {
		send(v, "setNextKeyView:", keys[(i+1)%len(keys)])
	}
	send(win, "setInitialFirstResponder:", id(0))
	send(win, "center")
}

func main() {
	for _, lib := range []string{"Cocoa", "QuartzCore", "CoreGraphics", "SystemConfiguration"} {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+lib+".framework/"+lib, purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			panic(err)
		}
		if lib == "CoreGraphics" {
			registerPaths(h)
		}
		if lib == "SystemConfiguration" {
			purego.RegisterLibFunc(&copyProxies, h, "SCDynamicStoreCopyProxies")
		}
	}
	outer := pool()
	defer send(outer, "drain")
	app := send(class("NSApplication"), "sharedApplication")
	send(app, "setActivationPolicy:", 0)
	u := newController()
	u.attach()
	send(app, "setDelegate:", u.target)
	u.layout(app)
	u.start()
	send(app, "run")
}
