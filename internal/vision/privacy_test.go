package vision

import (
	"image"
	"image/color"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestMaskHeaderPrivacyRedactsWithoutMutatingInput(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 200))
	fillRect(img, 0, 0, 100, 200, color.RGBA{255, 255, 255, 255})
	// 卷头区域写入深色模拟姓名/学号笔迹。
	fillRect(img, 20, 4, 80, 12, color.RGBA{10, 10, 10, 255})
	// 作答区域保留深色笔迹。
	fillRect(img, 20, 100, 40, 110, color.RGBA{15, 15, 15, 255})

	masked := MaskHeaderPrivacy(img, DefaultHeaderPrivacyBoxes())
	if c := masked.RGBAAt(50, 8); c.R < 200 {
		t.Fatalf("expected header redacted, got %+v", c)
	}
	if c := masked.RGBAAt(30, 105); c.R > 30 {
		t.Fatalf("expected answer area preserved, got %+v", c)
	}
	if c := img.RGBAAt(50, 8); c.R > 30 {
		t.Fatalf("MaskHeaderPrivacy must not mutate caller image, got %+v", c)
	}

	custom := MaskHeaderPrivacy(img, []domain.NormBox{{0.1, 0.4, 0.5, 0.6}})
	if c := custom.RGBAAt(30, 105); c.R < 200 {
		t.Fatalf("expected custom box redacted, got %+v", c)
	}
}
