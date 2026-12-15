//go:build ignore

// Draws Blue Slip's app icon: a pale-blue paper slip, tilted a little, with
// three lines of text and a red rubber stamp over its lower-right corner, on a blue
// rounded square, at 1024 px. Make the .icns with tools/icon/make.sh.
//
//nolint:cyclop,funlen,mnd // a one-off drawing script: every number is a pixel measurement of the artwork
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const size = 1024

type rgb [3]float64

// coverage of pixel (x, y) by shape, with 4x4 samples per pixel.
func coverage(x, y int, in func(fx, fy float64) bool) float64 {
	n := 0
	for i := range 4 {
		for j := range 4 {
			if in(float64(x)+(float64(i)+0.5)/4, float64(y)+(float64(j)+0.5)/4) {
				n++
			}
		}
	}
	return float64(n) / 16
}

// roundRect reports whether (x, y) is inside a w×h rectangle centred on the
// origin with corner radius r.
func roundRect(x, y, w, h, r float64) bool {
	ax, ay := math.Abs(x)-(w/2-r), math.Abs(y)-(h/2-r)
	if ax <= 0 || ay <= 0 {
		return math.Abs(x) <= w/2 && math.Abs(y) <= h/2
	}
	return math.Hypot(ax, ay) <= r
}

// segment reports whether (x, y) is within w/2 of the segment (x1,y1)-(x2,y2).
func segment(x, y, x1, y1, x2, y2, w float64) bool {
	vx, vy := x2-x1, y2-y1
	t := math.Max(0, math.Min(1, ((x-x1)*vx+(y-y1)*vy)/(vx*vx+vy*vy)))
	return math.Hypot(x-x1-t*vx, y-y1-t*vy) <= w/2
}

// ink is smooth value noise in 0..1, for patchy stamp ink.
func ink(x, y float64) float64 {
	hash := func(i, j int) float64 {
		h := uint32(i)*374761393 + uint32(j)*668265263 //nolint:gosec // wrapping is the point of a hash
		h = (h ^ h>>13) * 1274126177
		return float64(h^h>>16) / float64(^uint32(0))
	}
	smooth := func(x, y, cell float64) float64 {
		gx, gy := x/cell, y/cell
		i, j := int(math.Floor(gx)), int(math.Floor(gy))
		fx, fy := gx-math.Floor(gx), gy-math.Floor(gy)
		fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
		top := hash(i, j)*(1-fx) + hash(i+1, j)*fx
		bot := hash(i, j+1)*(1-fx) + hash(i+1, j+1)*fx
		return top*(1-fy) + bot*fy
	}
	return 0.6*smooth(x, y, 22) + 0.4*smooth(x+500, y+500, 7)
}

func mix(a, b rgb, t float64) rgb {
	var c rgb
	for k := range c {
		c[k] = a[k]*(1-t) + b[k]*t
	}
	return c
}

func main() {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const c = size / 2.0
	// macOS icon grid: the body is 824 px with 100 px margins, corner radius ~185.
	const m = 100.0
	body := func(fx, fy float64) bool { return roundRect(fx-c, fy-c, size-2*m, size-2*m, 185) }

	// The slip, in its own coordinates: portrait, centred, tilted -6°.
	const sw, sh = 440.0, 560.0
	tilt := -6 * math.Pi / 180
	local := func(fx, fy float64) (float64, float64) {
		dx, dy := fx-c, fy-c
		return dx*math.Cos(-tilt) - dy*math.Sin(-tilt), dx*math.Sin(-tilt) + dy*math.Cos(-tilt)
	}
	slip := func(fx, fy float64) bool { x, y := local(fx, fy); return roundRect(x, y, sw, sh, 24) }
	// Three lines of "text" across the upper half: a long, a long and a short one.
	lines := func(fx, fy float64) bool {
		x, y := local(fx, fy)
		for i, w := range []float64{300, 300, 190} {
			ly := -sh/2 + 110 + float64(i)*70
			if roundRect(x-(-sw/2+60+w/2), y-ly, w, 26, 13) {
				return true
			}
		}
		return false
	}
	// The stamp: a red rubber-stamp impression over the slip's lower-right
	// corner, turned its own way: a thick outer ring, a thin inner ring, a band
	// of "lettering" between them and a tick in the middle, with patchy ink.
	const sx, sy = sw/2 - 115, sh/2 - 125
	turn := 18 * math.Pi / 180
	stamp := func(fx, fy float64) bool {
		lx, ly := local(fx, fy)
		dx, dy := lx-sx, ly-sy
		x, y := dx*math.Cos(-turn)-dy*math.Sin(-turn), dx*math.Sin(-turn)+dy*math.Cos(-turn)
		d := math.Hypot(x, y)
		in := false
		switch {
		case d >= 104 && d <= 120: // outer ring
			in = true
		case d >= 70 && d <= 76: // inner ring
			in = true
		case d >= 84 && d <= 96: // lettering round the band: two words and two dots
			a := math.Atan2(y, x)/(2*math.Pi) + 0.5 // 0..1 round the ring
			const words = "LODGED • APPROVED • "
			n := float64(len([]rune(words)))
			slot := int(a*n) % len([]rune(words))
			frac := a*n - float64(slot)
			switch []rune(words)[slot] {
			case ' ':
			case '•':
				in = math.Abs(frac-0.5) < 0.18 && math.Abs(d-90) < 4
			default:
				in = frac > 0.12 && frac < 0.82
			}
		default: // a bold tick
			in = segment(x, y, -38, 0, -12, 28, 22) || segment(x, y, -12, 28, 42, -32, 22)
		}
		ok := 0.3
		if d < 70 {
			ok = 0.2 // the tick is struck hardest
		}
		return in && ink(fx, fy) > ok
	}

	top, bottom := rgb{0x3b, 0x82, 0xf6}, rgb{0x1e, 0x3a, 0x8a} // blue, top to bottom
	paper, text, red := rgb{0xe0, 0xf2, 0xfe}, rgb{0x1e, 0x3a, 0x8a}, rgb{0xd6, 0x28, 0x28}
	for y := range size {
		t := math.Max(0, math.Min(1, (float64(y)-m)/(size-2*m)))
		bg := mix(top, bottom, t)
		for x := range size {
			a := coverage(x, y, body)
			if a == 0 {
				continue
			}
			col := mix(bg, paper, coverage(x, y, slip))
			col = mix(col, text, coverage(x, y, lines))
			col = mix(col, red, 0.88*coverage(x, y, stamp))
			img.SetNRGBA(x, y, color.NRGBA{uint8(col[0]), uint8(col[1]), uint8(col[2]), uint8(255 * a)})
		}
	}
	f, err := os.Create(os.Args[1]) //nolint:gosec // the output path is this tool's command-line argument
	if err != nil {
		panic(err)
	}
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}
