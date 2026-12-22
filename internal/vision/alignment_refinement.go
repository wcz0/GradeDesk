package vision

import (
	"image"
	"math"
	"sort"

	"github.com/wcz0/gradedesk/internal/domain"
)

const (
	feedBandKnots      = 10
	minCoarseInliers   = 30
	minRefinementMatch = 24
	minTrainingTiles   = 18
)

// AnchorMatch 描述模板与扫描图之间一对局部印刷定位点匹配。
type AnchorMatch struct {
	X, Y   float64
	DX, DY float64
	Held   bool
}

// AlignmentReport 汇总整页与逐题局部印刷定位校验结果（对齐上游 6834f2c）。
type AlignmentReport struct {
	Verified          bool     `json:"verified"`
	Mode              string   `json:"mode"` // coarse | feed_bands | feed_bands_dense | failed
	UsedDenseRecheck  bool     `json:"used_dense_recheck,omitempty"`
	TilesMatched      int      `json:"tiles_matched"`
	TilesVerified     int      `json:"tiles_verified"`
	HeldoutTiles      int      `json:"heldout_tiles"`
	HeldoutP95PX      float64  `json:"heldout_p95_px"`
	GlobalTileP95PX   float64  `json:"global_tile_p95_px,omitempty"`
	VerifiedQuestions []string `json:"verified_questions,omitempty"`
	MissingQuestions  []string `json:"missing_questions,omitempty"`
	Reason            string   `json:"reason,omitempty"`
}

// RefineAlignment 对齐上游 core/alignment_refinement.py（含提交 6834f2c 二次加密复查）：
//  1. 先以粗网格（25×12）检测模板与扫描件的印刷锚点并做独立留出校验；
//  2. 拟合 10 节分段线性进纸形变（IRLS），以留出点校验残差；
//  3. 若整页校验已通过且基础匹配点数充足（inliers >= 30），仅因个别题目缺少局部参照而失败时，
//     自动启用加密网格（52×22）重新拟合与留出复查一次；
//  4. 若复查后仍缺少定位参照、发生裁切/遮挡或形变超限，返回 Verified=false 并列出 MissingQuestions 供拦截复核。
func RefineAlignment(template, scan image.Image, questions []domain.Question, inliers int) AlignmentReport {
	tRGBA, _ := rgbaForProcessing(template)
	sRGBA, _ := rgbaForProcessing(scan)
	tb, sb := tRGBA.Bounds(), sRGBA.Bounds()
	w, h := tb.Dx(), tb.Dy()
	if w < 64 || h < 64 || sb.Dx() != w || sb.Dy() != h {
		return AlignmentReport{
			Mode:   "failed",
			Reason: "扫描件与模板尺寸不一致或过小，需人工核对",
		}
	}

	ref := grayBytes(tRGBA)
	tgt := grayBytes(sRGBA)

	// 第一轮：粗网格匹配与校验。
	matches := matchPrintAnchors(ref, tgt, w, h, false)
	if rep, missing := validateAnchorTiles(matches, nil, questions, w, h); rep != nil {
		if len(missing) == 0 {
			rep.Verified = true
			rep.Mode = "coarse"
			return *rep
		}
	}

	residual, globalP95, fitOK, fitReason := fitAndCorrectFeed(matches, w, h)
	if !fitOK {
		return AlignmentReport{
			Mode:             "failed",
			TilesMatched:     len(matches),
			MissingQuestions: missingQuestionIDs(questions),
			Reason:           fitReason,
		}
	}

	rep, missing := validateAnchorTiles(matches, residual, questions, w, h)
	if rep != nil && len(missing) == 0 {
		rep.Verified = true
		rep.Mode = "feed_bands"
		rep.GlobalTileP95PX = globalP95
		return *rep
	}

	// 二次加密复查条件：整页留出校验已通过、基础内点数充足、且存在缺失局部参照的题目。
	pageWideOK := rep != nil
	if pageWideOK && len(missing) > 0 && inliers >= minCoarseInliers {
		denseMatches := matchPrintAnchors(ref, tgt, w, h, true)
		denseRes, denseGlobalP95, denseFitOK, _ := fitAndCorrectFeed(denseMatches, w, h)
		if denseFitOK {
			if denseRep, denseMissing := validateAnchorTiles(denseMatches, denseRes, questions, w, h); denseRep != nil {
				denseRep.UsedDenseRecheck = true
				denseRep.GlobalTileP95PX = denseGlobalP95
				if len(denseMissing) == 0 {
					denseRep.Verified = true
					denseRep.Mode = "feed_bands_dense"
					return *denseRep
				}
				denseRep.Verified = false
				denseRep.Mode = "failed"
				denseRep.MissingQuestions = denseMissing
				denseRep.Reason = "加密复查后仍有试题缺少独立一致的印刷定位，已转待复核"
				return *denseRep
			}
		}
	}

	out := AlignmentReport{
		Verified:         false,
		Mode:             "failed",
		TilesMatched:     len(matches),
		MissingQuestions: missing,
		Reason:           "校正后仍有试题缺少独立一致的印刷定位，已转待复核",
	}
	if rep != nil {
		out.TilesVerified = rep.TilesVerified
		out.HeldoutTiles = rep.HeldoutTiles
		out.HeldoutP95PX = rep.HeldoutP95PX
		out.VerifiedQuestions = rep.VerifiedQuestions
		out.GlobalTileP95PX = globalP95
	}
	return out
}

func grayBytes(img *image.RGBA) []float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]float64, w*h)
	for y := 0; y < h; y++ {
		rowOff := y * img.Stride
		dstOff := y * w
		for x := 0; x < w; x++ {
			i := rowOff + x*4
			out[dstOff+x] = 0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])
		}
	}
	return out
}

func matchPrintAnchors(ref, scan []float64, w, h int, dense bool) []AnchorMatch {
	rows, cols := 25, 12
	dx := maxInt(11, int(math.Round(float64(w)*0.035)))
	dy := maxInt(8, int(math.Round(float64(h)*0.014)))
	reach := int(math.Round(0.050 * float64(minInt(w, h))))
	if dense {
		rows, cols = 52, 22
		dx = maxInt(7, int(math.Round(float64(w)*0.018)))
		dy = maxInt(5, int(math.Round(float64(h)*0.008)))
		reach = int(math.Round(0.015 * float64(minInt(w, h))))
	}
	if reach < 2 {
		reach = 2
	}

	var out []AnchorMatch
	for r := 0; r < rows; r++ {
		cy := int(math.Round((0.065 + (0.95-0.065)*float64(r)/float64(rows-1)) * float64(h)))
		for c := 0; c < cols; c++ {
			cx := int(math.Round((0.082 + (0.918-0.082)*float64(c)/float64(cols-1)) * float64(w)))
			x0, y0 := cx-dx, cy-dy
			x1, y1 := cx+dx, cy+dy
			if x0 < 0 || y0 < 0 || x1 > w || y1 > h {
				continue
			}
			pw, ph := x1-x0, y1-y0
			mean, std, darkRatio := patchStats(ref, w, x0, y0, pw, ph)
			if darkRatio < 0.035 || std < 26 {
				continue
			}

			ax := maxInt(0, x0-reach)
			ay := maxInt(0, y0-reach)
			bx := minInt(w, x1+reach)
			by := minInt(h, y1+reach)
			if bx-pw < ax || by-ph < ay {
				continue
			}

			bestScore := -2.0
			bestU, bestV := 0, 0
			var scores []float64
			sw := bx - pw - ax + 1
			sh := by - ph - ay + 1
			scores = make([]float64, sw*sh)
			for oy := 0; oy < sh; oy++ {
				for ox := 0; ox < sw; ox++ {
					s := patchNCC(ref, scan, w, x0, y0, ax+ox, ay+oy, pw, ph, mean, std)
					scores[oy*sw+ox] = s
					if s > bestScore {
						bestScore = s
						bestU = ox
						bestV = oy
					}
				}
			}
			if bestScore < 0.64 {
				continue
			}
			secondBest := -2.0
			for oy := 0; oy < sh; oy++ {
				for ox := 0; ox < sw; ox++ {
					if absInt(ox-bestU) <= 5 && absInt(oy-bestV) <= 5 {
						continue
					}
					if s := scores[oy*sw+ox]; s > secondBest {
						secondBest = s
					}
				}
			}
			if bestScore-secondBest < 0.055 {
				continue
			}
			out = append(out, AnchorMatch{
				X:    float64(cx),
				Y:    float64(cy),
				DX:   float64((ax + bestU) - x0),
				DY:   float64((ay + bestV) - y0),
				Held: (r+2*c)%3 == 1,
			})
		}
	}
	return out
}

func patchStats(img []float64, stride, x0, y0, pw, ph int) (mean, std, darkRatio float64) {
	n := float64(pw * ph)
	if n <= 0 {
		return 0, 0, 0
	}
	var sum, sumSq, dark float64
	for y := 0; y < ph; y++ {
		off := (y0+y)*stride + x0
		for x := 0; x < pw; x++ {
			v := img[off+x]
			sum += v
			sumSq += v * v
			if v < 165 {
				dark++
			}
		}
	}
	mean = sum / n
	variance := sumSq/n - mean*mean
	if variance < 0 {
		variance = 0
	}
	return mean, math.Sqrt(variance), dark / n
}

func patchNCC(ref, scan []float64, stride, rx0, ry0, sx0, sy0, pw, ph int, rMean, rStd float64) float64 {
	if rStd < 1e-6 {
		return -1
	}
	n := float64(pw * ph)
	var sSum, sSq, cross float64
	for y := 0; y < ph; y++ {
		rOff := (ry0+y)*stride + rx0
		sOff := (sy0+y)*stride + sx0
		for x := 0; x < pw; x++ {
			sv := scan[sOff+x]
			sSum += sv
			sSq += sv * sv
			cross += (ref[rOff+x] - rMean) * sv
		}
	}
	sMean := sSum / n
	sVar := sSq/n - sMean*sMean
	if sVar < 1e-6 {
		return -1
	}
	denom := n * rStd * math.Sqrt(sVar)
	return cross / denom
}

// fitAndCorrectFeed 对非留出点拟合 10 节分段线性进纸形变（含温和的横向斜率与 5 次 IRLS 鲁棒加权）。
func fitAndCorrectFeed(matches []AnchorMatch, w, h int) ([][2]float64, float64, bool, string) {
	var train []AnchorMatch
	rawErrs := make([]float64, len(matches))
	for i, m := range matches {
		rawErrs[i] = math.Hypot(m.DX, m.DY)
		if !m.Held {
			train = append(train, m)
		}
	}
	if len(matches) < minRefinementMatch || len(train) < minTrainingTiles {
		return nil, 0, false, "可独立验证的试题印刷匹配不足"
	}

	const k = feedBandKnots
	const dim = k * 2
	knots := make([]float64, k)
	for i := 0; i < k; i++ {
		knots[i] = 0.06 + (0.95-0.06)*float64(i)/float64(k-1)
	}

	design := make([][dim]float64, len(train))
	for i, m := range train {
		yn := m.Y / float64(h)
		xn := m.X/float64(w) - 0.5
		ws := interpKnotWeights(yn, knots)
		for j := 0; j < k; j++ {
			design[i][j] = ws[j]
			design[i][k+j] = ws[j] * xn
		}
	}

	// 正则矩阵（平顺性 + 微弱阻尼），防止边缘外推畸变。
	var reg [dim][dim]float64
	for i := 0; i < k-2; i++ {
		addQuadPenalty(&reg, []int{i, i + 1, i + 2}, []float64{1, -2, 1}, 0.8*0.8)
		addQuadPenalty(&reg, []int{k + i, k + i + 1, k + i + 2}, []float64{1, -2, 1}, 1.8*1.8)
	}
	for i := 0; i < k; i++ {
		reg[i][i] += 0.02 * 0.02
		reg[k+i][k+i] += 0.58 * 0.58
	}

	weights := make([]float64, len(train))
	for i := range weights {
		weights[i] = 1
	}

	var fitX, fitY [dim]float64
	for iter := 0; iter < 5; iter++ {
		var mat [dim][dim]float64 = reg
		var rhsX, rhsY [dim]float64
		for i, row := range design {
			wi := weights[i]
			for r := 0; r < dim; r++ {
				wr := wi * row[r]
				if wr == 0 {
					continue
				}
				rhsX[r] += wr * train[i].DX
				rhsY[r] += wr * train[i].DY
				for c := 0; c < dim; c++ {
					mat[r][c] += wr * row[c]
				}
			}
		}
		var okX, okY bool
		fitX, okX = solveLinearN(mat, rhsX)
		fitY, okY = solveLinearN(mat, rhsY)
		if !okX || !okY {
			return nil, 0, false, "进纸形变拟合失败，需人工核对"
		}
		for i, row := range design {
			var px, py float64
			for j := 0; j < dim; j++ {
				px += row[j] * fitX[j]
				py += row[j] * fitY[j]
			}
			err := math.Hypot(px-train[i].DX, py-train[i].DY)
			ratio := math.Min(1.0, 2.6/math.Max(err, 0.01))
			weights[i] = ratio * ratio
		}
	}

	// 检查相邻节之间的形变步长是否越界（拒绝折页与过度拉伸）。
	for i := 0; i < k-1; i++ {
		if math.Abs(fitY[i+1]-fitY[i]) > 0.047*float64(h) || math.Abs(fitX[i+1]-fitX[i]) > 0.047*float64(w) {
			return nil, 0, false, "局部形变超出可验证范围"
		}
	}

	residuals := make([][2]float64, len(matches))
	for i, m := range matches {
		yn := m.Y / float64(h)
		xn := m.X/float64(w) - 0.5
		ws := interpKnotWeights(yn, knots)
		var px, py float64
		for j := 0; j < k; j++ {
			px += ws[j]*fitX[j] + ws[j]*xn*fitX[k+j]
			py += ws[j]*fitY[j] + ws[j]*xn*fitY[k+j]
		}
		residuals[i] = [2]float64{m.DX - px, m.DY - py}
	}
	return residuals, percentile(rawErrs, 95), true, ""
}

func validateAnchorTiles(matches []AnchorMatch, overrides [][2]float64, questions []domain.Question, w, h int) (*AlignmentReport, []string) {
	if len(matches) < 15 {
		return nil, missingQuestionIDs(questions)
	}
	scale := math.Max(0.65, math.Min(2.0, float64(w)/1106.0))
	thresh := 3.8 * scale

	var (
		goodCount   int
		heldTotal   int
		heldGoodErr []float64
		heldGoodXY  [][2]float64
	)
	for i, m := range matches {
		dx, dy := m.DX, m.DY
		if overrides != nil {
			dx, dy = overrides[i][0], overrides[i][1]
		}
		err := math.Hypot(dx, dy)
		good := err <= thresh
		if good {
			goodCount++
		}
		if m.Held {
			heldTotal++
			if good {
				heldGoodErr = append(heldGoodErr, err)
				heldGoodXY = append(heldGoodXY, [2]float64{m.X / float64(w), m.Y / float64(h)})
			}
		}
	}

	if len(heldGoodErr) < 5 || float64(goodCount)/float64(len(matches)) < 0.73 || (heldTotal > 0 && float64(len(heldGoodErr)) < 0.70*float64(heldTotal)) {
		return nil, missingQuestionIDs(questions)
	}
	minX, maxX, minY, maxY := heldGoodXY[0][0], heldGoodXY[0][0], heldGoodXY[0][1], heldGoodXY[0][1]
	for _, xy := range heldGoodXY[1:] {
		if xy[0] < minX {
			minX = xy[0]
		}
		if xy[0] > maxX {
			maxX = xy[0]
		}
		if xy[1] < minY {
			minY = xy[1]
		}
		if xy[1] > maxY {
			maxY = xy[1]
		}
	}
	if maxX-minX < 0.27 || maxY-minY < 0.27 {
		return nil, missingQuestionIDs(questions)
	}

	var verified, missing []string
	for _, q := range questions {
		box := q.BBox
		if box == nil {
			box = q.MarkBox
		}
		if box == nil {
			continue
		}
		found := false
		for _, xy := range heldGoodXY {
			if xy[0] >= box[0]-0.32 && xy[0] <= box[2]+0.32 && xy[1] >= box[1]-0.060 && xy[1] <= box[3]+0.060 {
				found = true
				break
			}
		}
		if found {
			verified = append(verified, q.ID)
		} else {
			missing = append(missing, q.ID)
		}
	}

	return &AlignmentReport{
		TilesMatched:      len(matches),
		TilesVerified:     goodCount,
		HeldoutTiles:      len(heldGoodErr),
		HeldoutP95PX:      percentile(heldGoodErr, 95),
		VerifiedQuestions: verified,
		MissingQuestions:  missing,
	}, missing
}

func missingQuestionIDs(questions []domain.Question) []string {
	var out []string
	for _, q := range questions {
		if q.BBox != nil || q.MarkBox != nil {
			out = append(out, q.ID)
		}
	}
	return out
}

func interpKnotWeights(y float64, knots []float64) [feedBandKnots]float64 {
	var ws [feedBandKnots]float64
	if y <= knots[0] {
		ws[0] = 1
		return ws
	}
	last := len(knots) - 1
	if y >= knots[last] {
		ws[last] = 1
		return ws
	}
	for i := 0; i < last; i++ {
		if y >= knots[i] && y <= knots[i+1] {
			t := (y - knots[i]) / (knots[i+1] - knots[i])
			ws[i] = 1 - t
			ws[i+1] = t
			return ws
		}
	}
	ws[last] = 1
	return ws
}

func addQuadPenalty(mat *[feedBandKnots * 2][feedBandKnots * 2]float64, idxs []int, coeffs []float64, scale float64) {
	for i, ri := range idxs {
		for j, cj := range idxs {
			mat[ri][cj] += scale * coeffs[i] * coeffs[j]
		}
	}
}

func solveLinearN(a [feedBandKnots * 2][feedBandKnots * 2]float64, b [feedBandKnots * 2]float64) ([feedBandKnots * 2]float64, bool) {
	const n = feedBandKnots * 2
	for col := 0; col < n; col++ {
		pivot := col
		maxAbs := math.Abs(a[col][col])
		for row := col + 1; row < n; row++ {
			if v := math.Abs(a[row][col]); v > maxAbs {
				maxAbs = v
				pivot = row
			}
		}
		if maxAbs < 1e-12 {
			return [n]float64{}, false
		}
		if pivot != col {
			a[col], a[pivot] = a[pivot], a[col]
			b[col], b[pivot] = b[pivot], b[col]
		}
		diag := a[col][col]
		for c := col; c < n; c++ {
			a[col][c] /= diag
		}
		b[col] /= diag
		for row := 0; row < n; row++ {
			if row == col {
				continue
			}
			f := a[row][col]
			if f == 0 {
				continue
			}
			for c := col; c < n; c++ {
				a[row][c] -= f * a[col][c]
			}
			b[row] -= f * b[col]
		}
	}
	return b, true
}

func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	pos := (p / 100.0) * float64(len(cp)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return cp[lo]
	}
	t := pos - float64(lo)
	return cp[lo]*(1-t) + cp[hi]*t
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
