//go:build windows

package main

// 零依赖 xlsx 导出：用 archive/zip 直接写 OOXML，避免为导表引入大体积依赖。
// 表头加粗冻结、失败行浅红底、状态列加自动筛选。
import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type xlsxCell struct {
	Text   string
	Number int64
	IsNum  bool
	Style  int
}

func (a *App) exportXLSX(domain string) (string, int, error) {
	a.mu.Lock()
	raw := a.cases
	rawRes := make(map[string]caseResult, len(a.results))
	for k, v := range a.results {
		rawRes[k] = *v
	}
	rulesDir := a.rulesDir
	a.mu.Unlock()

	base, _, user, _, _ := a.store.view()

	// 只导出已完成的结果；若一条都没跑过，则导出全部用例（状态为待运行）。
	anyDone := false
	for _, c := range raw {
		if r, ok := rawRes[c.ID]; ok && r.Status != "" && r.Status != "idle" {
			anyDone = true
			break
		}
	}

	rows := make([][]xlsxCell, 0, len(raw))
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, c := range raw {
		if domain != "" && domain != "all" && c.Domain != domain {
			continue
		}
		r, ok := rawRes[c.ID]
		if anyDone && (!ok || r.Status == "idle") {
			continue
		}
		status := "待运行"
		ms := int64(0)
		msg := ""
		if ok {
			status = statusCN(r.Status)
			ms = r.Ms
			msg = r.Msg
		}
		style := 2
		if status == "失败" {
			style = 3
		}
		rows = append(rows, []xlsxCell{
			{Text: c.ID, Style: style},
			{Text: c.Name, Style: style},
			{Text: c.Domain, Style: style},
			{Text: orDefault(c.Kind, "API"), Style: style},
			{Text: c.Level, Style: style},
			{Text: status, Style: style},
			{Number: ms, IsNum: true, Style: style},
			{Text: msg, Style: style},
			{Text: now, Style: style},
			{Text: base + " · " + user, Style: style},
		})
	}

	if len(rows) == 0 {
		return "", 0, fmt.Errorf("没有可导出的结果")
	}

	header := []string{"编号", "用例", "测试域", "通道", "级别", "状态", "耗时(ms)", "信息", "执行时间", "被测环境"}
	buf, err := buildXLSX("测试结果", header, rows, []float64{10, 34, 12, 8, 7, 9, 11, 52, 20, 30})
	if err != nil {
		return "", 0, err
	}

	dir := filepath.Join(filepath.Dir(rulesDir), "reports")
	if rulesDir == "" {
		if exe, e := os.Executable(); e == nil {
			dir = filepath.Join(filepath.Dir(exe), "reports")
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, fmt.Errorf("报告目录不可写：%w", err)
	}
	name := "UniTest-结果-" + time.Now().Format("20060102-150405") + ".xlsx"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return "", 0, fmt.Errorf("写入文件失败：%w", err)
	}
	return path, len(rows), nil
}

func statusCN(s string) string {
	switch s {
	case "pass":
		return "通过"
	case "fail":
		return "失败"
	case "skip":
		return "跳过"
	}
	return "待运行"
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func xmlEsc(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	// 去掉 XML 非法控制字符
	clean := make([]rune, 0, len(s))
	for _, c := range s {
		if c == 0x9 || c == 0xA || c == 0xD || (c >= 0x20 && c != 0x7F) {
			clean = append(clean, c)
		}
	}
	return r.Replace(string(clean))
}

func colName(i int) string {
	name := ""
	for i >= 0 {
		name = string(rune('A'+i%26)) + name
		i = i/26 - 1
	}
	return name
}

func buildXLSX(sheetName string, header []string, rows [][]xlsxCell, widths []float64) (*bytes.Buffer, error) {
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	totalRows := len(rows) + 1
	lastCol := colName(len(header) - 1)
	sheet.WriteString(fmt.Sprintf(`<dimension ref="A1:%s%d"/>`, lastCol, totalRows))
	sheet.WriteString(`<sheetViews><sheetView tabSelected="1" workbookViewId="0">`)
	sheet.WriteString(`<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>`)
	sheet.WriteString(`</sheetView></sheetViews>`)
	sheet.WriteString(`<sheetFormatPr defaultRowHeight="16"/>`)

	sheet.WriteString(`<cols>`)
	for i, w := range widths {
		sheet.WriteString(fmt.Sprintf(`<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, w))
	}
	sheet.WriteString(`</cols><sheetData>`)

	// 表头
	sheet.WriteString(`<row r="1" ht="22" customHeight="1">`)
	for i, h := range header {
		sheet.WriteString(fmt.Sprintf(`<c r="%s1" s="1" t="inlineStr"><is><t>%s</t></is></c>`, colName(i), xmlEsc(h)))
	}
	sheet.WriteString(`</row>`)

	for ri, row := range rows {
		r := ri + 2
		sheet.WriteString(fmt.Sprintf(`<row r="%d">`, r))
		for ci, cell := range row {
			ref := fmt.Sprintf("%s%d", colName(ci), r)
			if cell.IsNum {
				sheet.WriteString(fmt.Sprintf(`<c r="%s" s="%d"><v>%d</v></c>`, ref, cell.Style, cell.Number))
			} else if cell.Text == "" {
				sheet.WriteString(fmt.Sprintf(`<c r="%s" s="%d"/>`, ref, cell.Style))
			} else {
				sheet.WriteString(fmt.Sprintf(`<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`,
					ref, cell.Style, xmlEsc(cell.Text)))
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData>`)
	sheet.WriteString(fmt.Sprintf(`<autoFilter ref="A1:%s1"/>`, lastCol))
	sheet.WriteString(`</worksheet>`)

	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<fonts count="3">
<font><sz val="11"/><name val="Microsoft YaHei"/></font>
<font><b/><sz val="11"/><color rgb="FF1C2532"/><name val="Microsoft YaHei"/></font>
<font><sz val="11"/><color rgb="FF9A3412"/><name val="Microsoft YaHei"/></font>
</fonts>
<fills count="4">
<fill><patternFill patternType="none"/></fill>
<fill><patternFill patternType="gray125"/></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFF2F4F7"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFFDF0F0"/><bgColor indexed="64"/></patternFill></fill>
</fills>
<borders count="2">
<border><left/><right/><top/><bottom/><diagonal/></border>
<border><left style="thin"><color rgb="FFE4E8EE"/></left><right style="thin"><color rgb="FFE4E8EE"/></right><top style="thin"><color rgb="FFE4E8EE"/></top><bottom style="thin"><color rgb="FFE4E8EE"/></bottom><diagonal/></border>
</borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="4">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>
<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>
<xf numFmtId="0" fontId="2" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

	workbook := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="` + xmlEsc(sheetName) + `" sheetId="1" r:id="rId1"/></sheets>
</workbook>`

	wbRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

	rootRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`

	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	entries := []struct {
		name string
		data string
	}{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", rootRels},
		{"xl/workbook.xml", workbook},
		{"xl/_rels/workbook.xml.rels", wbRels},
		{"xl/styles.xml", styles},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	}
	for _, e := range entries {
		f, err := zw.Create(e.name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write([]byte(e.data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf, nil
}
