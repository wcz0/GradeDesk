package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// SubsetFont 描述按文档实际使用字符子集化后的 TrueType（glyf）字体数据与 PDF 映射表。
type SubsetFont struct {
	FontName   string
	TTF        []byte
	UnitsPerEM uint16
	Ascent     int
	Descent    int
	CapHeight  int
	BBox       [4]int
	RuneToGID  map[rune]uint16
	GIDToRune  map[uint16]rune
	Widths1000 []int // 按新 GID 顺序排列的 PDF 1000-unit 字宽
}

type sfntTable struct {
	tag    string
	offset uint32
	length uint32
}

// LoadSystemCJKFont 探测当前操作系统内置的 TrueType/TTC 中文字体（仅返回 glyf 轮廓字体）。
// 用于按需子集化嵌入 PDF，不在仓库或产物中捆绑大体积字体文件。
func LoadSystemCJKFont() ([]byte, string, error) {
	var candidates []struct {
		path string
		name string
	}
	switch runtime.GOOS {
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		fonts := filepath.Join(windir, "Fonts")
		candidates = append(candidates,
			struct{ path, name string }{filepath.Join(fonts, "simhei.ttf"), "SimHei"},
			struct{ path, name string }{filepath.Join(fonts, "simsun.ttc"), "SimSun"},
			struct{ path, name string }{filepath.Join(fonts, "msyh.ttc"), "MicrosoftYaHei"},
		)
	case "darwin":
		candidates = append(candidates,
			struct{ path, name string }{"/System/Library/Fonts/STHeiti Light.ttc", "STHeitiLight"},
			struct{ path, name string }{"/System/Library/Fonts/PingFang.ttc", "PingFangSC"},
			struct{ path, name string }{"/Library/Fonts/Arial Unicode.ttf", "ArialUnicodeMS"},
		)
	default:
		candidates = append(candidates,
			struct{ path, name string }{"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc", "WenQuanYiZenHei"},
			struct{ path, name string }{"/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf", "DroidSansFallback"},
			struct{ path, name string }{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "NotoSansCJK"},
		)
	}
	for _, c := range candidates {
		data, err := os.ReadFile(c.path)
		if err != nil || len(data) < 64 {
			continue
		}
		if _, err := parseSFNTDirectory(data); err == nil {
			return data, c.name, nil
		}
	}
	return nil, "", errors.New("未找到可用的系统 TrueType 中文字体")
}

// SubsetTrueType 将 TrueType（.ttf）或 TrueType Collection（.ttc 第 0 个子字体）
// 按传入 runes 子集化为仅包含目标字形（含复合字形依赖）的紧凑 TTF。
func SubsetTrueType(fontBytes []byte, fontName string, runes []rune) (*SubsetFont, error) {
	tables, err := parseSFNTDirectory(fontBytes)
	if err != nil {
		return nil, err
	}
	needTable := func(tag string) ([]byte, error) {
		t, ok := tables[tag]
		if !ok {
			return nil, fmt.Errorf("字体缺少必需表 %s", tag)
		}
		end := uint64(t.offset) + uint64(t.length)
		if end > uint64(len(fontBytes)) {
			return nil, fmt.Errorf("字体表 %s 越界", tag)
		}
		return fontBytes[t.offset:end], nil
	}

	head, err := needTable("head")
	if err != nil || len(head) < 54 {
		return nil, errors.New("head 表无效")
	}
	hhea, err := needTable("hhea")
	if err != nil || len(hhea) < 36 {
		return nil, errors.New("hhea 表无效")
	}
	maxp, err := needTable("maxp")
	if err != nil || len(maxp) < 6 {
		return nil, errors.New("maxp 表无效")
	}
	hmtx, err := needTable("hmtx")
	if err != nil {
		return nil, err
	}
	loca, err := needTable("loca")
	if err != nil {
		return nil, err
	}
	glyf, err := needTable("glyf")
	if err != nil {
		return nil, err
	}
	cmap, err := needTable("cmap")
	if err != nil {
		return nil, err
	}

	unitsPerEM := beU16(head, 18)
	if unitsPerEM == 0 {
		return nil, errors.New("unitsPerEM 为 0")
	}
	bbox := [4]int{
		int(beI16(head, 36)),
		int(beI16(head, 38)),
		int(beI16(head, 40)),
		int(beI16(head, 42)),
	}
	indexToLocFormat := beI16(head, 50)
	ascent := int(beI16(hhea, 4))
	descent := int(beI16(hhea, 6))
	numHMetrics := int(beU16(hhea, 34))
	numGlyphs := int(beU16(maxp, 4))
	if numGlyphs <= 0 || numHMetrics <= 0 {
		return nil, errors.New("字体字形数量无效")
	}

	capHeight := ascent
	if os2, err := needTable("OS/2"); err == nil && len(os2) >= 90 {
		if ch := int(beI16(os2, 88)); ch > 0 {
			capHeight = ch
		}
	}

	glyphOffsets, err := parseLoca(loca, numGlyphs, indexToLocFormat)
	if err != nil {
		return nil, err
	}

	runeMap, err := parseCmapUnicode(cmap)
	if err != nil {
		return nil, err
	}

	// 收集唯一字符并映射为旧 GID（恒保留 0 = .notdef）。
	uniq := make(map[rune]struct{}, len(runes))
	for _, r := range runes {
		uniq[r] = struct{}{}
	}
	sortedRunes := make([]rune, 0, len(uniq))
	for r := range uniq {
		sortedRunes = append(sortedRunes, r)
	}
	sort.Slice(sortedRunes, func(i, j int) bool { return sortedRunes[i] < sortedRunes[j] })

	oldToNew := map[uint16]uint16{0: 0}
	newToOld := []uint16{0}
	addOldGID := func(gid uint16) uint16 {
		if int(gid) >= numGlyphs {
			return 0
		}
		if nid, ok := oldToNew[gid]; ok {
			return nid
		}
		nid := uint16(len(newToOld))
		oldToNew[gid] = nid
		newToOld = append(newToOld, gid)
		return nid
	}

	runeToGID := make(map[rune]uint16, len(sortedRunes))
	gidToRune := make(map[uint16]rune, len(sortedRunes))
	for _, r := range sortedRunes {
		oldGID, ok := runeMap[r]
		if !ok || oldGID == 0 || int(oldGID) >= numGlyphs {
			continue
		}
		newGID := addOldGID(oldGID)
		runeToGID[r] = newGID
		if _, exists := gidToRune[newGID]; !exists {
			gidToRune[newGID] = r
		}
	}

	// 广度遍历补齐复合字形引用的子字形。
	for i := 0; i < len(newToOld); i++ {
		oldGID := newToOld[i]
		gStart := glyphOffsets[oldGID]
		gEnd := glyphOffsets[oldGID+1]
		if gEnd <= gStart || int(gEnd) > len(glyf) || gEnd-gStart < 10 {
			continue
		}
		gData := glyf[gStart:gEnd]
		if beI16(gData, 0) >= 0 {
			continue
		}
		for _, compGID := range compositeGlyphComponents(gData) {
			addOldGID(compGID)
		}
	}

	// 重建 glyf 与 loca（统一采用 format 1：32 位长偏移，避免超出 128KB 限制）。
	var newGlyf bytes.Buffer
	newLoca := make([]byte, (len(newToOld)+1)*4)
	for newGID, oldGID := range newToOld {
		binary.BigEndian.PutUint32(newLoca[newGID*4:], uint32(newGlyf.Len()))
		gStart := glyphOffsets[oldGID]
		gEnd := glyphOffsets[oldGID+1]
		if gEnd <= gStart || int(gEnd) > len(glyf) {
			continue
		}
		copied := make([]byte, gEnd-gStart)
		copy(copied, glyf[gStart:gEnd])
		if len(copied) >= 10 && beI16(copied, 0) < 0 {
			remapCompositeGlyph(copied, oldToNew)
		}
		newGlyf.Write(copied)
		for newGlyf.Len()%4 != 0 {
			newGlyf.WriteByte(0)
		}
	}
	binary.BigEndian.PutUint32(newLoca[len(newToOld)*4:], uint32(newGlyf.Len()))

	// 重建 hmtx 与 PDF 1000-unit 字宽表。
	newHmtx := make([]byte, len(newToOld)*4)
	widths1000 := make([]int, len(newToOld))
	lastAdvance := uint16(unitsPerEM)
	if len(hmtx) >= numHMetrics*4 {
		lastAdvance = beU16(hmtx, (numHMetrics-1)*4)
	}
	for newGID, oldGID := range newToOld {
		var adv uint16 = lastAdvance
		var lsb int16
		if int(oldGID) < numHMetrics && len(hmtx) >= (int(oldGID)+1)*4 {
			adv = beU16(hmtx, int(oldGID)*4)
			lsb = beI16(hmtx, int(oldGID)*4+2)
		} else {
			lsbOff := numHMetrics*4 + (int(oldGID)-numHMetrics)*2
			if lsbOff >= 0 && lsbOff+2 <= len(hmtx) {
				lsb = beI16(hmtx, lsbOff)
			}
		}
		binary.BigEndian.PutUint16(newHmtx[newGID*4:], adv)
		binary.BigEndian.PutUint16(newHmtx[newGID*4+2:], uint16(lsb))
		widths1000[newGID] = int(uint32(adv) * 1000 / uint32(unitsPerEM))
	}

	// 重建 head、hhea、maxp。
	newHead := make([]byte, 54)
	copy(newHead, head[:54])
	binary.BigEndian.PutUint32(newHead[8:], 0)  // checkSumAdjustment 稍后回填
	binary.BigEndian.PutUint16(newHead[50:], 1) // indexToLocFormat = 1 (long)

	newHhea := make([]byte, 36)
	copy(newHhea, hhea[:36])
	binary.BigEndian.PutUint16(newHhea[34:], uint16(len(newToOld)))

	newMaxp := make([]byte, 32)
	binary.BigEndian.PutUint32(newMaxp[0:], 0x00010000)
	binary.BigEndian.PutUint16(newMaxp[4:], uint16(len(newToOld)))
	if len(maxp) >= 32 {
		copy(newMaxp[6:], maxp[6:32])
	}

	outTables := []struct {
		tag  string
		data []byte
	}{
		{"glyf", newGlyf.Bytes()},
		{"head", newHead},
		{"hhea", newHhea},
		{"hmtx", newHmtx},
		{"loca", newLoca},
		{"maxp", newMaxp},
	}
	ttf, err := assembleSFNT(outTables)
	if err != nil {
		return nil, err
	}

	cleanName := sanitizePDFFontName(fontName)
	return &SubsetFont{
		FontName:   cleanName,
		TTF:        ttf,
		UnitsPerEM: unitsPerEM,
		Ascent:     ascent * 1000 / int(unitsPerEM),
		Descent:    descent * 1000 / int(unitsPerEM),
		CapHeight:  capHeight * 1000 / int(unitsPerEM),
		BBox: [4]int{
			bbox[0] * 1000 / int(unitsPerEM),
			bbox[1] * 1000 / int(unitsPerEM),
			bbox[2] * 1000 / int(unitsPerEM),
			bbox[3] * 1000 / int(unitsPerEM),
		},
		RuneToGID:  runeToGID,
		GIDToRune:  gidToRune,
		Widths1000: widths1000,
	}, nil
}

// EncodeToUnicodeCMap 生成 PDF /ToUnicode CMap，确保嵌入子集字体可正常复制与检索中文。
func (sf *SubsetFont) EncodeToUnicodeCMap() []byte {
	gids := make([]uint16, 0, len(sf.GIDToRune))
	for gid := range sf.GIDToRune {
		gids = append(gids, gid)
	}
	sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })

	var b strings.Builder
	b.WriteString("/CIDInit /ProcSet findresource begin\n")
	b.WriteString("12 dict begin\n")
	b.WriteString("begincmap\n")
	b.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	b.WriteString("/CMapName /Adobe-Identity-UCS def\n")
	b.WriteString("/CMapType 2 def\n")
	b.WriteString("1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for i := 0; i < len(gids); i += 100 {
		end := minInt(i+100, len(gids))
		fmt.Fprintf(&b, "%d beginbfchar\n", end-i)
		for _, gid := range gids[i:end] {
			r := sf.GIDToRune[gid]
			fmt.Fprintf(&b, "<%04X> <%s>\n", gid, encodeUTF16BEHex(string(r)))
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return []byte(b.String())
}

// FormatWidths 生成 PDF CIDFont /W 宽度数组字符串。
func (sf *SubsetFont) FormatWidths() string {
	var b strings.Builder
	b.WriteString("[0 [")
	for i, w := range sf.Widths1000 {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d", w)
	}
	b.WriteString("]]")
	return b.String()
}

// EncodeRunesToGIDHex 将文本编码为子集化后的 4 位大写十六进制 GID 串。
func (sf *SubsetFont) EncodeRunesToGIDHex(text string) string {
	var b strings.Builder
	for _, r := range text {
		gid := sf.RuneToGID[r]
		fmt.Fprintf(&b, "%04X", gid)
	}
	return b.String()
}

func parseSFNTDirectory(data []byte) (map[string]sfntTable, error) {
	if len(data) < 12 {
		return nil, errors.New("字体文件过短")
	}
	dirOff := uint32(0)
	if string(data[:4]) == "ttcf" {
		if len(data) < 16 {
			return nil, errors.New("TTC 头过短")
		}
		numFonts := binary.BigEndian.Uint32(data[8:12])
		if numFonts == 0 {
			return nil, errors.New("TTC 未包含字体")
		}
		dirOff = binary.BigEndian.Uint32(data[12:16])
	}
	if uint64(dirOff)+12 > uint64(len(data)) {
		return nil, errors.New("SFNT 目录偏移越界")
	}
	sfntVer := binary.BigEndian.Uint32(data[dirOff : dirOff+4])
	if sfntVer != 0x00010000 && string(data[dirOff:dirOff+4]) != "true" {
		return nil, errors.New("仅支持 TrueType glyf 轮廓字体（暂不支持 CFF/OTF）")
	}
	numTables := int(binary.BigEndian.Uint16(data[dirOff+4 : dirOff+6]))
	tables := make(map[string]sfntTable, numTables)
	pos := uint64(dirOff) + 12
	for i := 0; i < numTables; i++ {
		if pos+16 > uint64(len(data)) {
			return nil, errors.New("SFNT 表记录越界")
		}
		rec := data[pos : pos+16]
		tag := string(rec[:4])
		tables[tag] = sfntTable{
			tag:    tag,
			offset: binary.BigEndian.Uint32(rec[8:12]),
			length: binary.BigEndian.Uint32(rec[12:16]),
		}
		pos += 16
	}
	if _, ok := tables["glyf"]; !ok {
		return nil, errors.New("字体不包含 glyf 表")
	}
	return tables, nil
}

func parseLoca(loca []byte, numGlyphs int, format int16) ([]uint32, error) {
	offsets := make([]uint32, numGlyphs+1)
	if format == 0 {
		if len(loca) < (numGlyphs+1)*2 {
			return nil, errors.New("loca(short) 表过短")
		}
		for i := 0; i <= numGlyphs; i++ {
			offsets[i] = uint32(beU16(loca, i*2)) * 2
		}
		return offsets, nil
	}
	if len(loca) < (numGlyphs+1)*4 {
		return nil, errors.New("loca(long) 表过短")
	}
	for i := 0; i <= numGlyphs; i++ {
		offsets[i] = binary.BigEndian.Uint32(loca[i*4 : i*4+4])
	}
	return offsets, nil
}

func parseCmapUnicode(cmap []byte) (map[rune]uint16, error) {
	if len(cmap) < 4 {
		return nil, errors.New("cmap 表过短")
	}
	numSubtables := int(beU16(cmap, 2))
	out := make(map[rune]uint16)
	var fmt4Off, fmt12Off uint32
	for i := 0; i < numSubtables; i++ {
		off := 4 + i*8
		if off+8 > len(cmap) {
			break
		}
		platformID := beU16(cmap, off)
		encodingID := beU16(cmap, off+2)
		subOff := binary.BigEndian.Uint32(cmap[off+4 : off+8])
		if int(subOff)+2 > len(cmap) {
			continue
		}
		isUnicode := platformID == 0 || (platformID == 3 && (encodingID == 1 || encodingID == 10))
		if !isUnicode {
			continue
		}
		f := beU16(cmap, int(subOff))
		if f == 12 && fmt12Off == 0 {
			fmt12Off = subOff
		} else if f == 4 && fmt4Off == 0 {
			fmt4Off = subOff
		}
	}
	if fmt12Off > 0 {
		parseCmapFormat12(cmap[fmt12Off:], out)
	}
	if fmt4Off > 0 {
		parseCmapFormat4(cmap[fmt4Off:], out)
	}
	if len(out) == 0 {
		return nil, errors.New("未找到 Unicode cmap 子表")
	}
	return out, nil
}

func parseCmapFormat4(sub []byte, out map[rune]uint16) {
	if len(sub) < 16 {
		return
	}
	segCount := int(beU16(sub, 6)) / 2
	endCountOff := 14
	startCountOff := endCountOff + segCount*2 + 2
	idDeltaOff := startCountOff + segCount*2
	idRangeOff := idDeltaOff + segCount*2
	if idRangeOff+segCount*2 > len(sub) {
		return
	}
	for i := 0; i < segCount; i++ {
		endCode := int(beU16(sub, endCountOff+i*2))
		startCode := int(beU16(sub, startCountOff+i*2))
		idDelta := int(beI16(sub, idDeltaOff+i*2))
		rangeOff := int(beU16(sub, idRangeOff+i*2))
		if startCode == 0xFFFF && endCode == 0xFFFF {
			break
		}
		for c := startCode; c <= endCode; c++ {
			var gid uint16
			if rangeOff == 0 {
				gid = uint16((c + idDelta) & 0xFFFF)
			} else {
				idxPos := idRangeOff + i*2 + rangeOff + (c-startCode)*2
				if idxPos+2 > len(sub) {
					continue
				}
				raw := int(beU16(sub, idxPos))
				if raw != 0 {
					gid = uint16((raw + idDelta) & 0xFFFF)
				}
			}
			if gid != 0 {
				if _, exists := out[rune(c)]; !exists {
					out[rune(c)] = gid
				}
			}
		}
	}
}

func parseCmapFormat12(sub []byte, out map[rune]uint16) {
	if len(sub) < 16 {
		return
	}
	numGroups := int(binary.BigEndian.Uint32(sub[12:16]))
	for i := 0; i < numGroups; i++ {
		off := 16 + i*12
		if off+12 > len(sub) {
			break
		}
		startCode := binary.BigEndian.Uint32(sub[off : off+4])
		endCode := binary.BigEndian.Uint32(sub[off+4 : off+8])
		startGID := binary.BigEndian.Uint32(sub[off+8 : off+12])
		for c := startCode; c <= endCode && c <= 0x10FFFF; c++ {
			gid := uint16(startGID + (c - startCode))
			if gid != 0 {
				out[rune(c)] = gid
			}
		}
	}
}

const (
	compArg1And2AreWords   = 0x0001
	compWeHaveAScale       = 0x0008
	compMoreComponents     = 0x0020
	compWeHaveAnXAndYScale = 0x0040
	compWeHaveATwoByTwo    = 0x0080
)

func compositeGlyphComponents(glyph []byte) []uint16 {
	var comps []uint16
	pos := 10
	for pos+4 <= len(glyph) {
		flags := beU16(glyph, pos)
		gid := beU16(glyph, pos+2)
		comps = append(comps, gid)
		pos += 4
		if flags&compArg1And2AreWords != 0 {
			pos += 4
		} else {
			pos += 2
		}
		if flags&compWeHaveAScale != 0 {
			pos += 2
		} else if flags&compWeHaveAnXAndYScale != 0 {
			pos += 4
		} else if flags&compWeHaveATwoByTwo != 0 {
			pos += 8
		}
		if flags&compMoreComponents == 0 {
			break
		}
	}
	return comps
}

func remapCompositeGlyph(glyph []byte, oldToNew map[uint16]uint16) {
	pos := 10
	for pos+4 <= len(glyph) {
		flags := beU16(glyph, pos)
		oldGID := beU16(glyph, pos+2)
		if newGID, ok := oldToNew[oldGID]; ok {
			binary.BigEndian.PutUint16(glyph[pos+2:], newGID)
		}
		pos += 4
		if flags&compArg1And2AreWords != 0 {
			pos += 4
		} else {
			pos += 2
		}
		if flags&compWeHaveAScale != 0 {
			pos += 2
		} else if flags&compWeHaveAnXAndYScale != 0 {
			pos += 4
		} else if flags&compWeHaveATwoByTwo != 0 {
			pos += 8
		}
		if flags&compMoreComponents == 0 {
			break
		}
	}
}

func assembleSFNT(tables []struct {
	tag  string
	data []byte
}) ([]byte, error) {
	n := uint16(len(tables))
	searchRange := uint16(16)
	entrySelector := uint16(0)
	for searchRange*2 <= n*16 {
		searchRange *= 2
		entrySelector++
	}
	rangeShift := n*16 - searchRange

	headerLen := 12 + int(n)*16
	var out bytes.Buffer
	out.Write(make([]byte, headerLen))

	type rec struct {
		tag      string
		checksum uint32
		offset   uint32
		length   uint32
	}
	recs := make([]rec, 0, n)
	headOff := -1
	for _, t := range tables {
		if len(t.tag) != 4 {
			return nil, fmt.Errorf("无效表名 %q", t.tag)
		}
		offset := uint32(out.Len())
		if t.tag == "head" {
			headOff = int(offset)
		}
		length := uint32(len(t.data))
		out.Write(t.data)
		for out.Len()%4 != 0 {
			out.WriteByte(0)
		}
		recs = append(recs, rec{
			tag:      t.tag,
			checksum: calcTableChecksum(out.Bytes()[offset : offset+length]),
			offset:   offset,
			length:   length,
		})
	}

	buf := out.Bytes()
	binary.BigEndian.PutUint32(buf[0:], 0x00010000)
	binary.BigEndian.PutUint16(buf[4:], n)
	binary.BigEndian.PutUint16(buf[6:], searchRange)
	binary.BigEndian.PutUint16(buf[8:], entrySelector)
	binary.BigEndian.PutUint16(buf[10:], rangeShift)
	for i, r := range recs {
		off := 12 + i*16
		copy(buf[off:off+4], r.tag)
		binary.BigEndian.PutUint32(buf[off+4:], r.checksum)
		binary.BigEndian.PutUint32(buf[off+8:], r.offset)
		binary.BigEndian.PutUint32(buf[off+12:], r.length)
	}
	if headOff >= 0 && headOff+12 <= len(buf) {
		adj := 0xB1B0AFBA - calcTableChecksum(buf)
		binary.BigEndian.PutUint32(buf[headOff+8:], adj)
	}
	return buf, nil
}

func calcTableChecksum(data []byte) uint32 {
	var sum uint32
	i := 0
	for ; i+4 <= len(data); i += 4 {
		sum += binary.BigEndian.Uint32(data[i : i+4])
	}
	if i < len(data) {
		var tail [4]byte
		copy(tail[:], data[i:])
		sum += binary.BigEndian.Uint32(tail[:])
	}
	return sum
}

func sanitizePDFFontName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "GradeDeskCJK"
	}
	return b.String()
}

func beU16(b []byte, off int) uint16 {
	return binary.BigEndian.Uint16(b[off : off+2])
}

func beI16(b []byte, off int) int16 {
	return int16(binary.BigEndian.Uint16(b[off : off+2]))
}
