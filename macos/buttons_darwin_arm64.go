package main

import (
	"math"

	"github.com/ebitengine/purego/objc"
)

// The native button owns the hit area and the accessible action. Its visual
// contents share one layer so press feedback never changes the hit area.
type actionButton struct {
	surface, icon, caption, focus id
	width                         float64
	title                         string
	tint                          int
	hover                         bool
}

func (u *controller) actionArt(v id, bounds rectangle, icon string) {
	b := &actionButton{width: bounds.Size.W}
	u.buttons[v] = b
	b.focus = focusRing(u.art.root, bounds, 8)
	b.surface = group(u.art.root, bounds)
	send(b.surface, "setCornerRadius:", 10.)
	if icon == "refresh" {
		send(b.surface, "setCornerRadius:", 7.)
	}
	b.icon = glyph(b.surface, icon, b.width/2, bounds.Size.H/2, ink)
	if icon != "refresh" {
		b.caption = layer(b.surface, rectangle{}, "CATextLayer")
		send(b.caption, "setContentsScale:", 2.)
		send(b.caption, "setAlignmentMode:", ns("center"))
	}
	if icon == "pulse" {
		u.art.progress = glyph(b.surface, "progress", b.width/2, 21, white)
		send(u.art.progress, "setOpacity:", float32(0))
	}
}

func (u *controller) title(v id, s string) {
	b := u.buttons[v]
	if b.title == s {
		return
	}
	send(v, "setTitle:", ns(s))
	send(v, "setAccessibilityLabel:", ns(s))
	b.title = s
	b.tint = 0
	u.paintButton(v)
}

// Each icon gets a 21-point slot followed by 9 points of clear space.
func captionFrames(width float64, measured size) (point, rectangle) {
	w, h := math.Ceil(measured.W), math.Ceil(measured.H)
	left := (width - 21 - 9 - w) / 2
	return point{X: left + 10.5, Y: 21}, rect(left+30, (42-h)/2, w, h)
}

func (u *controller) paintButton(v id) {
	b := u.buttons[v]
	if b == nil {
		return
	}
	defer transaction()()
	enabled := flag(v, "isEnabled")
	pressed := enabled && u.motion.pressed == v && u.motion.pressedInside
	over := enabled && b.hover
	tint := white
	switch v {
	case u.reload:
		fill := id(0)
		if pressed {
			fill = cg(0xE2EBE8)
		} else if over {
			fill = cg(0xEEF3F1)
		}
		send(b.surface, "setBackgroundColor:", fill)
		send(b.icon, "setStrokeColor:", cg(0x39413F))
		opacity := float32(.45)
		if enabled {
			opacity = 1
		}
		send(b.icon, "setOpacity:", opacity)
		return
	case u.copy:
		fill, border := white, 0xD8DEDD
		tint = 0x27302E
		if !enabled {
			fill, border, tint = 0xF2F4F4, 0xEEF0F0, 0x929A9B
		} else if over {
			fill = 0xF1F6F4
		}
		send(b.surface, "setBackgroundColor:", cg(fill))
		outline(b.surface, 10, 1, border)
	case u.check:
		fill := 0x1B2624
		if !enabled {
			tint = 0xC7CECC
		} else if pressed {
			fill = 0x13201D
		} else if over {
			fill = 0x253431
		}
		send(b.surface, "setBackgroundColor:", cg(fill))
	}
	if b.tint == tint || b.title == "" {
		return
	}
	b.tint = tint
	send(b.icon, "setStrokeColor:", cg(tint))
	sz, weight := 14., 0.
	if v == u.check {
		sz, weight = 15, semibold
	}
	face, label := font(b.title, sz, weight), ns(b.title)
	attributes := send(class("NSDictionary"), "dictionaryWithObject:forKey:", face, ns("NSFont"))
	measured := objc.Send[size](label, objc.RegisterName("sizeWithAttributes:"), attributes)
	position, box := captionFrames(b.width, measured)
	// Preserve the centered ink bounds when a glyph extends past its advance.
	box.Origin.X -= 2
	box.Size.W += 4
	send(b.icon, "setPosition:", position)
	send(b.caption, "setFrame:", box)
	send(b.caption, "setFont:", face)
	send(b.caption, "setFontSize:", sz)
	send(b.caption, "setForegroundColor:", cg(tint))
	send(b.caption, "setString:", label)
	if v == u.check {
		send(u.art.progress, "setPosition:", position)
	}
}

func (u *controller) showCheckProgress(busy bool) {
	send(u.buttons[u.check].icon, "setHidden:", busy)
}

func (u *controller) pressControl(v id, down bool) {
	if v == u.toggle {
		u.press(down)
		return
	}
	if v == u.check {
		defer transaction()()
		scale := 1.
		if down && !u.motion.reduced {
			scale = .98
		}
		animate(u.buttons[v].surface, "transform.scale", number(scale), u.duration(.08, false))
	}
	u.paintButton(v)
}

func (u *controller) settleButtons() {
	u.cancelPress()
	defer transaction()()
	animate(u.buttons[u.check].surface, "transform.scale", number(1), 0)
}
