package main

import (
	"math"

	"github.com/ebitengine/purego/objc"
)

// Match Window.xaml in logical coordinates. stroke supplies round caps,
// round joins and a Retina-scale CAShapeLayer.
func glyph(parent id, name string, centerX, centerY float64, tint int) id {
	defer transaction()()
	h := objc.Send[rectangle](parent, objc.RegisterName("bounds")).Size.H
	p, w, ht, weight := glyphPath(name)
	return stroke(parent, rect(centerX-w/2, h-centerY-ht/2, w, ht), p, weight, tint)
}

// The three result symbols share a 16-point frame.
func setGlyph(layer id, name string, tint int) {
	defer transaction()()
	p, _, _, weight := glyphPath(name)
	send(layer, "setPath:", p)
	releasePath(p)
	send(layer, "setLineWidth:", weight)
	send(layer, "setStrokeColor:", cg(tint))
}

func glyphPath(name string) (p id, w, h, weight float64) {
	p, w, h, weight = newPath(), 16, 16, 1.6
	var x, y float64
	move := func(a, b float64) { movePath(p, 0, a, h-b); x, y = a, b }
	line := func(a, b float64) { linePath(p, 0, a, h-b); x, y = a, b }
	quad := func(cx, cy, a, b float64) {
		// Exact quadratic-to-cubic conversion.
		curvePath(p, 0, (x+2*cx)/3, h-(y+2*cy)/3, (a+2*cx)/3, h-(b+2*cy)/3, a, h-b)
		x, y = a, b
	}
	circle := func(r float64) {
		arcPath(p, 0, w/2, h/2, r, 0, 2*math.Pi, false)
		closePath(p)
	}
	// The refresh arcs (small, counterclockwise) and progress arc (large,
	// clockwise) use the same side of the chord for their circle center.
	arc := func(r, a, b float64, clockwise bool) {
		dx, dy := a-x, b-y
		k := math.Sqrt(r*r/(dx*dx+dy*dy) - .25)
		cx, cy := (x+a)/2+dy*k, (y+b)/2-dx*k
		start, end := math.Atan2(cy-y, x-cx), math.Atan2(cy-b, a-cx)
		arcPath(p, 0, cx, h-cy, r, start, end, clockwise)
		x, y = a, b
	}
	switch name {
	case "terminal":
		w, h = 21, 17
		move(4, 1)
		line(17, 1)
		quad(20, 1, 20, 4)
		line(20, 13)
		quad(20, 16, 17, 16)
		line(4, 16)
		quad(1, 16, 1, 13)
		line(1, 4)
		quad(1, 1, 4, 1)
		closePath(p)
		move(5, 5.5)
		line(8.2, 8.5)
		line(5, 11.5)
		move(11, 11.5)
		line(15.5, 11.5)
	case "refresh":
		move(14.8, 6.4)
		arc(6.5, 2.3, 5.2, false)
		move(14.8, 2.7)
		line(14.8, 6.4)
		line(11.1, 6.4)
		move(1.2, 9.6)
		arc(6.5, 13.7, 10.8, false)
		move(1.2, 13.3)
		line(1.2, 9.6)
		line(4.9, 9.6)
	case "http":
		w, h, weight = 20, 20, 1.5
		circle(9)
		move(1, 10)
		line(19, 10)
		move(10, 1)
		curvePath(p, 0, 5, h-5, 5, h-15, 10, h-19)
		curvePath(p, 0, 15, h-15, 15, h-5, 10, h-1)
		closePath(p)
	case "websocket":
		w, h = 20, 18
		move(2, 4.7)
		line(19, 4.7)
		move(15, 1)
		line(19, 4.7)
		line(15, 8.4)
		move(18, 13.3)
		line(1, 13.3)
		move(5, 9.6)
		line(1, 13.3)
		line(5, 17)
	case "neutral", "success", "failure":
		weight = 1.5
		circle(7)
		switch name {
		case "neutral":
			move(5, 8)
			line(11, 8)
		case "success":
			move(4.8, 8)
			line(7.1, 10.2)
			line(11.5, 5.8)
		case "failure":
			move(5.7, 5.7)
			line(10.3, 10.3)
			move(10.3, 5.7)
			line(5.7, 10.3)
		}
	case "info":
		w, h, weight = 17, 17, 1.5
		circle(7.5)
		move(8.5, 7.9)
		line(8.5, 12)
		move(8.5, 5)
		line(8.5, 5.12)
	case "copy":
		w, h = 17, 17.2
		move(3.1, 11.7)
		line(2.8, 11.7)
		quad(1, 11.7, 1, 9.9)
		line(1, 2.8)
		quad(1, 1, 2.8, 1)
		line(10, 1)
		quad(11.8, 1, 11.8, 2.8)
		line(11.8, 3.1)
		move(7, 5.2)
		line(14, 5.2)
		quad(16, 5.2, 16, 7.2)
		line(16, 14.2)
		quad(16, 16.2, 14, 16.2)
		line(7, 16.2)
		quad(5, 16.2, 5, 14.2)
		line(5, 7.2)
		quad(5, 5.2, 7, 5.2)
		closePath(p)
	case "pulse":
		w, h = 21, 18
		move(1, 9)
		line(5, 9)
		line(8.5, 1.6)
		line(12.4, 16.4)
		line(15.6, 9)
		line(20, 9)
	case "progress":
		w, h, weight = 17, 17, 1.8
		move(16.4, 8.5)
		arc(7.5, 9, 1, true)
	}
	return
}
