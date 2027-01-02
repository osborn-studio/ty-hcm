// 新人模板与启用模板均用合成工作簿独立回读。
package perfile

import (
	"archive/zip"
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// 两类模板签认的列序由验收用例独立给出。
var hireColumns = []string{"入职登记号", "姓名", "登录账号", "公司", "门店", "岗位", "用工类型", "工资组", "工资金额", "入职日期", "试用期结束日期", "没有试用期", "是否占用编制", "不占用的原因"}
var openingColumns = []string{"姓名", "手机号", "证件类型", "证件号码", "原工号", "公司", "部门", "门店", "岗位", "用工类型", "工资组", "工资金额", "开户银行", "银行卡号", "入职日期", "员工状态", "试用期结束日期", "没有试用期", "是否占用编制", "不占用的原因"}

// TestPER0057Template 核实预发号按原序逐字写出，启用不产生登记。
func TestPER0057Template(t *testing.T) {
	hire := readTemplate(t, HireLayout, []string{"0007", "0008"})
	// 新人不得要求交手机、卡证或上级。
	if !slices.Equal(hire.Rows[0], hireColumns) || len(hire.Rows) != 3 || hire.Rows[1][0] != "0007" || hire.Rows[2][0] != "0008" {
		t.Fatal("新人列或登记号有误")
	}
	opening := readTemplate(t, OpeningLayout, nil)
	// 不允许把两种表互相冒用。
	if !slices.Equal(opening.Rows[0], openingColumns) || len(opening.Rows) != 1 || opening.Name == hire.Name {
		t.Fatal("启用表列或用途有误")
	}
}

// TestPER0057PolicyColumns 用独立列序验证用途、换列和未支持的校验版。
func TestPER0057PolicyColumns(t *testing.T) {
	if !HireLayout.MatchesTemplate("ENTRY", 1, hireColumns) || !OpeningLayout.MatchesTemplate("HISTORY", 1, openingColumns) {
		t.Fatal("签认列与实际表头不符")
	}
	// 列数相同也不能把银行和号码的顺序调换。
	other := slices.Clone(openingColumns)
	other[12], other[13] = other[13], other[12]
	if OpeningLayout.MatchesTemplate("HISTORY", 1, other) || HireLayout.MatchesTemplate("HISTORY", 1, hireColumns) ||
		HireLayout.MatchesTemplate("ENTRY", 2, hireColumns) || ImportLayout("").MatchesTemplate("ENTRY", 1, nil) {
		t.Fatal("误收未支持的模板")
	}
}

// readTemplate 只能生成单张、明确版本的工作表。
func readTemplate(t *testing.T, layout ImportLayout, ids []string) Sheet {
	t.Helper()
	raw, err := layout.Template(ids)
	if err != nil {
		t.Fatal(err)
	}
	// 工作簿必须可重新打开且包含原版本。
	sheets, err := ReadWorkbook(raw)
	if err != nil || len(sheets) != 1 || sheets[0].Name != string(layout) {
		t.Fatal("模板版本", err)
	}
	return sheets[0]
}

// TestPER0057Registration 拒绝未知版本、缺号、重复、越限和数字重构。
func TestPER0057Registration(t *testing.T) {
	for _, ids := range [][]string{nil, {"1", "1"}, {"1e4"}, {"=1"}, {" "}, make([]string, MaxRows+1)} {
		// 非预发文本不产生模板。
		if _, err := HireLayout.Template(ids); err == nil {
			t.Fatal("放过非法登记号")
		}
	}
	for _, layout := range []ImportLayout{"PER-1", OpeningLayout} {
		// 启用和旧版都禁止接收新人号。
		if _, err := layout.Template([]string{"001"}); err == nil {
			t.Fatal("混用登记号")
		}
	}
}

// hireExample 账号和上级留给后续确认，零开头不转换成数值。
func hireExample() []string {
	return []string{"0007", "合成,甲", "", "甲公司", "门店甲", "前台", "全职", "月薪", "0.01", "2028-02-29", "", "是", "是", ""}
}

// openingExample 沿用启用前的试用期结束日。
func openingExample() []string {
	return []string{"合成乙", "+00 0012-3456", "其他", "000007", "0008", "乙公司", "营运", "乙店", "技工", "劳务", "月薪", "999999999.99", "合成银行", "0000 0000 0001", "2026-01-02", "正式", "2026-02-01", "", "否", "项目劳务"}
}

// importBook 由旧读写工具构造，不依赖新模板拼列。
func importBook(t *testing.T, sheets ...Sheet) []byte {
	t.Helper()
	raw, err := Workbook(sheets)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestPER0057SingleSheet 验表名、签认列序、文件真实格式和有效行。
func TestPER0057SingleSheet(t *testing.T) {
	valid := Sheet{Name: string(HireLayout), Rows: [][]string{hireColumns, hireExample()}}
	wrong := Sheet{Name: "人员", Rows: valid.Rows}
	for _, raw := range [][]byte{[]byte("姓名,账号"), importBook(t, wrong), importBook(t, valid, wrong),
		importBook(t, Sheet{Name: valid.Name, Rows: [][]string{hireColumns}}),
		importBook(t, Sheet{Name: valid.Name, Rows: [][]string{openingColumns, openingExample()}})} {
		// 禁止悄悄按旧版或首张表读取。
		if rows, err := HireLayout.Check(raw); err == nil || rows != nil {
			t.Fatal("文件结构错仍解析")
		}
	}
}

// checkImportExample 读取有效数据行。
func checkImportExample(t *testing.T, layout ImportLayout, rows [][]string) Row {
	t.Helper()
	got, err := layout.Check(importBook(t, Sheet{Name: string(layout), Rows: rows}))
	if err != nil || len(got) != 1 || got[0].Line != 2 || len(got[0].Issues) != 0 {
		t.Fatal("合法行失败", err)
	}
	return got[0]
}

// TestPER0057Values 核实可空项、前零、逗号和精确十进制。
func TestPER0057Values(t *testing.T) {
	h := checkImportExample(t, HireLayout, [][]string{hireColumns, hireExample()})
	if h.Values["入职登记号"] != "0007" || h.Values["姓名"] != "合成,甲" || h.Values["工资金额"] != "0.01" {
		t.Fatal("登记行有损")
	}
	o := checkImportExample(t, OpeningLayout, [][]string{openingColumns, openingExample()})
	if o.Values["原工号"] != "0008" || o.Values["证件号码"] != "000007" || o.Values["银行卡号"] != "0000 0000 0001" {
		t.Fatal("启用原值有损")
	}
}

// TestPER0057HireIssues 按实际物理列检查越界、留空、期间、枚举与组合错误。
func TestPER0057HireIssues(t *testing.T) {
	for col, values := range map[int][]string{
		1: {"", "1e4", "=3", "\t001"}, 2: {"  ", strings.Repeat("名", 121), "@公式"}, 3: {"123e8"}, 4: {""}, 5: {""}, 6: {""}, 7: {"全日"}, 8: {""},
		9: {"0", "0.00", "0.001", "1000000000", "1e7", "-1", "1.000"}, 10: {"2027-02-29", "2026-12-01T00:00:00Z"}, 11: {"2029-01-01"}, 12: {"", "否"}, 13: {"否", "0"}, 14: {"多填"},
	} {
		// 一次只改一个输入，防止误认别列失败。
		checkBrokenField(t, HireLayout, col, values)
	}
}

// TestPER0057OpeningIssues 初验卡证号码文本和免占原因，属地规则由上游业务复核。
func TestPER0057OpeningIssues(t *testing.T) {
	for col, values := range map[int][]string{
		2: {"12345", "1234567890123456", "1234x2"}, 3: {"驾驶证", "passport", ""}, 4: {"1e7", "", "E12****78", "•••• 5678"}, 5: {"1e7", ""}, 7: {" "},
		13: {strings.Repeat("行", 61)}, 14: {"00000000000", "00000000000000000000", "12345678912a"}, 16: {"已离职"},
		17: {"2026-01-01"}, 20: {"", strings.Repeat("因", 501)},
	} {
		checkBrokenField(t, OpeningLayout, col, values)
	}
}

// checkBrokenField 要求每条异常有准确列号，禁止整行无定位地丢弃。
func checkBrokenField(t *testing.T, layout ImportLayout, col int, values []string) {
	t.Helper()
	header, row := hireColumns, hireExample()
	if layout == OpeningLayout {
		header, row = openingColumns, openingExample()
	}
	// 把同列多种错误放进同一批。
	lines := [][]string{header}
	for _, v := range values {
		row[col-1] = v
		lines = append(lines, slices.Clone(row))
	}
	sheets, err := ReadWorkbook(importBook(t, Sheet{Name: string(layout), Rows: lines}))
	if err != nil || len(sheets) != 1 {
		t.Fatal("工作簿不能读取", err)
	}
	// 证件号码的规则只用于新交的名单，所以从新交的入口检查。
	got, _, err := layout.CheckNew(sheets[0])
	if err != nil || len(got) != len(values) {
		t.Fatal("未逐行返回", err)
	}
	checkIssuePosition(t, layout, col, got)
}

// checkIssuePosition 不以其他列的错误代替本列。
func checkIssuePosition(t *testing.T, layout ImportLayout, col int, got []Row) {
	t.Helper()
	for i, r := range got {
		if !slices.ContainsFunc(r.Issues, func(x Issue) bool { return x.Column == col && x.Code != "" }) {
			t.Errorf("%s 第%d列样例%d漏报", layout, col, i)
		}
	}
}

// TestPER0057NumericID 数值型登记号即使能按十进制展示也不接受。
func TestPER0057NumericID(t *testing.T) {
	raw := importBook(t, Sheet{Name: string(HireLayout), Rows: [][]string{hireColumns, hireExample()}})
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	// 保留数值缓存，拒绝按显示文本猜回编号。
	sheet := required[4]
	parts[sheet] = bytes.Replace(parts[sheet], []byte(`<c r="A2" t="inlineStr"><is><t xml:space="preserve">0007</t></is></c>`), []byte(`<c r="A2"><v>7</v></c>`), 1)
	rows, err := HireLayout.Check(packTest(t, parts))
	if err != nil || len(rows) != 1 || len(rows[0].Issues) != 1 || rows[0].Issues[0].Code != "TEXT_ID" {
		t.Fatal("数值编号被还原")
	}
}

// TestPER0057Duplicates 同公司重复原号或登记号的全部行阻断，跨公司仍待核人。
func TestPER0057Duplicates(t *testing.T) {
	for _, layout := range []ImportLayout{HireLayout, OpeningLayout} {
		header, row := hireColumns, hireExample()
		if layout == OpeningLayout {
			header, row = openingColumns, openingExample()
		}
		sheet := Sheet{Name: string(layout), Rows: [][]string{header, row, row}}
		rows, err := layout.Check(importBook(t, sheet))
		if err != nil || len(rows) != 2 {
			t.Fatal(err)
		}
		// 不能挑选第一行绕过重复检查。
		for _, r := range rows {
			if !slices.ContainsFunc(r.Issues, func(x Issue) bool { return x.Code == "DUPLICATE" }) {
				t.Fatal("重复未阻断", layout)
			}
		}
	}
}

// TestPER0057Report 报告不信任传入的姓名、列值、修正描述或任意原因。
func TestPER0057Report(t *testing.T) {
	row := Row{Tab: string(HireLayout), Line: 2, Values: map[string]string{"姓名": "=不应出现"}, Issues: []Issue{{Column: 9, Code: "SALARY", Fix: "不应出现"}}}
	raw, err := HireLayout.Report([]Row{row})
	if err != nil {
		t.Fatal(err)
	}
	book, err := ReadWorkbook(raw)
	if err != nil || len(book) != 1 || len(book[0].Rows) != 2 {
		t.Fatal("无法打开问题清单")
	}
	// 仅返回行、列、原因、改法四列。
	line := book[0].Rows[1]
	if len(line) != 4 || line[0] != "2" || line[1] != "9" || line[2] != "SALARY" || line[3] == "" || strings.Contains(strings.Join(line, ""), "不应出现") {
		t.Fatal("问题清单不受控")
	}
	row.Issues[0].Code = "=不应出现"
	if _, err = HireLayout.Report([]Row{row}); err == nil {
		t.Fatal("接收未知原因")
	}
}

// TestPER0057Dimensions 真实 XLSX 在一万行、一百列处可读，下一行、下一列拒绝。
func TestPER0057Dimensions(t *testing.T) {
	titles := make([]string, 100)
	for i := range titles {
		titles[i] = strconv.Itoa(i + 1)
	}
	s := Sheet{Name: "边界", Rows: [][]string{titles}}
	for range 10000 {
		s.Rows = append(s.Rows, []string{"0007"})
	}
	checkDimensions(t, s, titles)
}

// checkDimensions 最大列数和最大数据行数同时出现。
func checkDimensions(t *testing.T, s Sheet, titles []string) {
	t.Helper()
	book, err := ReadWorkbook(importBook(t, s))
	if err != nil || len(book[0].Rows) != 10001 || len(book[0].Rows[0]) != 100 {
		t.Fatal("上限内被拒")
	}
	// 超行与超列分别验证。
	s.Rows = append(s.Rows, []string{"0008"})
	if _, err = ReadWorkbook(importBook(t, s)); err == nil {
		t.Fatal("超行")
	}
	s.Rows[0] = append(titles, "101")
	if _, err = Workbook([]Sheet{s}); err == nil {
		t.Fatal("超列")
	}
}

// sizedArchive 采用无压缩工作簿，使用可忽略的 XML 空白精确补足文件字节。
func sizedArchive(t *testing.T, parts map[string][]byte, padding int) []byte {
	t.Helper()
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	parts["docProps/app.xml"] = []byte("<x>" + strings.Repeat(" ", padding) + "</x>")
	// 包内条目不改变内容长度。
	for name, value := range parts {
		w, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(value); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestPER0057FileBytes 验证合法 20 MiB 容器与原件增加一字节后的差别。
func TestPER0057FileBytes(t *testing.T) {
	parts, err := Unpack(importBook(t, Sheet{Name: string(HireLayout), Rows: [][]string{hireColumns, hireExample()}}))
	if err != nil {
		t.Fatal(err)
	}
	// 真实容器大小包含本地头和中央目录。
	padding := 20<<20 - len(sizedArchive(t, parts, 0))
	raw := sizedArchive(t, parts, padding)
	if len(raw) != 20<<20 {
		t.Fatal("夹具大小")
	}
	if _, err = HireLayout.Check(raw); err != nil {
		t.Fatal("20 MiB 内拒绝", err)
	}
	if _, err = HireLayout.Check(sizedArchive(t, parts, padding+1)); err == nil {
		t.Fatal("放过超限原件")
	}
}

// TestPER0057ExpandedBytes 包内全部元数据计入一百 MiB 上限。
func TestPER0057ExpandedBytes(t *testing.T) {
	parts, err := Unpack(importBook(t, Sheet{Name: string(HireLayout), Rows: [][]string{hireColumns, hireExample()}}))
	if err != nil {
		t.Fatal(err)
	}
	size := 100<<20 - len("<x></x>")
	for _, v := range parts {
		size -= len(v)
	}
	// 压缩后很小，展开后恰好达到上限。
	parts["docProps/app.xml"] = []byte("<x>" + strings.Repeat(" ", size) + "</x>")
	if _, err = HireLayout.Check(packTest(t, parts)); err != nil {
		t.Fatal("100 MiB 展开拒绝", err)
	}
	parts["docProps/app.xml"] = append(parts["docProps/app.xml"], ' ')
	if _, err = HireLayout.Check(packTest(t, parts)); err == nil {
		t.Fatal("超一字节未拒绝")
	}
}

// numberCase 一种证件类型和号码，以及检查新交名单时应有的提示。
type numberCase struct {
	kind   string // 名单里写的证件类型
	number string // 名单里写的号码
	code   string // 应有的提示，空表示通过
}

// TestOpeningDocumentNumber 新交名单的证件号码同一格只提示一次。
func TestOpeningDocumentNumber(t *testing.T) {
	for _, v := range []numberCase{
		{"护照", "E0123456", ""}, {"护照", "E12****78", "DOCUMENT_NO"}, {"其他", "＊＊＊＊5678", "DOCUMENT_NO"},
		// 没填和科学计数法已有各自的提示。
		{"护照", "", "REQUIRED"}, {"其他", "1e7", "TEXT_ID"}, {"身份证", "", "REQUIRED"},
		{"其他", strings.Repeat("号", 22), "DOCUMENT_NO"},
		// 居民身份证核对位数、日期和校验码，末位大小写都认。
		{"居民身份证", "000007", "RESIDENT_ID"}, {"身份证", "990000200002290012", "RESIDENT_ID"},
		{"身份证", residentUpper, ""}, {"居民身份证", strings.ToLower(residentUpper), ""},
	} {
		got, _, err := OpeningLayout.CheckNew(numberSheet(v))
		v.require(t, got, err)
		// 已受理的原件重新读取时，不再按现在的规则判断号码。
		if v.code == "DOCUMENT_NO" || v.code == "RESIDENT_ID" {
			v.code = ""
			got, err = OpeningLayout.CheckSheet(numberSheet(v))
			v.require(t, got, err)
		}
	}
}

// residentUpper 地区不存在、日期和校验码正确的虚构号码，末位是 X。
const residentUpper = "99000020000229001X"

// numberSheet 只有一行的名单，换成给定的证件类型和号码。
func numberSheet(rows ...numberCase) Sheet {
	s := Sheet{Name: string(OpeningLayout), Rows: [][]string{openingColumns}}
	for _, v := range rows {
		row := openingExample()
		row[2], row[3] = v.kind, v.number
		s.Rows = append(s.Rows, row)
	}
	return s
}

// require 每种情况最多一条提示，并且落在证件号码这一列。
func (v numberCase) require(t *testing.T, got []Row, err error) {
	t.Helper()
	if err != nil || len(got) != 1 {
		t.Fatal("没有逐行返回", err)
	}
	want := []Issue{}
	if v.code != "" {
		want = append(want, Issue{Column: 4, Code: v.code, Fix: v.code})
	}
	if !slices.Equal(got[0].Issues, want) {
		t.Errorf("%s %q 提示 %v，应为 %v", v.kind, v.number, got[0].Issues, want)
	}
}

// TestOpeningResidentLetters 只改居民身份证末位的小写 x，护照和其他证件里的字母原样保留。
func TestOpeningResidentLetters(t *testing.T) {
	lower := strings.ToLower(residentUpper)
	s := numberSheet(numberCase{"身份证", " " + lower + " ", ""}, numberCase{"护照", lower, ""}, numberCase{"其他", lower, ""})
	got, changed, err := OpeningLayout.CheckNew(s)
	if err != nil || !changed || len(got) != 3 {
		t.Fatal("没有统一末位字母", changed, err)
	}
	for i, want := range []string{residentUpper, lower, lower} {
		if got[i].Values["证件号码"] != want {
			t.Errorf("第 %d 行号码是 %q，应为 %q", i+2, got[i].Values["证件号码"], want)
		}
	}
	// 本来就是大写的不用重新生成工作簿。
	if _, changed, err = OpeningLayout.CheckNew(numberSheet(numberCase{"身份证", residentUpper, ""})); err != nil || changed {
		t.Error("没有改动却要求重新生成", err)
	}
}
