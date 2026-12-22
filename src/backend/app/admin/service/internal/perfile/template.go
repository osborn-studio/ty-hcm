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

// 修正说明只能来自服务器枚举。
var hints = map[string]string{
	"TEXT_ID":     "使用文本编号，保留前导零，禁止科学计数法",
	"REQUIRED":    "补齐必填列和对应值",
	"DATE":        "按年-月-日填写并核对起止顺序和允许期间",
	"NUMBER":      "核对全职当量范围与小数位数",
	"CLEAR":       "仅允许更新时逐项清除未同时赋值的可选字段",
	"VALUE":       "核对字段格式和允许长度",
	"GROUP_LIMIT": "同一入职只允许一名人员、一份雇佣和一个首次岗位，历史请单独复核",
	// 关联错误同样只给安全的修正建议。
	"MISSING_JOB":    "请补齐同批次的雇佣资料",
	"MISSING_PERSON": "请补齐同批次的人员资料",
	"CROSS_PERSON":   "请核对同一雇佣号的人员归属",
	"DUPLICATE":      "请移除重复的来源记录",
	"VERSION":        "请核对来源记录版本",
	"SCOPE":          "核对获准范围与资料归属",
}

// Report 每项错误均有独立行，只返回固定表名、位置及修正建议。
func Report(rows []Row) ([]byte, error) {
	table := Sheet{Name: "错误清单", Rows: [][]string{{"工作表", "行", "列", "错误码", "改正方法", "行标识"}}}
	for i, r := range rows {
		if must[r.Tab] == nil {
			return nil, ErrFormat
		}
		for _, x := range r.Issues {
			if hints[x.Code] == "" {
				// 错误文案取自受控字典。
				return nil, ErrFormat
			}
			table.Rows = append(table.Rows, []string{r.Tab, strconv.Itoa(r.Line), strconv.Itoa(x.Column), x.Code, hints[x.Code], "R" + strconv.Itoa(i+1)})
		}
	}
	return Workbook([]Sheet{table})
}
