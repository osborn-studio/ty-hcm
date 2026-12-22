// 模板、数据行和修正文件逐一对照。
package perfile

import (
	"bytes"
	"strings"
	"testing"
)

// TestPERImportCheckTemplates 四类对象各自支持两种格式。
func TestPERImportCheckTemplates(t *testing.T) {
	for _, tab := range []string{"人员", "雇佣", "任职", "历史"} {
		for _, ext := range []string{"csv", "xlsx"} {
			data, err := Template(tab, ext)
			if err != nil {
				t.Fatal(tab, err)
			}
			sheets, err := Open(tab, ext, data)
			// 独立重新打开模板。
			if err != nil || len(sheets) != 1 || sheets[0].Name != tab || sheets[0].Rows[0][0] != "来源键" {
				t.Fatal(tab, ext, err)
			}
		}
	}
}

// TestPERImportCheckUpdates 空白、缺失、明确清除与零分开记录。
func TestPERImportCheckUpdates(t *testing.T) {
	p := Options{Mode: "UPDATE", Tab: "任职", Format: "csv", Mapping: map[string]string{"工号": "人员号"}}
	raw := []byte("来源键,来源版本,工号,FTE,终止日,清除字段\ns1,v1,0007,0,  ,\ns2,v2,0008,,,终止日")
	rows, err := p.Check(raw)
	if err != nil || len(rows) != 2 || len(rows[0].Issues)+len(rows[1].Issues) != 0 {
		t.Fatal(err, rows)
	}
	if rows[0].Values["人员号"] != "0007" || rows[0].Values["FTE"] != "0" || len(rows[0].Values) != 4 {
		// 零值与缺省列不合并。
		t.Fatal("缺项覆盖")
	}
	if rows[0].Clear != "" || rows[1].Clear != "终止日" {
		t.Fatal("清除未区分")
	}
	p.Mode = "CREATE"
	rows, err = p.Check(raw)
	if err != nil || len(rows[0].Issues) == 0 || len(rows[1].Issues) == 0 {
		t.Fatal("新增缺项放过")
	}
}

// TestPERImportCheckReport 报告应能独立回读，且不含源数据。
func TestPERImportCheckReport(t *testing.T) {
	p := Options{Mode: "CREATE", Tab: "人员", Format: "csv"}
	rows, err := p.Check([]byte("来源键,来源版本,人员号,姓名\nsecret,v1,3e7,绝密姓名"))
	if err != nil || len(rows) != 1 || len(rows[0].Issues) != 1 {
		t.Fatal(err, rows)
	}
	data, err := Report(rows)
	if err != nil {
		t.Fatal(err)
	}
	checkReport(t, data)
}

// checkReport 核对可见列和实际 XML。
func checkReport(t *testing.T, data []byte) {
	book, err := ReadWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	line := book[0].Rows[1]
	if len(line) != 6 || strings.Join(line[:4], "/") != "人员/2/3/TEXT_ID" || line[4] == "" || line[5] == "" {
		t.Fatal("定位不准确", line)
	}
	// 错误报告只能含定位信息。
	parts, _ := Unpack(data)
	if bytes.Contains(parts[required[4]], []byte("绝密")) || bytes.Contains(parts[required[4]], []byte("secret")) {
		t.Fatal("错误文件披露")
	}
}

// TestPERImportCheckFormula 公式引导和伪格式不能进入预检结果。
func TestPERImportCheckFormula(t *testing.T) {
	p := Options{Mode: "CREATE", Tab: "人员", Format: "csv"}
	for _, s := range []string{"=x", " +1", "-x", "@x", "\t=1", "\u200b=2"} {
		if _, err := p.Check([]byte("来源键,来源版本,人员号,姓名\ns,v,0007," + s)); err == nil {
			t.Fatal("公式放过", s)
		}
	}
	p.Format = "xlsx"
	if _, err := p.Check([]byte("姓名\nx")); err == nil {
		t.Fatal("伪类型")
	}
}
