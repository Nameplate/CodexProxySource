package main

import (
	"math"

	"github.com/ebitengine/purego/objc"
)

// The cell has two points of padding on each side of the 387-point text column.
const footerWidth = 391

func footerLabel(parent id, value string, sz float64) id {
	field := send(class("NSTextField"), "labelWithString:", ns(value))
	send(field, "setFont:", font(value, sz, 0))
	send(field, "setTextColor:", color(secondary))
	wrapField(field, footerWidth, 0)
	send(parent, "addSubview:", field)
	return field
}

func fieldHeight(field id, lineHeight float64) float64 {
	natural := objc.Send[size](field, objc.RegisterName("intrinsicContentSize"))
	return max(lineHeight, math.Ceil(natural.H))
}

func footerFrames(noteH, versionH float64) (note, version rectangle, extra float64) {
	// Keep the first line fixed, including after a diagnosis or a failed save.
	// Only move the bottom edge when the measured text doesn't fit.
	extra = max(0, noteH+versionH-36)
	note = frame(46, 417, footerWidth, noteH)
	version = frame(46, 417+noteH+2, footerWidth, versionH)
	note.Origin.Y += extra
	version.Origin.Y += extra
	return
}

func (u *controller) layoutFooter() {
	noteH, versionH := fieldHeight(u.note, 19), 0.
	if u.report != nil {
		versionH = fieldHeight(u.version, 17)
	}
	note, version, extra := footerFrames(noteH, versionH)
	if extra != u.footerExtra {
		win := objc.Send[rectangle](u.window, objc.RegisterName("frame"))
		win.Origin.Y -= extra - u.footerExtra
		win.Size.H += extra - u.footerExtra
		u.footerExtra = extra
		send(u.window, "setFrame:display:", win, false)
		send(u.content, "setFrameOrigin:", point{Y: extra})
	}
	send(u.note, "setFrame:", note)
	send(u.version, "setHidden:", u.report == nil)
	if u.report != nil {
		send(u.version, "setFrame:", version)
	}
}
