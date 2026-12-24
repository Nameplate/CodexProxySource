package main

import "github.com/ebitengine/purego"

// The layer host sits behind the AppKit controls. Geometry is in logical
// coordinates, with local SVG y values reflected for Core Animation.
type panelArt struct {
	root                                             id
	plane, trail, track, carrier, thumb, switchFocus id
	box, checkmark, historyFocus, progress           id
	faces                                            [4]id
}

var (
	newPath                func() id
	movePath, linePath     func(id, uintptr, float64, float64)
	curvePath              func(id, uintptr, float64, float64, float64, float64, float64, float64)
	arcPath                func(id, uintptr, float64, float64, float64, float64, float64, bool)
	closePath, releasePath func(id)
)

func registerPaths(lib uintptr) {
	purego.RegisterLibFunc(&newPath, lib, "CGPathCreateMutable")
	purego.RegisterLibFunc(&movePath, lib, "CGPathMoveToPoint")
	purego.RegisterLibFunc(&linePath, lib, "CGPathAddLineToPoint")
	purego.RegisterLibFunc(&curvePath, lib, "CGPathAddCurveToPoint")
	purego.RegisterLibFunc(&arcPath, lib, "CGPathAddArc")
	purego.RegisterLibFunc(&closePath, lib, "CGPathCloseSubpath")
	purego.RegisterLibFunc(&releasePath, lib, "CGPathRelease")
}
func rect(x, y, w, h float64) rectangle {
	return rectangle{Origin: point{X: x, Y: y}, Size: size{W: w, H: h}}
}
func layer(parent id, r rectangle, name string) id {
	l := send(class(name), "layer")
	send(l, "setFrame:", r)
	if parent != 0 {
		send(parent, "addSublayer:", l)
	}
	return l
}
func group(parent id, r rectangle) id { return layer(parent, r, "CALayer") }
func pill(parent id, r rectangle, radius float64, rgb int) id {
	l := group(parent, r)
	send(l, "setBackgroundColor:", cg(rgb))
	send(l, "setCornerRadius:", radius)
	return l
}
func outline(l id, radius, weight float64, rgb int) {
	send(l, "setCornerRadius:", radius)
	send(l, "setBorderColor:", cg(rgb))
	send(l, "setBorderWidth:", weight)
}
func number(n float64) id { return send(class("NSNumber"), "numberWithDouble:", n) }
func array(objects ...id) id {
	a := send(class("NSMutableArray"), "array")
	for _, o := range objects {
		send(a, "addObject:", o)
	}
	return a
}
func shape(parent id, r rectangle, path id) id {
	l := layer(parent, r, "CAShapeLayer")
	send(l, "setPath:", path)
	releasePath(path)
	send(l, "setContentsScale:", 2.0)
	send(l, "setLineJoin:", ns("round"))
	return l
}
func stroke(parent id, r rectangle, path id, w float64, rgb int) id {
	l := shape(parent, r, path)
	send(l, "setFillColor:", id(0))
	send(l, "setStrokeColor:", cg(rgb))
	send(l, "setLineWidth:", w)
	send(l, "setLineCap:", ns("round"))
	return l
}

var folds = [...]struct {
	triangle   [6]float64
	mint, gray int
}{
	{[6]float64{23, 17, 66, 2, 36, 24}, 0xC7F2E3, 0xE6EBF1},
	{[6]float64{36, 24, 66, 2, 34, 36}, 0x279C75, 0x90A0AE},
	{[6]float64{34, 36, 43, 27, 47, 30}, 0x57BA94, 0xB0BDCA},
	{[6]float64{36, 24, 66, 2, 56, 32}, 0x96DEC4, 0xCAD3DD},
}

func (a *panelArt) paper(root id) {
	art := group(root, frame(19, 74, 72, 50))
	r := rect(0, 0, 72, 50)
	trail := newPath()
	movePath(trail, 0, 1, 50-45)
	curvePath(trail, 0, 19, 50-45, 30, 50-26, 18, 50-28)
	curvePath(trail, 0, 7, 50-29, 24, 50-47, 35, 50-36)
	a.trail = stroke(art, r, trail, 1.1, 0x6EC0A0)
	send(a.trail, "setLineDashPattern:", array(number(1.3), number(2.6)))
	send(a.trail, "setOpacity:", float32(0))
	a.plane = group(art, r)
	send(a.plane, "setAnchorPoint:", point{X: 44. / 72, Y: 27. / 50})
	send(a.plane, "setFrame:", r)
	for i, fold := range folds {
		p := newPath()
		v := fold.triangle
		movePath(p, 0, v[0], 50-v[1])
		linePath(p, 0, v[2], 50-v[3])
		linePath(p, 0, v[4], 50-v[5])
		closePath(p)
		a.faces[i] = shape(a.plane, r, p)
		send(a.faces[i], "setFillColor:", cg(fold.gray))
	}
}
func (u *controller) drawPanel() {
	full := frame(0, 0, width, height)
	host := send(send(class("NSView"), "alloc"), "initWithFrame:", full)
	root := group(0, full)
	send(host, "setLayer:", root)
	send(host, "setWantsLayer:", true)
	send(u.content, "addSubview:", host)
	send(host, "release")

	a := &u.art
	a.root = root
	wash := layer(root, frame(26-161, 40-148, 322, 296), "CAGradientLayer")
	send(wash, "setType:", ns("radial"))
	send(wash, "setStartPoint:", point{X: .5, Y: .5})
	send(wash, "setEndPoint:", point{X: 1, Y: 1})
	send(wash, "setColors:", array(cg(0xE0F8EF), cg(0xEDFDF6), cg(white)))
	send(wash, "setLocations:", array(number(0), number(.49), number(1)))
	for _, y := range []float64{144, 273, 402} {
		pill(root, frame(21, y, 416, 1), 0, 0xE2E6E7)
	}

	a.paper(root)
	a.track = pill(root, frame(384, 82, 50, 28), 14, 0xBDC5C7)
	a.carrier = group(a.track, rect(3, 3, 22, 22))
	a.thumb = pill(a.carrier, rect(0, 0, 22, 22), 11, white)
	send(a.thumb, "setShadowColor:", cg(0x263F37))
	send(a.thumb, "setShadowOpacity:", float32(.19))
	send(a.thumb, "setShadowRadius:", 1.5)
	send(a.thumb, "setShadowOffset:", size{H: -.9})
	a.switchFocus = focusRing(root, frame(384, 82, 50, 28), 18)

	a.box = pill(root, frame(24, 294.5, 16, 16), 4, white)
	outline(a.box, 4, 1.3, 0xA7AFB1)
	tick := newPath()
	movePath(tick, 0, 3.6, 16-8.1)
	linePath(tick, 0, 6.8, 16-11.25)
	linePath(tick, 0, 12.55, 16-4.95)
	a.checkmark = stroke(a.box, rect(0, 0, 16, 16), tick, 1.7, white)
	send(a.checkmark, "setStrokeEnd:", 0.0)
	send(a.checkmark, "setOpacity:", float32(0))
	a.historyFocus = focusRing(root, historyFrame(), 8)
}

func historyFrame() rectangle { return frame(24, 287.5, 148, 30) }

func focusRing(root id, r rectangle, radius float64) id {
	l := group(root, rect(r.Origin.X-3.5, r.Origin.Y-3.5, r.Size.W+7, r.Size.H+7))
	outline(l, radius, 1.5, 0x128467)
	send(l, "setOpacity:", float32(0))
	return l
}
