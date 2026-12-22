package vision

import (
	"image"
	"image/color"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func makeSyntheticPrintedPage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fillRect(img, 0, 0, w, h, color.RGBA{255, 255, 255, 255})
	// 绘制分布均匀且具有非重复特征的印刷锚点（模拟真实试卷题干与题号块）。
	for row := 0; row < 10; row++ {
		y := 40 + row*58
		for col := 0; col < 5; col++ {
			x := 35 + col*82
			fillRect(img, x, y, x+22, y+6, color.RGBA{25, 25, 25, 255})
			fillRect(img, x+((row*3+col*5)%14), y+8, x+((row*3+col*5)%14)+12, y+13, color.RGBA{45, 45, 45, 255})
			fillRect(img, x+4, y+16, x+20+((row+col)%9), y+19, color.RGBA{35, 35, 35, 255})
		}
	}
	return img
}

func TestRefineAlignmentPassesOnMatchedPageAndBlocksMissingAnchor(t *testing.T) {
	tmpl := makeSyntheticPrintedPage(460, 640)
	scan := makeSyntheticPrintedPage(460, 640)

	q1Box := domain.NormBox{0.10, 0.15, 0.35, 0.25}
	q2Box := domain.NormBox{0.55, 0.70, 0.85, 0.82}
	questions := []domain.Question{
		{ID: "q1", BBox: &q1Box},
		{ID: "q2", BBox: &q2Box},
	}

	rep := RefineAlignment(tmpl, scan, questions, 40)
	if !rep.Verified || len(rep.MissingQuestions) != 0 {
		t.Fatalf("expected alignment verified on identical printed page, got %+v", rep)
	}

	// 模拟扫描件严重遮挡/错页（整页下半部全白），必须拦截且标出 MissingQuestions。
	blankScan := image.NewRGBA(image.Rect(0, 0, 460, 640))
	fillRect(blankScan, 0, 0, 460, 640, color.RGBA{255, 255, 255, 255})
	blocked := RefineAlignment(tmpl, blankScan, questions, 40)
	if blocked.Verified || len(blocked.MissingQuestions) != 2 {
		t.Fatalf("expected blank/wrong page blocked with missing questions, got %+v", blocked)
	}

	// 尺寸不一致（裁切/错纸型）必须直接拦截。
	clipped := makeSyntheticPrintedPage(400, 640)
	clipRep := RefineAlignment(tmpl, clipped, questions, 40)
	if clipRep.Verified || clipRep.Mode != "failed" {
		t.Fatalf("expected size mismatch blocked, got %+v", clipRep)
	}
}

func TestValidateAnchorTilesTriggersMissingQuestionOnSparseArea(t *testing.T) {
	// 构造覆盖整页但避开右上角 qSparse 区域的匹配点，验证逐题独立校验能精确指出缺失题。
	var matches []AnchorMatch
	for r := 0; r < 6; r++ {
		for c := 0; c < 6; c++ {
			x := 0.10 + float64(c)*0.12
			y := 0.10 + float64(r)*0.14
			if x > 0.60 && y < 0.30 {
				continue
			}
			matches = append(matches, AnchorMatch{
				X:    x * 1000,
				Y:    y * 1000,
				DX:   0.5,
				DY:   0.4,
				Held: (r+2*c)%3 == 1,
			})
		}
	}
	covered := domain.NormBox{0.12, 0.12, 0.30, 0.20}
	sparse := domain.NormBox{0.92, 0.02, 0.99, 0.06} // 右上角远离所有留出点
	rep, missing := validateAnchorTiles(matches, nil, []domain.Question{
		{ID: "q-ok", BBox: &covered},
		{ID: "q-miss", BBox: &sparse},
	}, 1000, 1000)
	if rep == nil {
		t.Fatal("expected page-wide validation to pass")
	}
	if len(missing) != 1 || missing[0] != "q-miss" {
		t.Fatalf("expected only q-miss reported missing, got %v", missing)
	}
}
