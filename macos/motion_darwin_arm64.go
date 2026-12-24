package main

import (
	"math"

	"github.com/ebitengine/purego/objc"
)

type motion struct {
	keyHeld, pressedInside, visible, reduced bool
	pressed                                  id
}

func transaction() func() {
	tx := class("CATransaction")
	send(tx, "begin")
	send(tx, "setDisableActions:", true)
	return func() { send(tx, "commit") }
}
func current(l id, key string) id {
	v := send(send(l, "presentationLayer"), "valueForKeyPath:", ns(key))
	if v == 0 {
		v = send(l, "valueForKeyPath:", ns(key))
	}
	return v
}

// Explicit keyed animations replace any in-flight transition. The layer's
// model always holds the final state, including when the window is hidden.
func animate(l id, key string, to id, seconds float64) {
	prop := ns(key)
	from := current(l, key)
	send(l, "removeAnimationForKey:", prop)
	send(l, "setValue:forKeyPath:", to, prop)
	if seconds == 0 || from == 0 {
		return
	}
	animation := send(class("CABasicAnimation"), "animationWithKeyPath:", prop)
	send(animation, "setFromValue:", from)
	send(animation, "setToValue:", to)
	send(animation, "setDuration:", seconds)
	x1, x2 := float32(.22), float32(.36)
	if key == "backgroundColor" || key == "fillColor" || key == "borderColor" {
		// With a linear time axis this is WPF's CubicEaseOut, 1-(1-t)^3.
		x1, x2 = 1./3, 2./3
	}
	easing := send(class("CAMediaTimingFunction"), "functionWithControlPoints::::", x1, float32(1), x2, float32(1))
	send(animation, "setTimingFunction:", easing)
	send(l, "addAnimation:forKey:", animation, prop)
}
func (u *controller) duration(seconds float64, fade bool) float64 {
	if !u.motion.visible {
		return 0
	}
	if u.motion.reduced {
		if fade {
			return min(seconds, .09)
		}
		return 0
	}
	return seconds
}
func (u *controller) press(down bool) {
	defer transaction()()
	delta := 0.
	if down && !u.motion.reduced {
		delta = 1
	}
	shift := delta
	if u.enabled {
		shift = -delta
	}
	seconds := u.duration(.08, false)
	animate(u.art.thumb, "bounds.size.width", number(22+delta*2), seconds)
	animate(u.art.thumb, "position.x", number(11+shift), seconds)
}

// Invert the time coordinate of KeySpline(.22,1,.36,1) before sampling y.
// The extra pass uses linear elapsed time, independently of the pose.
func poseProgress(phase float64) float64 {
	t := phase
	for range 5 {
		x := t * (.66 + t*(-.24+.58*t))
		t -= (x - phase) / (.66 + t*(-.48+1.74*t))
	}
	return 1 - (1-t)*(1-t)*(1-t)
}

func poseValue(from, to, extra, ms float64) float64 {
	t := min(1., max(ms/320, 0.))
	u := min(1., max(ms/360, 0.))
	if u >= 1 || (extra == 0 && t >= 1) {
		return to
	}
	return from + (to-from)*poseProgress(t) + extra*math.Sin(math.Pi*u)
}
func fly(plane id, key string, end, extra float64, moving bool) {
	prop := ns(key)
	start := objc.Send[float64](current(plane, key), objc.RegisterName("doubleValue"))
	send(plane, "removeAnimationForKey:", prop)
	send(plane, "setValue:forKeyPath:", number(end), prop)
	if !moving {
		return
	}
	const stepMS = 5
	durationMS := 320
	if extra != 0 {
		durationMS = 360
	}
	values := array()
	for ms := 0; ms <= durationMS; ms += stepMS {
		send(values, "addObject:", number(poseValue(start, end, extra, float64(ms))))
	}
	animation := send(class("CAKeyframeAnimation"), "animationWithKeyPath:", prop)
	send(animation, "setValues:", values)
	send(animation, "setDuration:", float64(durationMS)/1000)
	send(animation, "setTimingFunction:", send(class("CAMediaTimingFunction"), "functionWithName:", ns("linear")))
	send(plane, "addAnimation:forKey:", animation, prop)
}
func (u *controller) route(confirmed bool) {
	defer transaction()()
	a := &u.art
	on := u.enabled && u.valid
	state(u.toggle, on)
	thumb, track, opacity := 14., 0xBDC5C7, 0.
	// The SVG pivot (44,23) becomes (44,27) in Core Animation's upward y axis.
	x, y, angle, extra := 40., 24., -7., 0.
	if on {
		thumb, track, opacity = 36, success, 1
		x, y, angle, extra = 44, 27, 0, 3
	}
	phase, slide, move := 0., 0., 0.
	if confirmed {
		phase = u.duration(.32, true)
		slide = u.duration(.21, true)
		move = u.duration(.21, false)
	}
	animate(a.carrier, "position.x", number(thumb), move)
	animate(a.track, "backgroundColor", cg(track), slide)
	fly(a.plane, "position.x", x, extra, move > 0)
	fly(a.plane, "position.y", y, extra, move > 0)
	fly(a.plane, "transform.rotation.z", angle*math.Pi/180, extra*math.Pi/180, move > 0)
	animate(a.trail, "opacity", number(opacity), phase)
	for i, fold := range folds {
		tint := fold.gray
		if on {
			tint = fold.mint
		}
		animate(a.faces[i], "fillColor", cg(tint), phase)
	}
}

func (u *controller) markHistory() {
	defer transaction()()
	fill, edge, end := white, 0xA7AFB1, 0.
	draw, fade := 0., 0.
	if checked(u.history) {
		fill, edge, end = success, success, 1
		draw = u.duration(.14, false)
	}
	if u.motion.reduced {
		fade = u.duration(.09, true)
	}
	animate(u.art.box, "backgroundColor", cg(fill), 0)
	animate(u.art.box, "borderColor", cg(edge), 0)
	animate(u.art.checkmark, "opacity", number(end), fade)
	animate(u.art.checkmark, "strokeEnd", number(end), draw)
}

func (u *controller) progress() {
	defer transaction()()
	busy := u.mode == probing
	u.showCheckProgress(busy)
	ring := u.art.progress
	send(ring, "removeAnimationForKey:", ns("checking"))
	if !busy {
		send(ring, "setOpacity:", float32(0))
		return
	}
	send(ring, "setOpacity:", float32(1))
	if !u.motion.visible || u.motion.reduced {
		return
	}
	anim := send(class("CABasicAnimation"), "animationWithKeyPath:", ns("transform.rotation.z"))
	send(anim, "setFromValue:", number(0))
	send(anim, "setToValue:", number(-2*math.Pi))
	send(anim, "setDuration:", .85)
	send(anim, "setRepeatCount:", float32(1e30))
	send(anim, "setTimingFunction:", send(class("CAMediaTimingFunction"), "functionWithName:", ns("linear")))
	send(ring, "addAnimation:forKey:", anim, ns("checking"))
}
func (u *controller) visibility() {
	if u.art.progress == 0 {
		return
	}
	visible := !u.closing && send(u.window, "occlusionState")&2 != 0 &&
		!flag(u.window, "isMiniaturized") && !flag(send(class("NSApplication"), "sharedApplication"), "isHidden")
	reduced := flag(send(class("NSWorkspace"), "sharedWorkspace"), "accessibilityDisplayShouldReduceMotion")
	if u.motion.visible == visible && u.motion.reduced == reduced {
		return
	}
	u.motion.visible, u.motion.reduced = visible, reduced
	if !visible || reduced {
		a := &u.art
		for _, l := range []id{a.plane, a.trail, a.track, a.carrier, a.thumb, a.box, a.checkmark, a.faces[0], a.faces[1], a.faces[2], a.faces[3]} {
			send(l, "removeAllAnimations")
		}
		u.press(false)
		u.settleButtons()
	}
	u.progress()
}
