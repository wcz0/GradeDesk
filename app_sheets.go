package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/vision"
)

const (
	// sheetMaxEdge 限制单页底图规范化后的最长边像素，避免超大扫描件占用过多内存与磁盘。
	sheetMaxEdge = 4000
	// sheetMaxSourceBytes 限制单张导入图片/PDF 的源文件大小。
	sheetMaxSourceBytes = 40 << 20
	// sheetMaxPDFBytes 限制交由前端 pdf.js 渲染的 PDF 源文件大小。
	sheetMaxPDFBytes = 80 << 20
	// sheetJPEGQuality 是规范化底图与旋转后重新编码的 JPEG 质量。
	sheetJPEGQuality = 88
)

// SheetKindBase、SheetKindTeacher、SheetKindSample 分别表示空白底图、教师参考卷与示范卡。
const (
	SheetKindBase    = "base"
	SheetKindTeacher = "teacher"
	SheetKindSample  = "sample"
)

// ── 第 1 步：多页试卷底图 / 教师卷导入与整理 ──

// PickSheetFiles 打开系统原生文件选择对话框，一次选择多张图片或 PDF 试卷文件。
func (a *App) PickSheetFiles() ([]string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return nil, errors.New("窗口尚未就绪，暂时无法打开文件选择对话框。")
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: "选择试卷底图 / 教师参考卷 / 示范卡（可多选图片或 PDF）",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "试卷文件 (*.pdf;*.jpg;*.jpeg;*.png)", Pattern: "*.pdf;*.jpg;*.jpeg;*.png"},
			{DisplayName: "PDF 文档 (*.pdf)", Pattern: "*.pdf"},
			{DisplayName: "图片 (*.jpg;*.jpeg;*.png)", Pattern: "*.jpg;*.jpeg;*.png"},
		},
	})
	if err != nil {
		return nil, err
	}
	if paths == nil {
		return []string{}, nil
	}
	return paths, nil
}

// ImportSheetFiles 将本机图片试卷底图复制/规整到应用数据目录，并追加到第 1 步页面列表。
// 原生矢量 PDF 不在此处理：由前端 pdf.js 逐页渲染后通过 SaveSheetPageImage 回传（保持零外部 DLL）。
// 若部分文件导入失败，已成功的页面仍会保存，并同时返回聚合错误提示。
func (a *App) ImportSheetFiles(paths []string, kind string) (store.WorkspaceState, error) {
	kind = normalizeSheetKind(kind)
	if len(paths) == 0 {
		return store.WorkspaceState{}, errors.New("未选择任何文件。")
	}
	ws := a.state.LoadWorkspace()
	added := 0
	var failures []string
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		name := filepath.Base(p)
		if strings.EqualFold(filepath.Ext(p), ".pdf") {
			failures = append(failures, fmt.Sprintf("%s 是 PDF 文件，请通过「导入 PDF（pdf.js 渲染）」流程处理", name))
			continue
		}
		data, err := readSheetSourceFile(p)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s：%s", name, err.Error()))
			continue
		}
		page, err := a.storeSheetImage(data, name, kind)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s：%s", name, err.Error()))
			continue
		}
		ws.Sheets = append(ws.Sheets, page)
		added++
	}
	if added > 0 {
		ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
		if err := a.saveWorkspace(ws); err != nil {
			return store.WorkspaceState{}, err
		}
	}
	if len(failures) > 0 {
		return ws, errors.New(strings.Join(failures, "；"))
	}
	return ws, nil
}

// ReadLocalPDFBase64 读取用户选中的本机 PDF 文件并返回 Base64 内容，供前端 pdf.js 渲染为页面图片。
func (a *App) ReadLocalPDFBase64(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("PDF 路径为空。")
	}
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return "", errors.New("仅支持读取 PDF 文件。")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("无法读取 PDF 文件：%w", err)
	}
	if info.Size() > sheetMaxPDFBytes {
		return "", fmt.Errorf("PDF 文件过大（%.1f MB），请拆分后再导入。", float64(info.Size())/(1<<20))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("无法读取 PDF 文件：%w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// SaveSheetPageImage 接收前端 pdf.js 渲染出的单页 PNG/JPEG Data URL，规范化后保存为该作业的一页底图。
func (a *App) SaveSheetPageImage(dataURL, name, kind string) (store.WorkspaceState, error) {
	kind = normalizeSheetKind(kind)
	data, err := decodeSheetDataURL(dataURL)
	if err != nil {
		return store.WorkspaceState{}, err
	}
	ws := a.state.LoadWorkspace()
	page, err := a.storeSheetImage(data, strings.TrimSpace(name), kind)
	if err != nil {
		return store.WorkspaceState{}, err
	}
	ws.Sheets = append(ws.Sheets, page)
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// GetSheetPagePreview 返回指定底图页面的缩略图 JPEG Data URL（最长边不超过 maxEdge 像素）。
func (a *App) GetSheetPagePreview(id string, maxEdge int) (string, error) {
	ws := a.state.LoadWorkspace()
	page, ok := findSheetPage(ws.Sheets, id)
	if !ok {
		return "", errors.New("未找到对应的底图页面。")
	}
	raw, err := os.ReadFile(page.Path)
	if err != nil {
		return "", fmt.Errorf("无法读取底图页面文件：%w", err)
	}
	return previewImageDataURL(raw, maxEdge)
}

// previewImageDataURL 将已解码的底图/试卷页面字节缩放为最长边不超过 maxEdge 的 JPEG Data URL。
func previewImageDataURL(raw []byte, maxEdge int) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", errors.New("页面文件已损坏或格式不受支持。")
	}
	if maxEdge <= 0 {
		maxEdge = 320
	}
	if maxEdge < 64 {
		maxEdge = 64
	}
	if maxEdge > 2048 {
		maxEdge = 2048
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := w
	if h > longest {
		longest = h
	}
	if longest > maxEdge {
		scale := float64(maxEdge) / float64(longest)
		dstW, dstH := maxInt(1, int(float64(w)*scale+0.5)), maxInt(1, int(float64(h)*scale+0.5))
		img = vision.ResizeBilinear(vision.ToRGBA(img), dstW, dstH)
	}
	var out bytes.Buffer
	if err := jpegEncode(&out, img, 80); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

// RotateSheetPage 将指定底图页面顺时针旋转 90° 的整数倍并回写规范化文件。
func (a *App) RotateSheetPage(id string, quarterTurns int) (store.WorkspaceState, error) {
	ws := a.state.LoadWorkspace()
	idx := -1
	for i := range ws.Sheets {
		if ws.Sheets[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return store.WorkspaceState{}, errors.New("未找到对应的底图页面。")
	}
	delta := ((quarterTurns % 4) + 4) % 4
	if delta == 0 {
		return ws, nil
	}
	page := &ws.Sheets[idx]
	raw, err := os.ReadFile(page.Path)
	if err != nil {
		return store.WorkspaceState{}, fmt.Errorf("无法读取底图页面文件：%w", err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return store.WorkspaceState{}, errors.New("底图页面文件已损坏或格式不受支持。")
	}
	rotated := vision.Rotate90CW(img, delta)
	var out bytes.Buffer
	if err := jpegEncode(&out, rotated, sheetJPEGQuality); err != nil {
		return store.WorkspaceState{}, err
	}
	if err := writeSheetFile(page.Path, out.Bytes()); err != nil {
		return store.WorkspaceState{}, err
	}
	page.Rotation = (page.Rotation + delta*90) % 360
	page.Width = rotated.Bounds().Dx()
	page.Height = rotated.Bounds().Dy()
	page.Bytes = int64(out.Len())
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// DeleteSheetPage 从第 1 步页面列表中移除指定页面，并删除应用数据目录内的规范化文件。
func (a *App) DeleteSheetPage(id string) (store.WorkspaceState, error) {
	ws := a.state.LoadWorkspace()
	idx := -1
	for i := range ws.Sheets {
		if ws.Sheets[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return store.WorkspaceState{}, errors.New("未找到对应的底图页面。")
	}
	target := ws.Sheets[idx]
	ws.Sheets = append(ws.Sheets[:idx], ws.Sheets[idx+1:]...)
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	if a.isOwnedSheetFile(target.Path) {
		_ = os.Remove(target.Path)
	}
	return ws, nil
}

// ReorderSheetPages 按给定页面 ID 顺序重排第 1 步页面列表，未列出的页面保持原顺序追加在后。
func (a *App) ReorderSheetPages(ids []string) (store.WorkspaceState, error) {
	if len(ids) == 0 {
		return store.WorkspaceState{}, errors.New("缺少页面顺序。")
	}
	ws := a.state.LoadWorkspace()
	if len(ws.Sheets) == 0 {
		return ws, nil
	}
	byID := make(map[string]store.SheetState, len(ws.Sheets))
	for _, p := range ws.Sheets {
		byID[p.ID] = p
	}
	ordered := make([]store.SheetState, 0, len(ws.Sheets))
	seen := make(map[string]bool, len(ws.Sheets))
	for _, id := range ids {
		if p, ok := byID[id]; ok && !seen[id] {
			ordered = append(ordered, p)
			seen[id] = true
		}
	}
	for _, p := range ws.Sheets {
		if !seen[p.ID] {
			ordered = append(ordered, p)
		}
	}
	ws.Sheets = ordered
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// ── 内部辅助 ──

func jpegEncode(w io.Writer, img image.Image, quality int) error {
	return jpeg.Encode(w, img, &jpeg.Options{Quality: quality})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func normalizeSheetKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case SheetKindTeacher:
		return SheetKindTeacher
	case SheetKindSample:
		return SheetKindSample
	default:
		return SheetKindBase
	}
}

func findSheetPage(sheets []store.SheetState, id string) (store.SheetState, bool) {
	for _, p := range sheets {
		if p.ID == id {
			return p, true
		}
	}
	return store.SheetState{}, false
}

func readSheetSourceFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取文件：%w", err)
	}
	if info.IsDir() {
		return nil, errors.New("不支持导入文件夹")
	}
	if info.Size() > sheetMaxSourceBytes {
		return nil, fmt.Errorf("文件过大（%.1f MB），请压缩后再导入", float64(info.Size())/(1<<20))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取文件：%w", err)
	}
	return raw, nil
}

// storeSheetImage 将已解码的图片字节规范化（限制最长边、统一为 JPEG）并写入数据目录。
func (a *App) storeSheetImage(data []byte, name, kind string) (store.SheetState, error) {
	if len(data) > sheetMaxSourceBytes {
		return store.SheetState{}, fmt.Errorf("图片过大（%.1f MB），请压缩后再导入", float64(len(data))/(1<<20))
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return store.SheetState{}, errors.New("不支持的图像格式，请使用 JPEG 或 PNG")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return store.SheetState{}, errors.New("图片尺寸无效")
	}
	longest := w
	if h > longest {
		longest = h
	}
	if longest > sheetMaxEdge {
		scale := float64(sheetMaxEdge) / float64(longest)
		dstW, dstH := maxInt(1, int(float64(w)*scale+0.5)), maxInt(1, int(float64(h)*scale+0.5))
		img = vision.ResizeBilinear(vision.ToRGBA(img), dstW, dstH)
		w, h = dstW, dstH
	}
	var out bytes.Buffer
	if err := jpegEncode(&out, img, sheetJPEGQuality); err != nil {
		return store.SheetState{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = "未命名页面"
	}
	if len(name) > 120 {
		name = name[:120]
	}
	id := uuid.NewString()
	page := store.SheetState{
		ID:       id,
		Name:     name,
		Kind:     kind,
		Path:     filepath.Join(a.dataDir, "sheets", id+".jpg"),
		Rotation: 0,
		Width:    w,
		Height:   h,
		Bytes:    int64(out.Len()),
	}
	if err := writeSheetFile(page.Path, out.Bytes()); err != nil {
		return store.SheetState{}, err
	}
	return page, nil
}

func writeSheetFile(path string, data []byte) error {
	if err := store.AtomicWriteFile(path, data); err != nil {
		return fmt.Errorf("无法保存底图页面：%w", err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// isOwnedSheetFile 判断路径是否位于应用数据目录的 sheets 子目录内，避免误删用户原始文件。
func (a *App) isOwnedSheetFile(path string) bool {
	sheetsDir := filepath.Clean(filepath.Join(a.dataDir, "sheets"))
	return filepath.Clean(filepath.Dir(path)) == sheetsDir
}

// decodeSheetDataURL 解析前端 pdf.js 回传的 image/png 或 image/jpeg Data URL。
func decodeSheetDataURL(dataURL string) ([]byte, error) {
	raw := strings.TrimSpace(dataURL)
	if !strings.HasPrefix(raw, "data:image/") {
		return nil, errors.New("仅支持 PNG 或 JPEG 图像数据。")
	}
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return nil, errors.New("图像数据格式无效。")
	}
	header := raw[:comma]
	if !strings.HasSuffix(header, ";base64") {
		return nil, errors.New("图像数据必须为 Base64 编码。")
	}
	if !strings.Contains(header, "image/png") && !strings.Contains(header, "image/jpeg") {
		return nil, errors.New("仅支持 PNG 或 JPEG 图像数据。")
	}
	payload := raw[comma+1:]
	if base64.StdEncoding.DecodedLen(len(payload)) > sheetMaxSourceBytes+3 {
		return nil, errors.New("单页图像过大，请降低 PDF 渲染分辨率。")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, errors.New("图像数据 Base64 解码失败。")
	}
	if len(data) > sheetMaxSourceBytes {
		return nil, errors.New("单页图像过大，请降低 PDF 渲染分辨率。")
	}
	return data, nil
}
