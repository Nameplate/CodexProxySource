package main

import (
	"github.com/ebitengine/purego/objc"
)

func (u *controller) switches() {
	u.buttons = make(map[id]*actionButton)
	method := func(name string, fn any) objc.MethodDef { return objc.MethodDef{Cmd: objc.RegisterName(name), Fn: fn} }
	inside := func(v, event id) bool {
		p := objc.Send[point](event, objc.RegisterName("locationInWindow"))
		p = objc.Send[point](v, objc.RegisterName("convertPoint:fromView:"), p, id(0))
		b := objc.Send[rectangle](v, objc.RegisterName("bounds"))
		return p.X >= 0 && p.X < b.Size.W && p.Y >= 0 && p.Y < b.Size.H
	}
	focus := func(v id, show bool) {
		l := u.art.switchFocus
		if v == u.history {
			l = u.art.historyFocus
		} else if button := u.buttons[v]; button != nil {
			l = button.focus
		}
		value := 0.
		if show {
			value = 1
		}
		defer transaction()()
		animate(l, "opacity", number(value), 0)
	}
	down := func(v id, key bool) {
		if !flag(v, "isEnabled") || u.motion.pressed != 0 {
			return
		}
		send(u.window, "makeFirstResponder:", v)
		if !key {
			focus(v, false)
		}
		u.motion.pressed = v
		u.motion.keyHeld = key
		u.motion.pressedInside = true
		u.pressControl(v, true)
	}
	up := func(v id, activate bool) {
		if u.motion.pressed != v {
			return
		}
		activate = activate && flag(v, "isEnabled")
		u.motion.pressed = 0
		u.motion.keyHeld = false
		u.pressControl(v, false)
		if activate {
			if v == u.toggle || v == u.history {
				state(v, !checked(v))
			}
			send(v, "sendAction:to:", send(v, "action"), u.target)
		}
	}
	hover := func(v id, over bool) {
		if b := u.buttons[v]; b != nil {
			b.hover = over
			u.paintButton(v)
		} else if v == u.history && !checked(v) {
			defer transaction()()
			edge := 0xA7AFB1
			if over && flag(v, "isEnabled") {
				edge = success
			}
			send(u.art.box, "setBorderColor:", cg(edge))
		}
	}
	cls, err := objc.RegisterClass("CPProxyButton", objc.GetClass("NSButton"), nil, nil, []objc.MethodDef{
		method("acceptsFirstResponder", func(v id, _ sel) bool { return flag(v, "isEnabled") }),
		method("becomeFirstResponder", func(v id, _ sel) bool {
			focus(v, true)
			return true
		}),
		method("resignFirstResponder", func(v id, _ sel) bool {
			up(v, false)
			focus(v, false)
			return true
		}),
		method("mouseDown:", func(v id, _ sel, e id) {
			if inside(v, e) {
				down(v, false)
			}
		}),
		method("mouseEntered:", func(v id, _ sel, e id) { hover(v, true) }),
		method("mouseExited:", func(v id, _ sel, e id) { hover(v, false) }),
		method("resetCursorRects", func(v id, _ sel) {
			if flag(v, "isEnabled") {
				bounds := objc.Send[rectangle](v, objc.RegisterName("bounds"))
				send(v, "addCursorRect:cursor:", bounds, send(class("NSCursor"), "pointingHandCursor"))
			}
		}),
		method("mouseUp:", func(v id, _ sel, e id) {
			if u.motion.keyHeld {
				return
			}
			up(v, inside(v, e))
		}),
		method("mouseDragged:", func(v id, _ sel, e id) {
			if v != u.motion.pressed || u.motion.keyHeld {
				return
			}
			over := inside(v, e)
			if over != u.motion.pressedInside {
				u.motion.pressedInside = over
				u.pressControl(v, over)
			}
		}),
		method("keyDown:", func(v id, s sel, e id) {
			switch send(e, "keyCode") {
			case 49:
				focus(v, true)
				if !flag(e, "isARepeat") {
					down(v, true)
				}
			case 53:
				up(v, false)
			default:
				v.SendSuper(s, e)
			}
		}),
		method("keyUp:", func(v id, s sel, e id) {
			if send(e, "keyCode") == 49 && u.motion.keyHeld {
				up(v, true)
			} else {
				v.SendSuper(s, e)
			}
		}),
	})
	if err != nil {
		panic(err)
	}
	makeControl := func(r rectangle, label, action, icon string) id {
		v := send(send(id(cls), "alloc"), "initWithFrame:", r)
		if icon == "" {
			send(v, "setButtonType:", 3)
		} else {
			u.actionArt(v, r, icon)
		}
		send(v, "setBordered:", false)
		send(v, "setTransparent:", true)
		send(v, "setTitle:", ns(""))
		send(v, "setTarget:", u.target)
		send(v, "setAction:", objc.RegisterName(action))
		send(v, "setAccessibilityElement:", true)
		send(v, "setAccessibilityLabel:", ns(label))
		send(v, "setFocusRingType:", 1)
		send(u.content, "addSubview:", v)
		// Mouse entry/exit while active, following the visible bounds.
		area := send(send(class("NSTrackingArea"), "alloc"), "initWithRect:options:owner:userInfo:",
			rectangle{}, 0x01|0x20|0x200, v, id(0))
		send(v, "addTrackingArea:", area)
		send(area, "release")
		send(v, "release")
		return v
	}
	u.toggle = makeControl(frame(384, 82, 50, 28), "跟随系统代理", "toggle:", "")
	u.history = makeControl(historyFrame(), "统计近 15 分钟重连", "history:", "")
	send(u.history, "setToolTip:", ns("统计当前配置目录下所有会话的重试和 HTTP 回退次数。"))
	u.reload = makeControl(frame(414, headerY-16, 32, 32), "刷新设置", "reload:", "refresh")
	send(u.reload, "setToolTip:", ns("刷新设置"))
	u.copy = makeControl(frame(21, 331, 158, 42), "复制摘要", "copyReport:", "copy")
	u.title(u.copy, "复制摘要")
	send(u.copy, "setToolTip:", ns("仅复制检查结果，不含账号、代理地址或日志原文。"))
	u.check = makeControl(frame(193, 331, 244, 42), "检查连接", "probe:", "pulse")
	u.title(u.check, "检查连接")
	send(u.check, "setKeyEquivalent:", ns("\r"))
}

func (u *controller) cancelPress() {
	v := u.motion.pressed
	u.motion.pressed = 0
	u.motion.keyHeld = false
	if v != 0 {
		u.pressControl(v, false)
	}
}
