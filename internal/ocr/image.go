package ocr

import (
	"image"
	"image/color"
	"math"
)

type gray struct {
	w, h int
	pix  []uint8
}

func toGray(src image.Image) *gray {
	b := src.Bounds()
	g := &gray{b.Dx(), b.Dy(), make([]uint8, b.Dx()*b.Dy())}
	for y := 0; y < g.h; y++ {
		for x := 0; x < g.w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			_, _, _, a := c.RGBA()
			v := color.GrayModel.Convert(c).(color.Gray).Y
			if a == 0 {
				v = 255 // transparent is paper
			}
			g.pix[y*g.w+x] = v
		}
	}
	return g
}

// letterbox fits the page into the top left of an h×w canvas, inverted so ink
// is high and paper is zero. It returns the canvas and the scale used.
func letterbox(g *gray, H, W int) ([]float32, float64) {
	s := math.Min(float64(H)/float64(g.h), float64(W)/float64(g.w))
	nh, nw := max(1, int(float64(g.h)*s)), max(1, int(float64(g.w)*s))
	out := make([]float32, H*W)
	sx, sy := float64(g.w)/float64(nw), float64(g.h)/float64(nh)
	if sx <= 1 && sy <= 1 {
		for y := 0; y < nh; y++ {
			for x := 0; x < nw; x++ {
				out[y*W+x] = 1 - float32(g.at((float64(x)+0.5)*sx-0.5, (float64(y)+0.5)*sy-0.5))/255
			}
		}
		return out, s
	}
	// Area averaging: each output pixel is the mean of the source it covers.
	tmp := make([]float64, g.h*nw)
	for x := 0; x < nw; x++ {
		a, b := float64(x)*sx, float64(x+1)*sx
		for i := int(a); i < g.w && float64(i) < b; i++ {
			wt := (math.Min(b, float64(i+1)) - math.Max(a, float64(i))) / sx
			for y := 0; y < g.h; y++ {
				tmp[y*nw+x] += wt * float64(g.pix[y*g.w+i])
			}
		}
	}
	row := make([]float64, nw)
	for y := 0; y < nh; y++ {
		clear(row)
		a, b := float64(y)*sy, float64(y+1)*sy
		for i := int(a); i < g.h && float64(i) < b; i++ {
			wt := (math.Min(b, float64(i+1)) - math.Max(a, float64(i))) / sy
			for x := 0; x < nw; x++ {
				row[x] += wt * tmp[i*nw+x]
			}
		}
		for x, v := range row {
			out[y*W+x] = 1 - float32(math.Round(v))/255
		}
	}
	return out, s
}

// at samples the image bilinearly, repeating the edge outside it.
func (g *gray) at(x, y float64) float64 {
	x = math.Max(0, math.Min(x, float64(g.w-1)))
	y = math.Max(0, math.Min(y, float64(g.h-1)))
	x0, y0 := int(x), int(y)
	x1, y1 := min(x0+1, g.w-1), min(y0+1, g.h-1)
	fx, fy := x-float64(x0), y-float64(y0)
	p := func(x, y int) float64 { return float64(g.pix[y*g.w+x]) }
	return (p(x0, y0)*(1-fx)+p(x1, y0)*fx)*(1-fy) + (p(x0, y1)*(1-fx)+p(x1, y1)*fx)*fy
}

func (r *Reader) detect(g *gray) ([]quad, error) {
	H, W := 1024, 768
	if float64(g.w) > float64(g.h)*1.15 {
		H, W = W, H
	}
	run := func(H, W int) ([]tensor, float64, error) {
		can, s := letterbox(g, H, W)
		out, err := r.det.run([]string{"x"}, []tensor{{shape: []int64{1, 1, int64(H), int64(W)}, floats: can}},
			[]string{"seg", "dist"}, []bool{false, false})
		return out, s, err
	}
	out, s, err := run(H, W)
	if err != nil {
		return nil, err
	}
	// Small print: look again, zoomed in far enough that lines are readable.
	thr := 0.5
	oh, ow := int(out[0].shape[2]), int(out[0].shape[3])
	var hs []float64
	for i, v := range out[0].floats {
		if v > 0 {
			hs = append(hs, float64(out[1].floats[i]+out[1].floats[oh*ow+i])*2)
		}
	}
	if len(hs) > 50 {
		mh := median(hs)
		long := float64(max(g.h, g.w))
		dense := mh < 9
		amax, amh := 2048.0, 18.0
		if long >= 2400 || dense {
			amax = 2560
		}
		if dense {
			amh = 22
		}
		k := math.Min(amax/long, amh/math.Max(mh, 1)*s) / s
		if k > 1.15 && mh < 12 {
			nh := int(math.Ceil(float64(g.h)*s*k/32) * 32)
			nw := int(math.Ceil(float64(g.w)*s*k/32) * 32)
			if out, s, err = run(nh, nw); err != nil {
				return nil, err
			}
			oh, ow = int(out[0].shape[2]), int(out[0].shape[3])
			if dense {
				thr = 0.6
			}
		}
	}
	return lineQuads(out[0].floats, out[1].floats, oh, ow, s, thr), nil
}

// lineQuads turns the detector's output into line outlines in page pixels:
// each connected blob is a line's core, and dist says how far the line
// extends above and below it.
func lineQuads(seg, dist []float32, H, W int, s, thr float64) []quad {
	const stride = 2
	seen := make([]bool, H*W)
	var out []quad
	var stack, blob []int
	for start := range seg {
		if seen[start] || sigmoid(seg[start]) <= thr {
			continue
		}
		stack, blob = append(stack[:0], start), blob[:0]
		seen[start] = true
		minX, maxX := W, 0
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			blob = append(blob, p)
			px, py := p%W, p/W
			minX, maxX = min(minX, px), max(maxX, px)
			for ny := max(py-1, 0); ny <= min(py+1, H-1); ny++ {
				for nx := max(px-1, 0); nx <= min(px+1, W-1); nx++ {
					if q := ny*W + nx; !seen[q] && sigmoid(seg[q]) > thr {
						seen[q] = true
						stack = append(stack, q)
					}
				}
			}
		}
		if len(blob) < 3 {
			continue
		}
		n := float64(len(blob))
		var mx, my float64
		for _, p := range blob {
			mx += float64(p%W) + 0.5
			my += float64(p/W) + 0.5
		}
		mx, my = mx/n, my/n
		k := 0.0
		if w := maxX - minX + 1; w >= 4 {
			var num, den float64
			for _, p := range blob {
				dx := float64(p%W) + 0.5 - mx
				num += dx * (float64(p/W) + 0.5 - my)
				den += dx * dx
			}
			if den > 0 {
				k = math.Max(-0.6, math.Min(0.6, num/den))
			}
		}
		c0 := my - k*mx
		var up, down float64
		for _, p := range blob {
			up += float64(dist[p])
			down += float64(dist[H*W+p])
		}
		top, bot := -up/n, down/n
		lh := math.Max(1, (bot-top)/math.Sqrt(1+k*k))
		xa, xb := float64(minX)-0.15*lh, float64(maxX+1)+0.15*lh
		f := stride / s
		out = append(out, quad{
			{xa * f, (c0 + k*xa + top) * f}, {xb * f, (c0 + k*xb + top) * f},
			{xb * f, (c0 + k*xb + bot) * f}, {xa * f, (c0 + k*xa + bot) * f},
		})
	}
	return out
}

// cropLine cuts a line out of the page, straightened and scaled to the 64
// pixel height the recogniser expects. It returns the recogniser's input and
// the line's width before padding.
func cropLine(g *gray, q quad) ([]float32, int) {
	const H, pad = 64, 0.18
	dist := func(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
	h := (dist(q[3], q[0]) + dist(q[2], q[1])) / 2
	w := (dist(q[1], q[0]) + dist(q[2], q[3])) / 2
	if h < 3 || w < 3 {
		return nil, 0
	}
	up := point{(q[0].x - q[3].x) / h, (q[0].y - q[3].y) / h}
	side := point{(q[1].x - q[0].x) / w, (q[1].y - q[0].y) / w}
	move := func(p point, u, s float64) point {
		return point{p.x + (up.x*u+side.x*s)*pad*h, p.y + (up.y*u+side.y*s)*pad*h}
	}
	a, b, d := move(q[0], 1, -0.5), move(q[1], 1, 0.5), move(q[3], -1, -0.5)
	W := int(math.Round((w + pad*h) * H / (h * (1 + 2*pad))))
	if W < 4 || W > 8192 {
		return nil, 0
	}
	wp := (W + 3) / 4 * 4
	out := make([]float32, H*wp)
	for v := 0; v < H; v++ {
		fv := float64(v) / H
		for u := 0; u < W; u++ {
			fu := float64(u) / float64(W)
			x := a.x + (b.x-a.x)*fu + (d.x-a.x)*fv
			y := a.y + (b.y-a.y)*fu + (d.y-a.y)*fv
			out[v*wp+u] = 1 - float32(math.Round(g.at(x, y)))/255
		}
	}
	return out, W
}
