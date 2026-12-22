package vision

import (
	"image"
	"image/color"
	"testing"
)

func TestBuildCleanCopyRemovesUniqueHandwritingAndKeepsPrint(t *testing.T) {
	w, h := 40, 40
	makeBase := func() *image.RGBA {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		fillRect(im, 0, 0, w, h, color.RGBA{250, 250, 250, 255})
		// 所有试卷共有的印刷黑线（保留）。
		fillRect(im, 5, 18, 35, 22, color.RGBA{20, 20, 20, 255})
		return im
	}
	p1 := makeBase()
	fillRect(p1, 10, 5, 15, 12, color.RGBA{10, 10, 10, 255}) // p1 独有手写
	p2 := makeBase()
	fillRect(p2, 20, 5, 25, 12, color.RGBA{10, 10, 10, 255}) // p2 独有手写
	p3 := makeBase()
	fillRect(p3, 15, 28, 22, 34, color.RGBA{10, 10, 10, 255}) // p3 独有手写

	clean, err := BuildCleanCopy([]image.Image{p1, p2, p3})
	if err != nil {
		t.Fatalf("BuildCleanCopy failed: %v", err)
	}
	if c := clean.RGBAAt(12, 8); c.R < 240 {
		t.Fatalf("expected p1 handwriting removed, got %+v", c)
	}
	if c := clean.RGBAAt(22, 8); c.R < 240 {
		t.Fatalf("expected p2 handwriting removed, got %+v", c)
	}
	if c := clean.RGBAAt(20, 20); c.R > 40 {
		t.Fatalf("expected shared print line preserved, got %+v", c)
	}
	if _, err := BuildCleanCopy([]image.Image{p1}); err == nil {
		t.Fatal("expected error when fewer than 2 pages")
	}
}
