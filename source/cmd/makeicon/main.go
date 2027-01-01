package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func abs(x float64) float64 { return math.Abs(x) }
func blend(a, b color.RGBA, t float64) color.RGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return color.RGBA{uint8(float64(a.R)*(1-t) + float64(b.R)*t), uint8(float64(a.G)*(1-t) + float64(b.G)*t), uint8(float64(a.B)*(1-t) + float64(b.B)*t), 255}
}
func pixel(x, y float64) color.RGBA {
	qx, qy := abs(x-.5)-.38, abs(y-.5)-.38
	if math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) > .12 {
		return color.RGBA{}
	}
	c := blend(color.RGBA{12, 30, 57, 255}, color.RGBA{37, 94, 152, 255}, .2+.65*x-.15*y)
	dx, dy := x-.5, y-.46
	r := math.Hypot(dx, dy)
	if r < .315 {
		c = blend(color.RGBA{27, 67, 113, 255}, color.RGBA{201, 229, 248, 255}, .88-math.Hypot(dx+.10, dy+.13)*1.6)
		line := false
		if abs(r-.302) < .009 {
			line = true
		}
		for _, w := range []float64{.12, .225} {
			if abs(dx*dx/(w*w)+dy*dy/(.315*.315)-1) < .062 {
				line = true
			}
		}
		for _, v := range []float64{-.18, 0, .18} {
			yy := dy - v
			if abs(yy*yy/(.047*.047)+dx*dx/(.29*.29)-1) < .13 {
				line = true
			}
		}
		if line {
			c = blend(c, color.RGBA{242, 250, 255, 255}, .78)
		}
		if abs(dy+.53*dx) < .075 {
			c = blend(color.RGBA{150, 20, 40, 255}, color.RGBA{246, 60, 78, 255}, x+.18)
		}
	}
	if y > .855 && y < .89 && x > .22 && x < .78 {
		c = color.RGBA{232, 46, 64, 255}
	}
	return c
}
func makeImage(size int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var rr, gg, bb, aa int
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					c := pixel((float64(x)+(float64(sx)+.5)/4)/float64(size), (float64(y)+(float64(sy)+.5)/4)/float64(size))
					rr += int(c.R) * int(c.A)
					gg += int(c.G) * int(c.A)
					bb += int(c.B) * int(c.A)
					aa += int(c.A)
				}
			}
			if aa > 0 {
				im.SetNRGBA(x, y, color.NRGBA{uint8(rr / aa), uint8(gg / aa), uint8(bb / aa), uint8(aa / 16)})
			}
		}
	}
	return im
}
func main() {
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	var parts [][]byte
	for _, size := range sizes {
		im := makeImage(size)
		var b bytes.Buffer
		png.Encode(&b, im)
		parts = append(parts, b.Bytes())
		if size == 256 {
			os.WriteFile("web/icon.png", b.Bytes(), 0644)
		}
	}
	var ico bytes.Buffer
	write := func(v any) { binary.Write(&ico, binary.LittleEndian, v) }
	write(uint16(0))
	write(uint16(1))
	write(uint16(len(parts)))
	off := 6 + 16*len(parts)
	for i, b := range parts {
		ico.WriteByte(byte(sizes[i]))
		ico.WriteByte(byte(sizes[i]))
		ico.WriteByte(0)
		ico.WriteByte(0)
		write(uint16(1))
		write(uint16(32))
		write(uint32(len(b)))
		write(uint32(off))
		off += len(b)
	}
	for _, b := range parts {
		ico.Write(b)
	}
	if e := os.WriteFile("app.ico", ico.Bytes(), 0644); e != nil {
		panic(e)
	}
}
