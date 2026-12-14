package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// GitMultiverse Official Brand Icon Generator (Option 2: G-Portal + Smooth Curved Git-M)
// Renders the GitHub-inspired obsidian circular badge with a subtle titanium-silver 'G'
// portal ring, smooth organic white Git-branch graph, hollow top commit nodes, and
// luminous GitHub-blue parallel-account branch drop.
// Uses analytical Signed Distance Fields (SDF) with stratified premultiplied supersampling
// and optical stroke hinting for crisp legibility from 16px to 512px.

func main() {
	repoRoot := findRepoRoot()

	icoSizes := []int{16, 24, 32, 48, 64, 128, 256}
	icoPath := filepath.Join(repoRoot, "cmd", "GitMultiverse", "icon.ico")
	if err := generateICO(icoPath, icoSizes); err != nil {
		fmt.Fprintf(os.Stderr, "failed to write %s: %v\n", icoPath, err)
		os.Exit(1)
	}

	appPNG := filepath.Join(repoRoot, "cmd", "GitMultiverse", "icon.png")
	if err := writePNG(appPNG, renderBrandIcon(256, 1.0, 4)); err != nil {
		fmt.Fprintf(os.Stderr, "failed to write %s: %v\n", appPNG, err)
		os.Exit(1)
	}

	brandDir := filepath.Join(repoRoot, "assets", "brand")
	if err := os.MkdirAll(brandDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create %s: %v\n", brandDir, err)
		os.Exit(1)
	}
	brandPNG := filepath.Join(brandDir, "logo-512.png")
	if err := writePNG(brandPNG, renderBrandIcon(512, 1.0, 2)); err != nil {
		fmt.Fprintf(os.Stderr, "failed to write %s: %v\n", brandPNG, err)
		os.Exit(1)
	}

	fmt.Printf("Generated brand icons (G-Portal + Curved Git-M):\n  - %s (%v)\n  - %s (256x256)\n  - %s (512x512)\n", icoPath, icoSizes, appPNG, brandPNG)
}

func findRepoRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
		return wd
	}
	parent := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(parent, "go.mod")); err == nil {
		return parent
	}
	return wd
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func smoothstep(e0, e1, x float64) float64 {
	t := clamp01((x - e0) / (e1 - e0))
	return t * t * (3 - 2*t)
}

func sdCircle(px, py, cx, cy, r float64) float64 {
	return math.Hypot(px-cx, py-cy) - r
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	denom := bax*bax + bay*bay
	if denom < 1e-12 {
		return math.Hypot(pax, pay)
	}
	h := clamp01((pax*bax + pay*bay) / denom)
	return math.Hypot(pax-bax*h, pay-bay*h)
}

// sdArc computes exact analytical distance to a circular arc from a0Deg to a1Deg
// (screen coords: 0=+x right, 90=+y down).
func sdArc(px, py, cx, cy, r, a0Deg, a1Deg float64) float64 {
	dx := px - cx
	dy := py - cy
	a0 := a0Deg * math.Pi / 180.0
	a1 := a1Deg * math.Pi / 180.0
	mid := 0.5 * (a0 + a1)
	half := math.Abs(0.5 * (a1 - a0))
	cm, sm := math.Cos(-mid), math.Sin(-mid)
	rx := dx*cm - dy*sm
	ry := math.Abs(dx*sm + dy*cm)
	if math.Atan2(ry, rx) <= half {
		return math.Abs(math.Hypot(rx, ry) - r)
	}
	return math.Hypot(rx-r*math.Cos(half), ry-r*math.Sin(half))
}

type seg2D struct {
	ax, ay, bx, by float64
}

func bakeQuadBezier(x0, y0, x1, y1, x2, y2 float64, n int) []seg2D {
	segs := make([]seg2D, n)
	px, py := x0, y0
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1.0 - t
		nx := u*u*x0 + 2*u*t*x1 + t*t*x2
		ny := u*u*y0 + 2*u*t*y1 + t*t*y2
		segs[i-1] = seg2D{ax: px, ay: py, bx: nx, by: ny}
		px, py = nx, ny
	}
	return segs
}

func sdCurve(px, py float64, segs []seg2D) float64 {
	d := 1e9
	for _, s := range segs {
		v := sdSegment(px, py, s.ax, s.ay, s.bx, s.by)
		if v < d {
			d = v
		}
	}
	return d
}

var (
	curveLeft  = bakeQuadBezier(-0.32, -0.18, -0.32, 0.06, 0.0, 0.06, 20)
	curveRight = bakeQuadBezier(0.0, 0.06, 0.32, 0.06, 0.32, -0.18, 20)
	gEndX      = 0.73 * math.Cos(6.0*math.Pi/180.0)
	gEndY      = 0.73 * math.Sin(6.0*math.Pi/180.0)
)

type rgbaF struct {
	r, g, b, a float64
}

func over(dst, src rgbaF) rgbaF {
	sa := clamp01(src.a)
	outA := sa + dst.a*(1.0-sa)
	if outA < 1e-6 {
		return rgbaF{}
	}
	inv := 1.0 / outA
	return rgbaF{
		r: (src.r*sa + dst.r*dst.a*(1.0-sa)) * inv,
		g: (src.g*sa + dst.g*dst.a*(1.0-sa)) * inv,
		b: (src.b*sa + dst.b*dst.a*(1.0-sa)) * inv,
		a: outA,
	}
}

func sampleBrandPixel(px, py, pxs, boost float64) rgbaF {
	aa := pxs * 0.95
	c := rgbaF{}

	// 1. GitHub-Style Obsidian Circular Badge
	dBg := sdCircle(px, py, 0.0, 0.0, 0.92)
	maskBg := 1.0 - smoothstep(-aa, aa, dBg)
	if maskBg > 0 {
		t := clamp01((py + 0.92) / 1.84)
		sheen := clamp01(1.0 - math.Hypot(px, py+0.70)/1.30)
		sheen *= sheen
		bg := rgbaF{
			r: (30.0*(1-t) + 13.0*t + 10.0*sheen) / 255.0,
			g: (36.0*(1-t) + 17.0*t + 12.0*sheen) / 255.0,
			b: (45.0*(1-t) + 23.0*t + 16.0*sheen) / 255.0,
			a: maskBg,
		}
		c = over(c, bg)

		// Crisp subtle metallic rim so badge separates cleanly on dark & light themes
		rimW := math.Max(0.024, pxs*1.55)
		dRim := math.Abs(dBg+rimW*0.5) - rimW*0.5
		maskRim := (1.0 - smoothstep(-aa, aa, dRim)) * maskBg
		rimTop := clamp01(1.0 - (py+0.92)/1.55)
		c = over(c, rgbaF{r: 0.87, g: 0.92, b: 0.98, a: maskRim * (0.16 + 0.22*rimTop)})
	}

	// 2. Subtle Titanium-Silver Outer 'G' Portal Ring (opens top-right, crisp midline crossbar)
	gSW := 0.044 * boost
	dGArc := sdArc(px, py, 0.0, 0.0, 0.73, 6.0, 316.0) - gSW
	dGBar := sdSegment(px, py, 0.55, gEndY, gEndX, gEndY) - gSW
	dG := math.Min(dGArc, dGBar)
	maskG := 1.0 - smoothstep(-aa, aa, dG)
	if maskG > 0 {
		c = over(c, rgbaF{r: 0.76, g: 0.84, b: 0.94, a: maskG * 0.64})
	}

	// 3. Inner Hero: Organic Row-3 White Git-Branch Graph + Hollow Top Nodes + Solid Root
	sw := 0.072 * boost
	nr := 0.122 * boost
	hr := 0.050 * boost
	lx, rx := -0.32, 0.32
	topY, botY := -0.30, 0.33

	dL := sdSegment(px, py, lx, topY, lx, botY) - sw
	dC1 := sdCurve(px, py, curveLeft) - sw
	dC2 := sdCurve(px, py, curveRight) - sw
	dRTop := sdSegment(px, py, rx, -0.18, rx, topY) - sw

	dWhite := math.Min(math.Min(dL, dC1), math.Min(dC2, dRTop))
	dWhite = math.Min(dWhite, sdCircle(px, py, lx, topY, nr))
	dWhite = math.Min(dWhite, sdCircle(px, py, rx, topY, nr))
	dWhite = math.Min(dWhite, sdCircle(px, py, lx, botY, nr*0.95))
	dWhite = math.Max(dWhite, -sdCircle(px, py, lx, topY, hr))
	dWhite = math.Max(dWhite, -sdCircle(px, py, rx, topY, hr))

	maskWhite := 1.0 - smoothstep(-aa, aa, dWhite)
	if maskWhite > 0 {
		c = over(c, rgbaF{r: 0.97, g: 0.98, b: 1.0, a: maskWhite})
	}

	// 4. Luminous GitHub-Blue Parallel Universe Branch Drop (with crisp negative-space cut)
	dBlue := math.Min(
		sdSegment(px, py, rx, 0.06, rx, botY)-sw,
		sdCircle(px, py, rx, botY, nr*0.95),
	)
	dBlue = math.Max(dBlue, -(dWhite - 0.060*boost))

	maskBlue := 1.0 - smoothstep(-aa, aa, dBlue)
	if maskBlue > 0 {
		tb := clamp01((py - 0.0) / 0.42)
		blue := rgbaF{
			r: (124.0*(1-tb) + 56.0*tb) / 255.0,
			g: (194.0*(1-tb) + 139.0*tb) / 255.0,
			b: (255.0*(1-tb) + 253.0*tb) / 255.0,
			a: maskBlue,
		}
		c = over(c, blue)
	}

	return c
}

func renderBrandIcon(size int, boost float64, ss int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	pxs := 2.0 / float64(size)
	invSS := 1.0 / float64(ss)
	invTotal := 1.0 / float64(ss*ss)

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < ss; sy++ {
				fy := (float64(y)+(float64(sy)+0.5)*invSS)/float64(size)*2.0 - 1.0
				for sx := 0; sx < ss; sx++ {
					fx := (float64(x)+(float64(sx)+0.5)*invSS)/float64(size)*2.0 - 1.0
					s := sampleBrandPixel(fx, fy, pxs, boost)
					accR += s.r * s.a
					accG += s.g * s.a
					accB += s.b * s.a
					accA += s.a
				}
			}
			a := clamp01(accA * invTotal)
			var r, g, b float64
			if a > 1e-6 {
				r = clamp01((accR * invTotal) / a)
				g = clamp01((accG * invTotal) / a)
				b = clamp01((accB * invTotal) / a)
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(r * 255)),
				G: uint8(math.Round(g * 255)),
				B: uint8(math.Round(b * 255)),
				A: uint8(math.Round(a * 255)),
			})
		}
	}
	return img
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// encodeBMPDIB writes a standard Microsoft Windows 32-bit BGRA ICO bitmap entry
// (40-byte BITMAPINFOHEADER with biHeight = 2*size + bottom-up BGRA XOR pixels +
// 4-byte-aligned 1bpp AND mask). Required for 16..128px layers so Windows Explorer,
// LoadIconW, LoadImageW, and Taskbar render every size natively without fallback.
func encodeBMPDIB(img *image.NRGBA) []byte {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	andRowBytes := ((w + 31) / 32) * 4
	xorBytes := w * h * 4
	andBytes := andRowBytes * h

	var buf bytes.Buffer
	buf.Grow(40 + xorBytes + andBytes)
	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))               // biSize
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))                 // biWidth
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))               // biHeight (XOR + AND)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                // biPlanes
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))               // biBitCount (32-bit BGRA)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // biCompression (BI_RGB)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(xorBytes+andBytes)) // biSizeImage
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                 // biXPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                 // biYPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // biClrUsed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // biClrImportant

	// Bottom-up 32-bit BGRA XOR mask
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			buf.WriteByte(c.B)
			buf.WriteByte(c.G)
			buf.WriteByte(c.R)
			buf.WriteByte(c.A)
		}
	}

	// Bottom-up 1bpp AND mask (1 = transparent pixel where A == 0, 0 = opaque)
	andRow := make([]byte, andRowBytes)
	for y := h - 1; y >= 0; y-- {
		clear(andRow)
		for x := 0; x < w; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				andRow[x/8] |= 1 << (7 - uint(x%8))
			}
		}
		buf.Write(andRow)
	}
	return buf.Bytes()
}

func generateICO(path string, sizes []int) error {
	entries := make([][]byte, len(sizes))
	for i, size := range sizes {
		boost := 1.0
		ss := 4
		switch {
		case size <= 16:
			boost = 1.18
			ss = 6
		case size <= 24:
			boost = 1.14
			ss = 6
		case size <= 32:
			boost = 1.08
			ss = 5
		case size <= 48:
			boost = 1.04
			ss = 4
		case size >= 256:
			ss = 3
		}
		img := renderBrandIcon(size, boost, ss)
		if size >= 256 {
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return err
			}
			entries[i] = buf.Bytes()
		} else {
			entries[i] = encodeBMPDIB(img)
		}
	}

	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))          // reserved
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))          // type: ICO
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(sizes))) // count

	offset := uint32(6 + 16*len(sizes))
	for i, size := range sizes {
		var w, h uint8
		if size < 256 {
			w = uint8(size)
			h = uint8(size)
		}
		_ = binary.Write(&out, binary.LittleEndian, w)
		_ = binary.Write(&out, binary.LittleEndian, h)
		_ = binary.Write(&out, binary.LittleEndian, uint8(0))                // palette
		_ = binary.Write(&out, binary.LittleEndian, uint8(0))                // reserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))               // color planes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))              // bits per pixel
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(entries[i]))) // bytes
		_ = binary.Write(&out, binary.LittleEndian, offset)                  // offset
		offset += uint32(len(entries[i]))
	}
	for _, data := range entries {
		out.Write(data)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}
