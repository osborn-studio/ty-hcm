// 逐行区分缺失、留空、清除与原始文本值。
package perfile

import (
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Options 描述本批映射。仅指定对象引用外来列名，其余关联表使用标准列名。
type Options struct {
	Mode, Tab, Format  string
	Mapping            map[string]string
	First, Last, Store string
}

// Issue 不含原始值和可识别个人的字段。
type Issue struct {
	Column int    `json:"column"`
	Code   string `json:"code"`
	Fix    string `json:"fix"`
}

// Row 的实际字段只供受控文件内的后续办理读取。
type Row struct {
	Tab    string
	Line   int
	Values map[string]string
	Clear  string
	Issues []Issue
}

// Check 每次解析一批，任何表格式非法均不能采用部分文件。
func (o Options) Check(data []byte) ([]Row, error) {
	if o.Mode != "UPDATE" && o.Mode != "CREATE" {
		return nil, ErrFormat
	}
	sheets, err := Open(o.Tab, o.Format, data)
	if err != nil {
		return nil, err
	}
	// 任何一张表失败都拒绝整份输入。
	var rows []Row
	for _, s := range sheets {
		group, err := o.inspect(s)
		if err != nil {
			return nil, err
		}
		rows = append(rows, group...)
	}
	return rows, nil
}

// inspect 严格核对映射后的列名，未知列不得被静默忽略。
func (o Options) inspect(s Sheet) ([]Row, error) {
	if len(s.Rows) < 2 {
		return nil, ErrFormat
	}
	index, err := o.columns(s)
	if err != nil {
		return nil, err
	}
	return o.collect(s, index)
}

// columns 只允许源文件声明过的映射。
func (o Options) columns(s Sheet) (map[string]int, error) {
	var mapping map[string]string
	if o.Tab == s.Name {
		mapping = o.Mapping
	}
	index, err := ColumnIndex(s.Rows[0], mapping)
	if err != nil {
		return nil, err
	}
	// 按映射后列名匹配版本。
	cols := header(s.Name)
	for name, i := range index {
		if !slices.Contains(cols, name) || unsafeText(s.Rows[0][i]) {
			return nil, ErrFormat
		}
	}
	return index, nil
}

// collect 仅在列名和数量确认后才逐行检查。
func (o Options) collect(s Sheet, index map[string]int) ([]Row, error) {
	cols := header(s.Name)
	out := make([]Row, len(s.Rows)-1)
	for i := range out {
		r := Row{Tab: s.Name, Line: i + 2, Values: map[string]string{}}
		if !r.read(s, index, cols) {
			return nil, ErrFormat
		}
		r.validate(o, index)
		out[i] = r
	}
	return out, nil
}

// unsafeText 拒绝包含前导控制符或电子表格公式起始符的内容。
func unsafeText(v string) bool {
	v = strings.TrimLeftFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) })
	first, _ := utf8.DecodeRuneInString(v)
	return strings.ContainsRune("=+-@＝＋－＠", first)
}

// read 未提供值的列不进入变更集合，明确清除单列登记。
func (r *Row) read(s Sheet, index map[string]int, cols []string) bool {
	for _, name := range cols {
		i, ok := index[name]
		if !ok {
			continue
		}
		raw := s.Rows[r.Line-1][i]
		if len(raw) > 32767 || unsafeText(raw) {
			// 先查引导符再处理空白。
			return false
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		r.field(name, raw, i, s)
	}
	return true
}

// field 只登记发生了显式修改的列。
func (r *Row) field(name, raw string, i int, s Sheet) {
	if name == "清除字段" {
		r.Clear = raw
		return
	}
	r.Values[name] = raw
	code := fieldCode(name, raw, s.Numbers[position(i+1, r.Line)])
	if code != "" {
		r.add(i+1, code)
	}
}

// fieldCode 统一使用现有 B2 的编号、日期及精度口径。
func fieldCode(name, value string, numeric bool) string {
	switch name {
	case "FTE":
		if _, err := per.Quantity(value); err != nil {
			return "NUMBER"
		}
	case "开始日", "终止日":
		if _, err := per.BusinessPeriod(value, value); err != nil || numeric {
			// 日期不接受电子表格内部序号。
			return "DATE"
		}
	case "姓名":
		if numeric || utf8.RuneCountInString(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return "VALUE"
		}
	default:
		return keyCode(value, numeric)
	}
	return ""
}

// keyCode 禁止把数值转回编号或修改外部来源键。
func keyCode(value string, numeric bool) string {
	if v, err := per.BusinessKey(value); err != nil || numeric || v != value {
		return "TEXT_ID"
	}
	return ""
}

// add 定位信息仅含受控码和位置。
func (r *Row) add(col int, code string) {
	r.Issues = append(r.Issues, Issue{Column: col, Code: code, Fix: code})
}

// validate 缺失列按标准模板位置提示，已有列按映射前的物理位置提示。
func (r *Row) validate(o Options, index map[string]int) {
	required := []string{"来源键", "来源版本", "人员号"}
	if o.Mode == "CREATE" {
		required = append(required, must[r.Tab]...)
	}
	for i, k := range required {
		if r.Values[k] != "" {
			continue
		}
		// 被映射的字段按来源列报告。
		col, ok := index[k]
		if !ok {
			col = i
		}
		r.add(col+1, "REQUIRED")
	}
	r.actions(o, index)
}

// actions 清空表达与来源范围分别检查。
func (r *Row) actions(o Options, index map[string]int) {
	if r.Clear != "" && (o.Mode != "UPDATE" || !slices.Contains(extra[r.Tab], r.Clear) || r.Values[r.Clear] != "") {
		r.add(index["清除字段"]+1, "CLEAR")
	}
	if v := r.Values["门店"]; o.Store != "" && v != "" && v != o.Store {
		r.add(index["门店"]+1, "SCOPE")
	}
	r.dates(o, index)
}

// dates 核对期间端点及包含首尾的有效期。
func (r *Row) dates(o Options, index map[string]int) {
	from, to := r.Values["开始日"], r.Values["终止日"]
	if from != "" && (from < o.First || o.Last != "" && from > o.Last) {
		r.add(index["开始日"]+1, "DATE")
	}
	if to != "" && (to < from || to < o.First || o.Last != "" && to > o.Last) {
		r.add(index["终止日"]+1, "DATE")
	}
}

// Check 按签认版本验证唯一工作表，不复用旧版映射、更新或格式回退。
func (l ImportLayout) Check(data []byte) ([]Row, error) {
	sheets, err := ReadWorkbook(data)
	// 表头必须与版本完全相符，空表不产生预检批次。
	if err != nil {
		return nil, err
	}
	if len(sheets) != 1 {
		return nil, ErrFormat
	}
	return l.CheckSheet(sheets[0])
}

// CheckSheet 直接复用受控上传验签后的物理行和数字单元格，避免重编码把数字编号改成文本。
func (l ImportLayout) CheckSheet(sheet Sheet) ([]Row, error) {
	cols := l.columns()
	if len(cols) == 0 || sheet.Name != string(l) || len(sheet.Rows) < 2 || len(sheet.Rows) > MaxRows+1 {
		return nil, ErrFormat
	}
	if !slices.Equal(sheet.Rows[0], cols) {
		return nil, badHeader(sheet.Rows[0], cols)
	}
	rows := make([]Row, len(sheet.Rows)-1)
	// 单元格沿用解析器给出的物理行号和文本值。
	for i, line := range sheet.Rows[1:] {
		if len(line) != len(cols) {
			return nil, ErrFormat
		}
		row := Row{Line: i + 2, Tab: sheet.Name, Values: make(map[string]string)}
		row.inspectImport(sheet, line)
		rows[i] = row
	}
	// 先标出所有冲突者，保证选组不受上传顺序影响。
	l.duplicates(rows, sheet.Rows[0])
	return rows, nil
}

// duplicates 新人登记号企业内唯一，启用名单只在同公司核原号和证件。
func (l ImportLayout) duplicates(rows []Row, cols []string) {
	if l == HireLayout {
		markRepeated(rows, cols, "入职登记号", "")
		return
	}
	markRepeated(rows, cols, "原工号", "公司")
	markRepeated(rows, cols, "证件号码", "公司")
}

// markRepeated 使用复合键，不拼接文件里的字符串；空值另由必填项报告。
func markRepeated(rows []Row, cols []string, field, scope string) {
	counts := make(map[[2]string]int, len(rows))
	col := slices.Index(cols, field) + 1
	for _, r := range rows {
		counts[[2]string{r.Values[scope], r.Values[field]}]++
	}
	// 全部重复行逐条标错。
	for i, r := range rows {
		key := [2]string{r.Values[scope], r.Values[field]}
		if key[1] != "" && counts[key] > 1 {
			rows[i].add(col, "DUPLICATE")
		}
	}
}
