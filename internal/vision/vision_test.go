package vision

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestSolveHomographyAndWarpRoundTrip(t *testing.T) {
	src := [4]Point{{20, 15}, {180, 30}, {190, 260}, {10, 240}}
	dst := [4]Point{{0, 0}, {199, 0}, {199, 279}, {0, 279}}
	h, err := SolveHomography(src, dst)
	if err != nil {
		t.Fatalf("SolveHomography failed: %v", err)
	}
	for i := 0; i < 4; i++ {
		x, y, ok := h.Apply(src[i].X, src[i].Y)
		if !ok || math.Abs(x-dst[i].X) > 1e-6 || math.Abs(y-dst[i].Y) > 1e-6 {
			t.Errorf("corner %d mapped to (%v,%v), want %+v", i, x, y, dst[i])
		}
	}

	// 合成一张暗背景上的白色斜纸片并验证 WarpPerspective 输出中心为白色。
	img := image.NewRGBA(image.Rect(0, 0, 210, 290))
	fillRect(img, 0, 0, 210, 290, color.RGBA{30, 30, 30, 255})
	// 先构造一个略小的矩形纸片（模拟已检测角点）。
	fillRect(img, 30, 40, 180, 250, color.RGBA{245, 245, 245, 255})
	warped, err := WarpPerspective(img, [4]Point{{30, 40}, {179, 40}, {179, 249}, {30, 249}}, 150, 210)
	if err != nil {
		t.Fatalf("WarpPerspective failed: %v", err)
	}
	c := warped.RGBAAt(75, 105)
	if c.R < 240 || c.G < 240 || c.B < 240 {
		t.Fatalf("expected white interior after warp, got %+v", c)
	}
}

func TestRotateAndCropNormBox(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	fillRect(img, 0, 0, 40, 20, color.RGBA{255, 255, 255, 255})
	fillRect(img, 0, 0, 10, 10, color.RGBA{255, 0, 0, 255})

	rot := Rotate90CW(img, 1)
	if rot.Bounds().Dx() != 20 || rot.Bounds().Dy() != 40 {
		t.Fatalf("unexpected rotated bounds: %v", rot.Bounds())
	}
	// 原左上红块顺时针转 90° 后位于右上角。
	if c := rot.RGBAAt(15, 5); c.R != 255 || c.G != 0 {
		t.Fatalf("expected red at top-right after 90 CW, got %+v", c)
	}

	crop := CropNormBox(img, domain.NormBox{0, 0, 0.25, 0.5})
	if crop.Bounds().Dx() != 10 || crop.Bounds().Dy() != 10 {
		t.Fatalf("unexpected crop bounds: %v", crop.Bounds())
	}
	if c := crop.RGBAAt(5, 5); c.R != 255 || c.G != 0 {
		t.Fatalf("expected red inside crop, got %+v", c)
	}
}

func TestEqualizeIlluminationBrightensShadow(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 120))
	for y := 0; y < 120; y++ {
		lum := uint8(180 + (y*60)/120) // 上部较暗阴影，下部正常亮度
		for x := 0; x < 100; x++ {
			img.SetRGBA(x, y, color.RGBA{lum, lum, lum, 255})
		}
	}
	eq := EqualizeIllumination(img)
	topBefore := img.RGBAAt(50, 10).R
	topAfter := eq.RGBAAt(50, 10).R
	if topAfter <= topBefore {
		t.Fatalf("expected shadowed top brightened: before=%d after=%d", topBefore, topAfter)
	}
	if got := img.RGBAAt(50, 10).R; got != topBefore {
		t.Fatalf("EqualizeIllumination must not mutate input: before=%d after=%d", topBefore, got)
	}
}

func TestDetectDocumentQuadAndCorrectPhoto(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 400))
	fillRect(img, 0, 0, 300, 400, color.RGBA{25, 25, 25, 255})
	// 在暗桌面放一张近似 A4 比例的白纸。
	fillRect(img, 45, 50, 255, 347, color.RGBA{242, 242, 242, 255})
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	origPixel := img.RGBAAt(100, 100)

	out, warped, err := CorrectPhoto(img, paper, 1000)
	if err != nil {
		t.Fatalf("CorrectPhoto failed: %v", err)
	}
	if !warped {
		t.Fatal("expected document quad detected and warped")
	}
	ratio := float64(out.Bounds().Dx()) / float64(out.Bounds().Dy())
	if math.Abs(ratio-paper.WidthMM/paper.HeightMM) > 0.02 {
		t.Fatalf("unexpected warped aspect ratio: %v", ratio)
	}
	if got := img.RGBAAt(100, 100); got != origPixel {
		t.Fatalf("CorrectPhoto must not mutate caller image: before=%+v after=%+v", origPixel, got)
	}
}

func TestInkNearCropEdge(t *testing.T) {
	clean := image.NewRGBA(image.Rect(0, 0, 80, 40))
	fillRect(clean, 0, 0, 80, 40, color.RGBA{255, 255, 255, 255})
	fillRect(clean, 30, 15, 50, 25, color.RGBA{20, 20, 20, 255})
	if r := InkNearCropEdge(clean, 4, 150, 0.03); r.Any() {
		t.Fatalf("expected no edge risk on centered ink, got %+v", r)
	}

	clipped := image.NewRGBA(image.Rect(0, 0, 80, 40))
	fillRect(clipped, 0, 0, 80, 40, color.RGBA{255, 255, 255, 255})
	fillRect(clipped, 72, 10, 80, 30, color.RGBA{20, 20, 20, 255})
	r := InkNearCropEdge(clipped, 4, 150, 0.03)
	if !r.Right || r.Left || r.Top || r.Bottom {
		t.Fatalf("expected only Right edge risk, got %+v", r)
	}
}

func TestAlignTranslation(t *testing.T) {
	tmpl := image.NewRGBA(image.Rect(0, 0, 160, 220))
	fillRect(tmpl, 0, 0, 160, 220, color.RGBA{255, 255, 255, 255})
	fillRect(tmpl, 40, 60, 100, 80, color.RGBA{0, 0, 0, 255})
	fillRect(tmpl, 50, 140, 110, 155, color.RGBA{0, 0, 0, 255})

	// 扫描件向右平移 +5px，向下平移 +4px
	shifted := image.NewRGBA(image.Rect(0, 0, 160, 220))
	fillRect(shifted, 0, 0, 160, 220, color.RGBA{255, 255, 255, 255})
	fillRect(shifted, 45, 64, 105, 84, color.RGBA{0, 0, 0, 255})
	fillRect(shifted, 55, 144, 115, 159, color.RGBA{0, 0, 0, 255})

	dx, dy := AlignTranslation(tmpl, shifted, 12)
	if math.Abs(float64(dx-5)) > 1 || math.Abs(float64(dy-4)) > 1 {
		t.Fatalf("expected shift near (5,4), got (%d,%d)", dx, dy)
	}
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}
