package vision

import (
	"errors"
	"image"
	"math"
)

// Point 表示图像像素坐标点。
type Point struct {
	X float64
	Y float64
}

// Matrix3 表示行主序 3×3 齐次变换矩阵。
type Matrix3 [9]float64

// Apply 使用 3×3 单应矩阵将平面点 (x, y) 映射到目标坐标。
func (m Matrix3) Apply(x, y float64) (float64, float64, bool) {
	w := m[6]*x + m[7]*y + m[8]
	if math.Abs(w) < 1e-12 {
		return 0, 0, false
	}
	return (m[0]*x + m[1]*y + m[2]) / w, (m[3]*x + m[4]*y + m[5]) / w, true
}

// OrderQuad 将任意顺序的四个角点排序为 [左上, 右上, 右下, 左下]。
func OrderQuad(pts [4]Point) [4]Point {
	// 按 x+y 最小/最大定左上/右下，按 x-y 最大/最小定右上/左下。
	tl, tr, br, bl := pts[0], pts[0], pts[0], pts[0]
	minSum, maxSum := math.Inf(1), math.Inf(-1)
	minDiff, maxDiff := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		sum := p.X + p.Y
		diff := p.X - p.Y
		if sum < minSum {
			minSum, tl = sum, p
		}
		if sum > maxSum {
			maxSum, br = sum, p
		}
		if diff > maxDiff {
			maxDiff, tr = diff, p
		}
		if diff < minDiff {
			minDiff, bl = diff, p
		}
	}
	return [4]Point{tl, tr, br, bl}
}

// QuadArea 使用鞋带公式计算四边形面积。
func QuadArea(pts [4]Point) float64 {
	var sum float64
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		sum += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return math.Abs(sum) / 2.0
}

// SolveHomography 通过 4 对对应点求解 3×3 单应矩阵（h[8] = 1），将 src[i] 映射至 dst[i]。
func SolveHomography(src, dst [4]Point) (Matrix3, error) {
	var a [8][9]float64
	for i := 0; i < 4; i++ {
		x, y := src[i].X, src[i].Y
		u, v := dst[i].X, dst[i].Y
		r1 := 2 * i
		r2 := r1 + 1
		a[r1] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[r2] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	sol, err := solveLinear8(a)
	if err != nil {
		return Matrix3{}, err
	}
	return Matrix3{
		sol[0], sol[1], sol[2],
		sol[3], sol[4], sol[5],
		sol[6], sol[7], 1,
	}, nil
}

// solveLinear8 使用列主元高斯消元求解 8×8 线性方程组。
func solveLinear8(a [8][9]float64) ([8]float64, error) {
	for col := 0; col < 8; col++ {
		pivot := col
		maxAbs := math.Abs(a[col][col])
		for row := col + 1; row < 8; row++ {
			if v := math.Abs(a[row][col]); v > maxAbs {
				maxAbs = v
				pivot = row
			}
		}
		if maxAbs < 1e-12 {
			return [8]float64{}, errors.New("四点共线或退化，无法求解透视变换矩阵")
		}
		if pivot != col {
			a[col], a[pivot] = a[pivot], a[col]
		}
		diag := a[col][col]
		for k := col; k < 9; k++ {
			a[col][k] /= diag
		}
		for row := 0; row < 8; row++ {
			if row == col {
				continue
			}
			factor := a[row][col]
			for k := col; k < 9; k++ {
				a[row][k] -= factor * a[col][k]
			}
		}
	}
	var x [8]float64
	for i := 0; i < 8; i++ {
		x[i] = a[i][8]
	}
	return x, nil
}

// WarpPerspective 将源图像按四边形 srcQuad 透视拉正为 dstW×dstH 矩形图像（采用反向映射 + 双线性插值）。
func WarpPerspective(src *image.RGBA, srcQuad [4]Point, dstW, dstH int) (*image.RGBA, error) {
	if dstW < 1 || dstH < 1 {
		return nil, errors.New("目标图像尺寸必须大于 0")
	}
	dstQuad := [4]Point{
		{X: 0, Y: 0},
		{X: float64(dstW - 1), Y: 0},
		{X: float64(dstW - 1), Y: float64(dstH - 1)},
		{X: 0, Y: float64(dstH - 1)},
	}
	// 直接求逆向矩阵：目标像素 -> 源图像像素。
	inv, err := SolveHomography(dstQuad, srcQuad)
	if err != nil {
		return nil, err
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	maxX, maxY := float64(sw-1), float64(sh-1)
	for y := 0; y < dstH; y++ {
		dRow := y * dst.Stride
		for x := 0; x < dstW; x++ {
			di := dRow + x*4
			sx, sy, ok := inv.Apply(float64(x), float64(y))
			if !ok || sx < 0 || sy < 0 || sx > maxX || sy > maxY {
				dst.Pix[di] = 255
				dst.Pix[di+1] = 255
				dst.Pix[di+2] = 255
				dst.Pix[di+3] = 255
				continue
			}
			c := sampleBilinearRGBA(src, sx, sy)
			dst.Pix[di] = c.R
			dst.Pix[di+1] = c.G
			dst.Pix[di+2] = c.B
			dst.Pix[di+3] = c.A
		}
	}
	return dst, nil
}

func dist(a, b Point) float64 {
	dx, dy := a.X-b.X, a.Y-b.Y
	return math.Hypot(dx, dy)
}
