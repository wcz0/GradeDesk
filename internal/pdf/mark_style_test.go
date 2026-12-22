package pdf

import "testing"

func TestNormalizeAndApplyMarkStyle(t *testing.T) {
	st := NormalizeMarkStyle(MarkStyle{CheckScale: 5.0, LineWidthMM: 0.01, NumberOffsetXMM: 99, NumberOffsetYMM: -99})
	if st.CheckScale != 2.0 || st.LineWidthMM != 0.2 || st.NumberOffsetXMM != 15 || st.NumberOffsetYMM != -15 {
		t.Fatalf("unexpected clamped style: %+v", st)
	}

	doc := NewDocument()
	pg := doc.AddPage(210, 297)
	ApplyMarkStyle(pg, "blank", 50, 60, 6, MarkStyle{CheckScale: 1.2, LineWidthMM: 0.6, CircleUnansweredNumber: true, NumberOffsetXMM: 2, NumberOffsetYMM: -1})
	ApplyMarkStyle(pg, "correct", 70, 60, 6, DefaultMarkStyle())
	raw := doc.Bytes()
	inflated := inflatePDFStreams(t, raw)
	if len(inflated) == 0 || inflated == "" {
		t.Fatal("expected non-empty drawing commands")
	}
}
