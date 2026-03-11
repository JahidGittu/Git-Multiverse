package main

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func main() {
	sizes := []int{16, 32, 48, 64, 128, 256}

	// Generate PNGs for each size
	for _, size := range sizes {
		img := generateIcon(size)
		f, _ := os.Create("icon_" + itoa(size) + ".png")
		png.Encode(f, img)
		f.Close()
	}

	// Generate ICO for app (run from scripts/ so path is relative to project root)
	generateICO("../cmd/GitMultiverse/icon.ico", sizes)
}

func generateIcon(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	center := float64(size) / 2
	radius := float64(size) * 0.42

	// Background circle with gradient
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - center
			dy := float64(y) - center
			dist := math.Sqrt(dx*dx + dy*dy)

			if dist <= radius {
				// Gradient from #6366F1 to #818CF8
				t := dist / radius
				r := lerp(99, 129, t)
				g := lerp(102, 140, t)
				b := lerp(241, 248, t)
				img.Set(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
			} else if dist <= radius+1 {
				// Anti-aliased edge
				alpha := 1.0 - (dist - radius)
				img.Set(x, y, color.RGBA{99, 102, 241, uint8(alpha * 255)})
			}
		}
	}

	// Draw git branch lines (white)
	lineWidth := math.Max(1, float64(size)*0.06)
	nodeRadius := math.Max(2, float64(size)*0.08)

	// Central node
	drawCircle(img, center, center, nodeRadius, color.RGBA{255, 255, 255, 255})

	// Top branch
	drawLine(img, center, center-nodeRadius, center, center-radius*0.7, lineWidth, color.RGBA{255, 255, 255, 200})
	drawCircle(img, center, center-radius*0.7, nodeRadius*0.7, color.RGBA{255, 255, 255, 230})

	// Bottom branch
	drawLine(img, center, center+nodeRadius, center, center+radius*0.7, lineWidth, color.RGBA{255, 255, 255, 200})
	drawCircle(img, center, center+radius*0.7, nodeRadius*0.7, color.RGBA{255, 255, 255, 230})

	// Right branch
	drawLine(img, center+nodeRadius, center, center+radius*0.65, center-radius*0.35, lineWidth, color.RGBA{255, 255, 255, 200})
	drawCircle(img, center+radius*0.65, center-radius*0.35, nodeRadius*0.7, color.RGBA{255, 255, 255, 230})

	return img
}

func drawCircle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for dy := -r - 1; dy <= r+1; dy++ {
		for dx := -r - 1; dx <= r+1; dx++ {
			dist := math.Sqrt(dx*dx + dy*dy)
			if dist <= r {
				x, y := int(cx+dx), int(cy+dy)
				if x >= 0 && x < img.Bounds().Dx() && y >= 0 && y < img.Bounds().Dy() {
					img.Set(x, y, c)
				}
			}
		}
	}
}

func drawLine(img *image.RGBA, x1, y1, x2, y2, width float64, c color.RGBA) {
	dx := x2 - x1
	dy := y2 - y1
	length := math.Sqrt(dx*dx + dy*dy)
	steps := int(length * 2)

	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		px := x1 + dx*t
		py := y1 + dy*t
		drawCircle(img, px, py, width/2, c)
	}
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func generateICO(path string, sizes []int) {
	images := make([]*image.RGBA, len(sizes))
	pngData := make([][]byte, len(sizes))

	for i, size := range sizes {
		images[i] = generateIcon(size)

		tmpFile, _ := os.CreateTemp("", "icon*.png")
		png.Encode(tmpFile, images[i])
		tmpFile.Close()
		data, _ := os.ReadFile(tmpFile.Name())
		pngData[i] = data
		os.Remove(tmpFile.Name())
	}

	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()

	// ICO Header
	binary.Write(f, binary.LittleEndian, uint16(0))
	binary.Write(f, binary.LittleEndian, uint16(1))
	binary.Write(f, binary.LittleEndian, uint16(len(sizes)))

	// Calculate offsets
	headerSize := 6 + 16*len(sizes)
	offset := headerSize

	for i, size := range sizes {
		w := uint8(size)
		h := uint8(size)
		if size >= 256 {
			w = 0
			h = 0
		}
		binary.Write(f, binary.LittleEndian, w)
		binary.Write(f, binary.LittleEndian, h)
		binary.Write(f, binary.LittleEndian, uint8(0))
		binary.Write(f, binary.LittleEndian, uint8(0))
		binary.Write(f, binary.LittleEndian, uint16(1))
		binary.Write(f, binary.LittleEndian, uint16(32))
		binary.Write(f, binary.LittleEndian, uint32(len(pngData[i])))
		binary.Write(f, binary.LittleEndian, uint32(offset))
		offset += len(pngData[i])
	}

	for _, data := range pngData {
		f.Write(data)
	}
}
