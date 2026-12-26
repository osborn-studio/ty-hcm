// 手工发起入职前核对用工安排，只接收可编辑字段，派生信息取核准目录。
package per

import (
	"regexp"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryTerms 申请人选择的岗位、期间和工资。无工号、余额或招聘来源入口。
type EntryTerms struct {
	Company      string // 法定雇主
	Store        uint32 // 门店组织
	Position     string // 岗位
	Start        string // 入职日
	Employment   string // 用工类型
	ProbationEnd string // 试用末日
	NoProbation  bool   // 明确无试用
	Supervisor   string // 选定上级
	Seat         string // 占用或免占
	ExemptReason string // 免占依据
	PayGroup     string // 工资组
	Amount       string // 工资总额，禁止数值类型传递
}

// EntryCatalog 持锁按企业、账套、岗位及入职日取得的有效且有权选择的目录。
type EntryCatalog struct {
	Company    string   // 归属公司
	Store      uint32   // 所属门店
	Position   string   // 岗位编号
	Department string   // 对应部门
	Worksite   string   // 工作地点
	Suggested  []string // 该岗上级岗位建议
	Eligible   []string // 可人工选择的有效上级
	PayGroup   string   // 已核准工资组
	Currency   string   // 算薪币种
	Unit       string   // 计薪单位
	CanExempt  bool     // 所选关系允许免占
}

// EntryOffer 核准用工安排，金额交资料服务密封，不写日志或单据明文字段。
type EntryOffer struct {
	EntryTerms        // 核实后的手工安排
	Department string // 岗位部门
	Worksite   string // 实际地点
	Currency   string // 核定币种
	Unit       string // 金额单位
}

// entryCurrency 仅接受核准目录中三位大写币种码。
var entryCurrency = regexp.MustCompile("^[A-Z]{3}$")

// EntryAmount 十进制文本保留前导零及原精度，全程不舍入。
func EntryAmount(raw string) (string, error) {
	// 仅接收 ASCII 数字和小数点，解析前先限制输入长度。
	if len(raw) > 32 {
		return "", roles.ErrInvalid
	}
	whole, fraction, dot := strings.Cut(raw, ".")
	// 必须有整数部分，出现小数点则须有一到两位小数。
	if !ProfileDigits(whole) || dot && (!ProfileDigits(fraction) || len(fraction) > 2) {
		return "", roles.ErrInvalid
	}
	// 不超过九位整数且至少一分。
	if len(strings.TrimLeft(whole, "0")) > 9 || strings.Trim(whole, "0") == "" && strings.Trim(fraction, "0") == "" {
		return "", roles.ErrInvalid
	}
	return raw, nil
}

// canonicalAmount 只处理通过精度限制的金额，去掉冗余整数零，小数只补零。
func canonicalAmount(raw string) (string, error) {
	text, err := EntryAmount(raw)
	if err != nil {
		return "", err
	}
	whole, fraction, _ := strings.Cut(text, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	return whole + "." + fraction + strings.Repeat("0", 2-len(fraction)), nil
}

// Resolve 核定必填项和派生字段，全程不发号或预占名额。
func (v EntryTerms) Resolve(c EntryCatalog) (EntryOffer, error) {
	// 岗位与工资组必须对应本单实际选择。
	if !c.matches(v) || !v.ValidPeriod() || !v.validSeat(c) {
		return EntryOffer{}, roles.ErrInvalid
	}
	// 金额和上级分别核定，不能依赖前端自动带入。
	amount, err := canonicalAmount(v.Amount)
	if err != nil {
		return EntryOffer{}, err
	}
	v.Amount = amount
	v.Supervisor = c.supervisor(v.Supervisor)
	if v.Supervisor == "" {
		return EntryOffer{}, roles.ErrInvalid
	}
	return EntryOffer{EntryTerms: v, Department: c.Department, Worksite: c.Worksite, Currency: c.Currency, Unit: c.Unit}, nil
}

// matches 拒绝跨组织拼接资料和无单位的工资组。
func (c EntryCatalog) matches(v EntryTerms) bool {
	if v.Store == 0 || v.Store != c.Store || v.Company != c.Company || v.Position != c.Position || v.PayGroup != c.PayGroup {
		return false
	}
	// 未映射或异常的目录项先退回核实。
	for _, key := range []string{c.Company, c.Position, c.Department, c.Worksite, c.PayGroup, c.Unit} {
		if normal, err := BusinessKey(key); err != nil || normal != key {
			return false
		}
	}
	return entryCurrency.MatchString(c.Currency)
}

// supervisor 只有唯一有效建议才自动带出，有效人工选择可覆盖建议。
func (c EntryCatalog) supervisor(key string) string {
	if key == "" && len(c.Suggested) == 1 {
		key = c.Suggested[0]
	}
	// 无建议也不得从可选名单中自动推断。
	if clean, err := BusinessKey(key); err != nil || clean != key || !slices.Contains(c.Eligible, key) {
		return ""
	}
	return key
}

// ValidPeriod 发单和改期共用试用期规则，试用止日含当日，首日可等于末日。
func (v EntryTerms) ValidPeriod() bool {
	if _, err := BusinessPeriod(v.Start, v.ProbationEnd); err != nil {
		return false
	}
	// 全职必须明确选择一种试用安排，其他类型可留空。
	end := v.ProbationEnd != ""
	switch v.Employment {
	case "FULL":
		return end != v.NoProbation
	case "PART_TIME", "INTERN", "LABOR":
		return !end || !v.NoProbation
	default:
		return false
	}
}

// validSeat 本步仅校验选择和免占说明，额度检查另在送审时处理。
func (v *EntryTerms) validSeat(c EntryCatalog) bool {
	if v.Seat == "COUNT" {
		return v.ExemptReason == ""
	}
	// 不能对不适用的用工关系主张免占。
	reason, ok := ProfileText(v.ExemptReason, 500)
	v.ExemptReason = reason
	return ok && c.CanExempt && v.Seat == "EXEMPT"
}
