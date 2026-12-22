package printcal

import (
	"math"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestBatchReframeEstimateAndApply(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	orig := BatchReframe{ScaleX: 0.95, ScaleY: 0.96, OffsetXMM: 2.5, OffsetYMM: -1.8}

	refA := [2]float64{0.1, 0.1}
	refB := [2]float64{0.9, 0.9}
	ax, ay := ApplyBatchReframe(refA[0]*paper.WidthMM, refA[1]*paper.HeightMM, paper, orig)
	bx, by := ApplyBatchReframe(refB[0]*paper.WidthMM, refB[1]*paper.HeightMM, paper, orig)

	est, err := EstimateBatchReframe(refA, refB, [2]float64{ax / paper.WidthMM, ay / paper.HeightMM}, [2]float64{bx / paper.WidthMM, by / paper.HeightMM}, paper)
	if err != nil {
		t.Fatalf("EstimateBatchReframe failed: %v", err)
	}
	if math.Abs(est.ScaleX-orig.ScaleX) > 1e-6 || math.Abs(est.ScaleY-orig.ScaleY) > 1e-6 ||
		math.Abs(est.OffsetXMM-orig.OffsetXMM) > 1e-6 || math.Abs(est.OffsetYMM-orig.OffsetYMM) > 1e-6 {
		t.Fatalf("reframe mismatch: want=%+v got=%+v", orig, est)
	}
	if _, err := ValidateBatchReframe(BatchReframe{ScaleX: 1.8, ScaleY: 1}); err == nil {
		t.Fatal("expected out-of-range scale rejected")
	}
}
