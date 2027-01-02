// 新版人员导入只做单元格与行内校验，地域证件规则、账号和授权由业务批量复核。
package perfile

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/per"
)

var (
	phoneText  = regexp.MustCompile(`^\+?[0-9]{6,15}$`)                  // 区号和本地号码总位数
	cardText   = regexp.MustCompile(`^[0-9]{12,19}$`)                    // 保留开头的零
	phoneSpace = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "") // 手机号码分隔符
)

// inspectImport 保存字段原始文本意义，错误位置用一基物理列号。
func (r *Row) inspectImport(s Sheet, line []string) {
	for i, key := range s.Rows[0] {
		value := strings.TrimSpace(line[i])
		r.Values[key] = value
		// 控制字符必须在裁剪前检查，不能被空白处理掩盖。
		code := importCode(key, value, s.Numbers[position(i+1, r.Line)])
		if strings.IndexFunc(line[i], unicode.IsControl) >= 0 || key != "手机号" && unsafeText(value) {
			code = "VALUE"
		}
		if code != "" {
			r.add(i+1, code)
		}
	}
	// 先读齐整行，再做组合判断。
	r.conditions(s.Rows[0])
}

// importCode 可留空项由组合规则补验，文本编号绝不从数值恢复。
func importCode(key, value string, numeric bool) string {
	if value == "" {
		optional := []string{"登录账号", "试用期结束日期", "没有试用期", "不占用的原因"}
		return issueWhen(!slices.Contains(optional, key), "REQUIRED")
	}
	// 工资使用数值原文校验，日期等其他列均需文本。
	if numeric && key != "工资金额" {
		return "TEXT_ID"
	}
	switch key {
	case "姓名":
		return issueWhen(utf8.RuneCountInString(value) > 120, "VALUE")
	case "开户银行":
		return issueWhen(utf8.RuneCountInString(value) > 60, "VALUE")
	case "不占用的原因":
		return issueWhen(utf8.RuneCountInString(value) > 500, "VALUE")
	}
	return importValueCode(key, value)
}

// importValueCode 金额、号码及日期分别核对，不记录原值。
func importValueCode(key, v string) string {
	switch key {
	case "工资金额":
		return issueWhen(!per.ValidSalaryAmount(v), "SALARY")
	case "手机号":
		return issueWhen(!phoneText.MatchString(phoneSpace.Replace(v)), "MOBILE")
	case "银行卡号":
		return issueWhen(!cardText.MatchString(strings.ReplaceAll(v, " ", "")), "CARD")
	// 校验自然日及固定目录，业务键沿用统一口径。
	case "入职日期", "试用期结束日期":
		_, err := per.BusinessPeriod(v, "")
		return issueWhen(err != nil, "DATE")
	}
	return importChoice(key, v)
}

// importChoice 约束新版枚举，其他引用均按文本编号读取。
func importChoice(key, v string) string {
	switch key {
	case "证件类型":
		return issueWhen(per.DocumentKind(v) == "", "DOCUMENT")
	case "用工类型":
		return issueWhen(!per.IsKnownRelation(importRelation(v)), "VALUE")
	case "员工状态":
		return issueWhen(v != "试用期" && v != "正式", "VALUE")
	case "是否占用编制", "没有试用期":
		return issueWhen(v != "是" && v != "否", "VALUE")
	}
	return keyCode(v, false)
}

// issueWhen 只使用固定字典中的错误码。
func issueWhen(invalid bool, code string) string {
	if invalid {
		return code
	}
	return ""
}

// conditions 对照入职日、用工类型、试用期选择和占编条件。
func (r *Row) conditions(cols []string) {
	v := r.Values
	trial, none := v["试用期结束日期"], v["没有试用期"] == "是"
	// 试用期结束日可早于启用日，不能早于真实入职日。
	if trial != "" && (none || trial < v["入职日期"]) {
		r.add(slices.Index(cols, "试用期结束日期")+1, "TRIAL")
	}
	if trial == "" && !none && v["用工类型"] == "全职" {
		r.add(slices.Index(cols, "没有试用期")+1, "TRIAL")
	}
	// 免占仍需后续核列明的业务依据。
	exempt := v["是否占用编制"] == "否"
	if exempt && v["用工类型"] != "劳务" {
		r.add(slices.Index(cols, "是否占用编制")+1, "SEAT")
	}
	if exempt != (v["不占用的原因"] != "") {
		r.add(slices.Index(cols, "不占用的原因")+1, "SEAT")
	}
}

// CheckNew 核对本次新交的在职名单，证件号码和入职填写用同一份规则。末位字母统一过时第二项为真，表里的号码已经改好。
// 已经受理的原件仍用 Check 读取，不按现在的号码规则重新判断。
func (l ImportLayout) CheckNew(sheet Sheet) ([]Row, bool, error) {
	changed := sheet.residentLetters()
	rows, err := l.CheckSheet(sheet)
	if err != nil {
		return nil, false, err
	}
	for i := range rows {
		rows[i].document(sheet.Rows[0])
	}
	return rows, changed, nil
}

// residentLetters 居民身份证末位的小写 x 改成大写，查重、保存和比对都用同一种写法。
func (s Sheet) residentLetters() bool {
	if len(s.Rows) == 0 {
		return false
	}
	kind, number := slices.Index(s.Rows[0], "证件类型"), slices.Index(s.Rows[0], "证件号码")
	if kind < 0 || number < 0 {
		return false
	}
	changed := false
	for _, line := range s.Rows[1:] {
		// 列数不对的行留给表格检查整份退回。
		if len(line) <= max(kind, number) {
			continue
		}
		was := strings.TrimSpace(line[number])
		if now := per.RosterNumber(per.DocumentKind(strings.TrimSpace(line[kind])), was); now != was {
			line[number], changed = now, true
		}
	}
	return changed
}

// document 号码不合规时提示一次。没填或格式已经提示过的，同一格不再重复。
func (r *Row) document(cols []string) {
	col := slices.Index(cols, "证件号码") + 1
	code := documentCode(per.DocumentKind(r.Values["证件类型"]), r.Values["证件号码"])
	told := slices.ContainsFunc(r.Issues, func(x Issue) bool { return x.Column == col && x.Code != "DUPLICATE" })
	if code != "" && !told {
		r.add(col, code)
	}
}

// documentCode 居民身份证核对位数、日期和校验码，护照和其他证件只查长度和字符。没认出的类型已在类型那一列提示。
func documentCode(kind, number string) string {
	if kind == "" {
		return ""
	}
	if per.OtherDocument(kind) {
		return issueWhen(!per.EntryDocumentAllowed(kind, number), "DOCUMENT_NO")
	}
	return issueWhen(!per.ResidentID(number), "RESIDENT_ID")
}

// importRelation 入职导入和在职启用共用同一份模板字典。
func importRelation(name string) string {
	return map[string]string{"全职": "FULL_TIME", "兼职工": "PART_TIME", "实习": "INTERN", "劳务": "LABOR"}[name]
}

// IssueTerms 仅还原原表选择，计薪单位和币种由核准政策补足。
func (r Row) IssueTerms() per.IssueTerms {
	v := r.Values
	a := per.EntryArrangement{Company: v["公司"], Store: v["门店"], Position: v["岗位"], Relation: importRelation(v["用工类型"]), Start: v["入职日期"], TrialUntil: v["试用期结束日期"], PayAmount: v["工资金额"]}
	capacity := map[string]string{"是": "COUNT", "否": "EXEMPT"}[v["是否占用编制"]]
	return per.IssueTerms{Arrangement: a, PayGroup: v["工资组"], NoTrial: v["没有试用期"] == "是", Capacity: capacity, Reason: v["不占用的原因"]}
}
