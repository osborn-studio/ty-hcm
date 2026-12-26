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
	salaryText = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,2})?$`)       // 十进制金额，不转浮点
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
		return issueWhen(!salaryText.MatchString(v) || strings.Trim(v, "0.") == "", "SALARY")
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
	case "用工类型":
		return issueWhen(!slices.Contains([]string{"全职", "兼职工", "实习", "劳务"}, v), "VALUE")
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
