// 人工发起与批量导入共用工资、岗位和试用期校验。金额只在获权使用时传入内存。
package per

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// IssueTerms 由经办范围和实际岗位、工资组还原，不采信客户端自报的候选权限。
type IssueTerms struct {
	Arrangement EntryArrangement // 岗位带出的部门、工作地及实际用工安排
	PayGroup    string           // 核准工资组
	Currency    string           // 组内实际币种
	Unit        string           // 算薪单位
	NoTrial     bool             // 明确没有试用期
	Capacity    string           // 明确选择是否占编制
	Reason      string           // 劳务免占原因
	Suggested   []string         // 核准岗位直接建议的上级
	Eligible    []string         // 经办可选且当日有效的上级
}

// Check 只返回本人可读的安排。发单和送审都不可缺少实际有效上级。
func (q IssueTerms) Check(action string) (EntryArrangement, error) {
	a := q.Arrangement
	if action != "IMPORT" && action != "ISSUE" && action != "SUBMIT" {
		return EntryArrangement{}, orgfacts.ErrInvalid
	}
	if !q.keys() || !validPay(a.PayAmount) || !q.ValidTrial() || !q.ValidCapacity() {
		return EntryArrangement{}, orgfacts.ErrInvalid
	}
	// 金额的币种和单位只取核准工资组，不采纳填写人自报的展示字段。
	a.PayUnit, a.Currency = q.Unit, q.Currency
	// 导入可暂存未选上级的资料，手工发单及正式送审须确定上级。
	a.Supervisor = q.supervisor()
	if a.Supervisor == "" && action == "IMPORT" && q.Arrangement.Supervisor == "" {
		return a, nil
	}
	if !slices.Contains(q.Eligible, a.Supervisor) || !issueKey(a.Supervisor) {
		return EntryArrangement{}, orgfacts.ErrMissing
	}
	return a, nil
}

// keys 岗位、部门和工作地点属于锁内查询结果，不允许手工绕过缺项。
func (q IssueTerms) keys() bool {
	a := q.Arrangement
	for _, s := range []string{a.Company, a.Store, a.Position, a.Department, a.Location, q.PayGroup, q.Currency, q.Unit} {
		if !issueKey(s) {
			return false
		}
	}
	return IsKnownRelation(a.Relation)
}

// issueKey 调用统一业务键规则，使用已经规范化的键。
func issueKey(s string) bool {
	k, err := BusinessKey(s)
	return err == nil && k == s
}

// supervisor 只自动带出唯一有效建议，不把全部可选人员当作岗位建议。
func (q IssueTerms) supervisor() string {
	if q.Arrangement.Supervisor != "" {
		return q.Arrangement.Supervisor
	}
	valid := make(map[string]bool, len(q.Eligible))
	for _, k := range q.Eligible {
		valid[k] = true
	}
	// 建议上级在获权范围内只有一位时才可自动带出。
	one := ""
	for _, k := range q.Suggested {
		if valid[k] && k != "" {
			if one != "" && one != k {
				return ""
			}
			one = k
		}
	}
	return one
}

// ValidTrial 试用期按入职自然日核验，改期或改类型时不能沿用原判定。
func (q IssueTerms) ValidTrial() bool {
	a := q.Arrangement
	if q.NoTrial && a.TrialUntil != "" || a.Relation == "FULL_TIME" && !q.NoTrial && a.TrialUntil == "" {
		return false
	}
	_, err := BusinessPeriod(a.Start, a.TrialUntil)
	return err == nil
}

// ValidCapacity 是否占编制为必选项。主岗免占仅接受劳务并须有合格原因。
func (q IssueTerms) ValidCapacity() bool {
	if q.Capacity == "COUNT" {
		return q.Reason == ""
	}
	return q.Capacity == "EXEMPT" && q.Arrangement.Relation == "LABOR" && entryText(strings.TrimSpace(q.Reason), 500)
}

// entryText 不截断或移除输入中的控制字符。
func entryText(s string, maxLen int) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxLen && strings.IndexFunc(s, unicode.IsControl) < 0
}

// validPay 不经浮点或舍入。九位有效整数和最多两位小数即可验证上界。
func validPay(raw string) bool {
	whole, frac, dot := strings.Cut(raw, ".")
	if whole == "" || dot && (len(frac) == 0 || len(frac) > 2) || len(strings.TrimLeft(whole, "0")) > 9 {
		return false
	}
	positive := false
	for _, part := range []string{whole, frac} {
		for _, n := range part {
			if n < '0' || n > '9' {
				return false
			}
			positive = positive || n != '0'
		}
	}
	return positive
}
