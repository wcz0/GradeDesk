package printcal

import (
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestProfileStoreAndDuplicatePrintGuard(t *testing.T) {
	s := NewProfileStore(t.TempDir())
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	if err := s.SaveProfile(CalibrationProfile{
		PrinterName: "HP LaserJet",
		Paper:       paper,
		Shifts:      []float64{1.2, -0.5, 0.8, 0.0},
	}); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	got, ok := s.GetProfile("HP LaserJet", paper)
	if !ok || got.Shifts[0] != 1.2 {
		t.Fatalf("unexpected profile: ok=%v got=%+v", ok, got)
	}

	dup, err := s.RecordAndCheckPrintJob(PrintJobRecord{JobID: "j1", BatchID: "b1", PaperRange: "1-5", Side: "front"})
	if err != nil || dup {
		t.Fatalf("first print job should not be duplicate: dup=%v err=%v", dup, err)
	}
	if err := s.ConfirmPrintJob("j1"); err != nil {
		t.Fatalf("ConfirmPrintJob failed: %v", err)
	}
	dup2, err := s.RecordAndCheckPrintJob(PrintJobRecord{JobID: "j2", BatchID: "b1", PaperRange: "1-5", Side: "front"})
	if err != nil || !dup2 {
		t.Fatalf("expected duplicate warning after confirm: dup=%v err=%v", dup2, err)
	}
}
