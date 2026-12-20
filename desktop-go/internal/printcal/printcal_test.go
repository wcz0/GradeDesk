package printcal

import (
	"math"
	"reflect"
	"testing"

	"github.com/wcz0/gradedesk/desktop-go/internal/domain"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestInverseRecoversTemplatePoints4Param(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 195, HeightMM: 270}
	shifts, err := OutputCalibration(-1, -8, 2, 0, paper)
	if err != nil {
		t.Fatalf("OutputCalibration failed: %v", err)
	}
	pts := []Point{{90, 35}, {97.5, 135}, {100, 235}}
	for _, p := range pts {
		cmd := CommandPoint(p.X, p.Y, paper, shifts)
		ratio := (cmd.Y - 35) / 200
		gotX := cmd.X - 1 + 3*ratio
		gotY := cmd.Y - 8 + 8*ratio
		if !almostEqual(gotX, p.X, 1e-9) || !almostEqual(gotY, p.Y, 1e-9) {
			t.Errorf("point %+v recovered as (%v,%v)", p, gotX, gotY)
		}
	}
	if p := CommandPoint(90, 235, paper, shifts); !almostEqual(p.Y, 235, 1e-9) {
		t.Errorf("expected bottom Y=235 unchanged, got %v", p.Y)
	}
	if p := CommandPoint(90, 35, paper, shifts); p.Y <= 42 {
		t.Errorf("expected top Y > 42, got %v", p.Y)
	}
}

func TestInverseRecoversTemplatePoints6Param(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	shifts, err := ValidateProfile([]float64{1.2, -2.5, -0.8, 1.5, 0.005, -0.003}, paper)
	if err != nil {
		t.Fatalf("ValidateProfile failed: %v", err)
	}
	top := InsetMM(paper.HeightMM)
	span := paper.HeightMM - 2*top
	a, c := shifts[4], shifts[5]
	b := (shifts[2] - shifts[0]) / span
	d := 1 + (shifts[3]-shifts[1])/span

	target := Point{X: 145, Y: 180}
	cmd := CommandPoint(target.X, target.Y, paper, shifts)
	u := cmd.X - paper.WidthMM/2
	v := cmd.Y - top
	gotX := paper.WidthMM/2 + shifts[0] + (1+a)*u + b*v
	gotY := top + shifts[1] + c*u + d*v
	if !almostEqual(gotX, target.X, 1e-9) || !almostEqual(gotY, target.Y, 1e-9) {
		t.Errorf("6-param recovery mismatch: got (%v,%v), want %+v", gotX, gotY, target)
	}
}

func TestValidationLimits(t *testing.T) {
	a4 := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	if _, err := OutputCalibration(26, 0, 0, 0, a4); err == nil {
		t.Error("expected error for shift > 25mm")
	}
	if _, err := OutputCalibration(0, 0, 0, 0, domain.PaperSize{WidthMM: 100, HeightMM: 50}); err == nil {
		t.Error("expected error for paper height < 70mm")
	}
	if _, err := ValidateProfile([]float64{0, 0, 0, 0, 0.03, 0}, a4); err == nil {
		t.Error("expected error for horizontal scale > 0.025")
	}
}

func TestSelectSheets(t *testing.T) {
	avail := []int{1, 2, 4, 5, 6}
	got, err := SelectSheets(avail, "1，4–5")
	if err != nil {
		t.Fatalf("SelectSheets failed: %v", err)
	}
	want := []int{1, 4, 5}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := SelectSheets(avail, "2-4"); err == nil {
		t.Error("expected error for excluded sheet 3 in range")
	}
}
