package vision

import (
	"image"
	"image/color"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestCheckScanQualityDetectsSizeAspectAndExposure(t *testing.T) {
	a4 := domain.PaperSize{WidthMM: 210, HeightMM: 297}

	// 过小分辨率应被拒绝。
	tiny := image.NewRGBA(image.Rect(0, 0, 120, 160))
	fillRect(tiny, 0, 0, 120, 160, color.RGBA{240, 240, 240, 255})
	if r := CheckScanQuality(tiny, a4); !r.ShouldReject {
		t.Fatalf("expected tiny image rejected, got %+v", r)
	}

	// 宽高比严重不符应被拒绝。
	wide := image.NewRGBA(image.Rect(0, 0, 900, 420))
	fillRect(wide, 0, 0, 900, 420, color.RGBA{240, 240, 240, 255})
	if r := CheckScanQuality(wide, a4); !r.ShouldReject {
		t.Fatalf("expected aspect mismatch rejected, got %+v", r)
	}

	// 正常比例且含清晰印刷线条的 A4 扫描件应通过。
	good := image.NewRGBA(image.Rect(0, 0, 630, 891))
	fillRect(good, 0, 0, 630, 891, color.RGBA{245, 245, 245, 255})
	for y := 40; y < 860; y += 20 {
		fillRect(good, 40, y, 590, y+6, color.RGBA{20, 20, 20, 255})
	}
	if r := CheckScanQuality(good, a4); !r.OK || r.ShouldReject {
		t.Fatalf("expected clean A4 scan OK, got %+v", r)
	}

	// 严重偏暗应告警。
	dark := image.NewRGBA(image.Rect(0, 0, 630, 891))
	fillRect(dark, 0, 0, 630, 891, color.RGBA{30, 30, 30, 255})
	if r := CheckScanQuality(dark, a4); r.OK || len(r.Issues) == 0 {
		t.Fatalf("expected dark scan warning, got %+v", r)
	}
}
