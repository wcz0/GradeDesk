package vision

import (
	"image"
	"image/color"
	"testing"
)

func blankTestCanvas(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	return img
}

func TestIsBlankPageDetectsBlankAndContent(t *testing.T) {
	blank := blankTestCanvas(200, 300)
	cov, isBlank := IsBlankPage(blank, 0)
	if !isBlank || cov != 0 {
		t.Fatalf("expected blank page, got coverage=%v blank=%v", cov, isBlank)
	}

	// 浅灰扫描底噪不应被当作墨迹。
	noise := blankTestCanvas(200, 300)
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			noise.Set(x, y, color.RGBA{R: 210, G: 210, B: 210, A: 255})
		}
	}
	if cov, isBlank := IsBlankPage(noise, 0); !isBlank || cov != 0 {
		t.Fatalf("light scanner noise should stay blank, got coverage=%v blank=%v", cov, isBlank)
	}

	content := blankTestCanvas(200, 300)
	for y := 10; y < 70; y++ {
		for x := 10; x < 110; x++ {
			content.Set(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
	cov, isBlank = IsBlankPage(content, 0)
	if isBlank {
		t.Fatalf("content page should not be blank, coverage=%v", cov)
	}
	if cov < 0.05 || cov > 0.15 {
		t.Fatalf("expected ink coverage around 0.1, got %v", cov)
	}

	// 少量深色墨迹仍应因低于阈值被判定为空白。
	light := blankTestCanvas(400, 400)
	light.Set(0, 0, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	if _, isBlank := IsBlankPage(light, 0); !isBlank {
		t.Fatal("single dark pixel should still be treated as blank")
	}
}

func TestInkCoverageNilAndTinyInputs(t *testing.T) {
	if got := InkCoverage(nil, 0); got != 0 {
		t.Fatalf("nil image coverage = %v, want 0", got)
	}
	tiny := blankTestCanvas(1, 1)
	tiny.Set(0, 0, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	if got := InkCoverage(tiny, 64); got != 1 {
		t.Fatalf("single dark pixel coverage = %v, want 1", got)
	}
}
