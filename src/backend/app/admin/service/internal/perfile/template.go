// 版本化模板、表头选择和脱敏的错误工作簿。
package perfile

import (
	"bytes"
	"encoding/csv"
	"slices"
	"strconv"
)

// Version 关联已签认的模板规格，修改任意列定义时更新。
const Version = "PER-1"

// 每张表共用稳定来源键和人员关联。新增必填在前，可选列在后。
var must = map[string][]string{
	"人员": {"姓名"},
	"雇佣": {"雇佣号", "雇主", "开始日"},
	"任职": {"雇佣号", "段号", "门店", "岗位", "开始日", "FTE"},
	"历史": {"雇佣号", "原批准依据", "开始日", "变更类型"},
}
var extra = map[string][]string{
	"人员": {"证件类型", "证件号", "手机号"},
	"雇佣": {"终止日", "工号"},
	"任职": {"终止日", "份额", "种类", "工资组", "发薪方", "币种", "工作地", "组织版本"},
	"历史": {"终止日", "段号", "原单号", "原版本"},
}

// header 固定列名，来源域由受理时的外部配置决定。
func header(tab string) []string {
	return slices.Concat([]string{"来源键", "来源版本", "人员号"}, must[tab], extra[tab], []string{"清除字段"})
}

// Template 一份 CSV 只对应一个对象。
func Template(tab, format string) ([]byte, error) {
	if must[tab] == nil {
		return nil, ErrFormat
	}
	if format == "xlsx" {
		return Workbook([]Sheet{{Name: tab, Rows: [][]string{header(tab)}}})
	}
	if format != "csv" {
		// 使用带 BOM 的 UTF-8 模板。
		return nil, ErrFormat
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write(header(tab)); err != nil {
		return nil, err
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// Open 对照声明和内容核实真实文件类型，不参考外部路径。
func Open(tab, format string, data []byte) ([]Sheet, error) {
	if must[tab] == nil {
		return nil, ErrFormat
	}
	if format == "csv" {
		rows, err := ReadCSV(data)
		if err != nil {
			return nil, err
		}
		// 文件类型不能由解析失败后的回退决定。
		return []Sheet{{Name: tab, Rows: rows}}, nil
	}
	if format != "xlsx" {
		return nil, ErrFormat
	}
	sheets, err := ReadWorkbook(data)
	if err != nil {
		return nil, err
	}
	return matchTab(tab, sheets)
}

// matchTab 对照目标和每张附表的类型。
func matchTab(tab string, sheets []Sheet) ([]Sheet, error) {
	found := false
	for _, s := range sheets {
		if must[s.Name] == nil {
			return nil, ErrFormat
		}
		if s.Name == tab {
			found = true
		}
	}
	// 关联表中必须包含指定的主表。
	if !found {
		return nil, ErrFormat
	}
	return sheets, nil
}

// hint 一个检查原因的两段文字，都不带表里的原值，也不说明别处的单据或账套。
type hint struct {
	reason string // 接在列名后面，说明有什么问题
	fix    string // 怎么改
}

// hints 检查原因的唯一文字表。新增代号必须在这里写全两段，测试会逐个核对。
var hints = map[string]hint{
	"HEADER":   {"的表头和模板不一致", "重新下载当前模板，按原顺序保留全部表头"},
	"FORMULA":  {"填的是公式", "删除公式，按模板要求填写原始值"},
	"CAPACITY": {"选了占用，但岗位编制不足", "请先核实并调整本岗位可用编制"},
	"SALARY":   {"格式有误", "填写 0.01 至 999999999.99 的十进制金额，最多两位小数"},
	"TRIAL":    {"与试用期不符", "试用期结束日不早于入职日，全职须在结束日和没有试用期之间二选一"},
	"SEAT":     {"与编制选择不符", "只有获准劳务可免占，免占须填写原因，占用时留空"},
	"MOBILE":   {"格式有误", "按文字填写含区号共 6 至 15 位的电话号码"},
	"CARD":     {"格式有误", "按文字填写 12 至 19 位银行卡号，保留前导零"},
	"DOCUMENT": {"不是可选的类型", "填写居民身份证、护照或其他"},
	// 格式没错，要先找人核实或改到别处办理。
	"VERIFY":   {"需要先核实本人", "核实本人和登记归属后重新检查"},
	"ORIGINAL": {"已经办理过", "请查原单，在原单内核对或修改，不要重复发单"},
	"REHIRE":   {"对应的人要按返聘办理", "返聘请办理重新入职，不使用新人模板开户"},
	// 填写方式和允许范围。
	"TEXT_ID":     {"应按文本填写", "使用文本编号，保留前导零，禁止科学计数法"},
	"DOCUMENT_NO": {"不是证件上的完整号码", "照证件原件填写完整号码，不能带星号或圆点，最多 64 位"},
	"RESIDENT_ID": {"不是有效的居民身份证号码", "照证件原件填写完整的 18 位号码，核对出生日期和最后一位"},
	"REQUIRED":    {"未填写", "补齐必填列和对应值"},
	"DATE":        {"格式有误", "按年-月-日填写并核对起止顺序和允许期间"},
	"NUMBER":      {"超出范围或小数位过多", "核对全职当量范围与小数位数"},
	"CLEAR":       {"不能这样清除", "仅允许更新时逐项清除未同时赋值的可选字段"},
	"VALUE":       {"格式有误", "核对字段格式和允许长度"},
	"GROUP_LIMIT": {"所在的一组资料过多", "同一入职只允许一名人员、一份雇佣和一个首次岗位，历史请单独复核"},
	// 关联错误同样只给安全的修正建议。
	"MISSING_JOB":    {"缺少对应的雇佣资料", "请补齐同批次的雇佣资料"},
	"MISSING_PERSON": {"缺少对应的人员资料", "请补齐同批次的人员资料"},
	"CROSS_PERSON":   {"对应的雇佣号用在了不同的人上", "请核对同一雇佣号的人员归属"},
	"DUPLICATE":      {"在同一公司重复", "请移除重复的来源记录"},
	"VERSION":        {"的来源版本前后不一致", "请核对来源记录版本"},
	"SCOPE":          {"不在可办范围内", "核对获准范围与资料归属"},
	// 只对照本次所选模板，不说明号码或公司在别处的情况。
	"TEMPLATE":     {"和所选模板不一致", "改成下载模板时所选的公司和门店。要办其他公司或门店，请另选后下载对应模板"},
	"REGISTRATION": {"不能用于这份模板", "使用本人下载的这份模板里的入职登记号，不要改动或自行填写"},
}

// Report 每项错误均有独立行，只返回固定表名、位置及修正建议。
func Report(rows []Row) ([]byte, error) {
	table := Sheet{Name: "错误清单", Rows: [][]string{{"工作表", "行", "列", "错误码", "改正方法", "行标识"}}}
	for i, r := range rows {
		if must[r.Tab] == nil {
			return nil, ErrFormat
		}
		for _, x := range r.Issues {
			if hints[x.Code].fix == "" {
				// 错误文案取自受控字典。
				return nil, ErrFormat
			}
			table.Rows = append(table.Rows, []string{r.Tab, strconv.Itoa(r.Line), strconv.Itoa(x.Column), x.Code, hints[x.Code].fix, "R" + strconv.Itoa(i+1)})
		}
	}
	return Workbook([]Sheet{table})
}

// ImportLayout 用工作表名称标识用途与列版本，由已核准的服务端配置指定。
type ImportLayout string

const (
	HireLayout    ImportLayout = "新人入职-v1" // 新人只收安排和可选账号
	OpeningLayout ImportLayout = "启用名单-v1" // 在职录入使用各公司的原工号
)

// columns 两种版本只有明确声明的工作表列可以参与预检。
func (l ImportLayout) columns() []string {
	// 两种导入共用试用期和编制选择，禁止自行增列。
	tail := []string{"试用期结束日期", "没有试用期", "是否占用编制", "不占用的原因"}
	switch l {
	case HireLayout:
		return slices.Concat([]string{"入职登记号", "姓名", "登录账号", "公司", "门店", "岗位", "用工类型", "工资组", "工资金额", "入职日期"}, tail)
	case OpeningLayout:
		return slices.Concat([]string{"姓名", "手机号", "证件类型", "证件号码", "原工号", "公司", "部门", "门店", "岗位", "用工类型", "工资组", "工资金额", "开户银行", "银行卡号", "入职日期", "员工状态"}, tail)
	}
	return nil
}

// MatchesTemplate 只接受已实现的表头、用途和校验版本，不能把历史版套在新人表上。
func (l ImportLayout) MatchesTemplate(kind string, version int64, columns []string) bool {
	// 现有两个工作表都只定义了第一版校验规则。
	if version != 1 || !slices.Equal(columns, l.columns()) {
		return false
	}
	return l == HireLayout && kind == "ENTRY" || l == OpeningLayout && kind == "HISTORY"
}

// Template 仅消费登记服务给出的预发号，不生成号码或绑定人员。
func (l ImportLayout) Template(registrations []string) ([]byte, error) {
	cols := l.columns()
	// 名单只给出表头，新人必须逐行预发。
	if cols == nil || (l == HireLayout) != (len(registrations) > 0) || len(registrations) > MaxRows {
		return nil, ErrFormat
	}
	sheet := Sheet{Name: string(l), Rows: [][]string{cols}}
	seen := make(map[string]bool, len(registrations))
	// 每行只填写一个有效的原始文本编号。
	for _, id := range registrations {
		if seen[id] || unsafeText(id) || keyCode(id, false) != "" {
			return nil, ErrFormat
		}
		seen[id] = true
		sheet.Rows = append(sheet.Rows, []string{id})
	}
	return Workbook([]Sheet{sheet})
}

// Report 新版问题清单只保留位置和安全字典，既不抄原值也不采纳外部文案。
func (l ImportLayout) Report(rows []Row) ([]byte, error) {
	width := len(l.columns())
	if width == 0 || len(rows) == 0 || len(rows) > MaxRows {
		return nil, ErrFormat
	}
	sheet := Sheet{Name: "问题清单", Rows: [][]string{{"行", "列", "原因", "改法"}}}
	// 拒绝跨用途行和越界位置。
	for _, row := range rows {
		if row.Tab != string(l) || row.Line < 2 || row.Line > MaxRows+1 {
			return nil, ErrFormat
		}
		if !sheet.addIssues(row, width) {
			return nil, ErrFormat
		}
	}
	return Workbook([]Sheet{sheet})
}

// addIssues 错误原因只从服务端枚举读取。
func (s *Sheet) addIssues(row Row, width int) bool {
	for _, issue := range row.Issues {
		fix := hints[issue.Code].fix
		if issue.Column < 1 || issue.Column > width || fix == "" {
			return false
		}
		s.Rows = append(s.Rows, []string{strconv.Itoa(row.Line), strconv.Itoa(issue.Column), issue.Code, fix})
	}
	return true
}

// OpeningHint 问题提示与工作簿报告使用同一份列名和修正字典。
func OpeningHint(issue Issue) (string, string) {
	return OpeningLayout.IssueHint(issue)
}

// IssueHint 列名和修正说明均来自核准模板，原表输入不能成为前端文案。
func (l ImportLayout) IssueHint(issue Issue) (string, string) {
	cols, text := l.columns(), hints[issue.Code]
	// 非法列不得读取工作簿里的任意标题，没有文字的代号也不冒充格式问题。
	if issue.Column < 1 || issue.Column > len(cols) || text.reason == "" || text.fix == "" {
		return "资料有误", "请对照核准模板修正"
	}
	return cols[issue.Column-1] + text.reason, text.fix
}
