package vision

import (
	"image"
	"testing"
)

func makeBenchRGBA(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		v := uint8((i / 4) % 256)
		img.Pix[i] = v
		img.Pix[i+1] = v
		img.Pix[i+2] = v
		img.Pix[i+3] = 255
	}
	return img
}

func BenchmarkRotate90CW(b *testing.B) {
	img := makeBenchRGBA(1200, 1600)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Rotate90CW(img, 1)
	}
}

func BenchmarkResizeBilinear(b *testing.B) {
	img := makeBenchRGBA(2000, 2800)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ResizeBilinear(img, 1000, 1400)
	}
}

func BenchmarkWarpPerspective(b *testing.B) {
	img := makeBenchRGBA(1200, 1600)
	quad := [4]Point{{20, 20}, {1180, 30}, {1170, 1580}, {25, 1570}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = WarpPerspective(img, quad, 800, 1100)
	}
}
