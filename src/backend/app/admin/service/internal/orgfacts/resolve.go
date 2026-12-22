// 分职责核对主体，禁止把组织名称、登录身份或上级当作默认承担方。
package orgfacts

import "slices"

// Match 空条件仅在经核准的通用规则中表示不限。
type Match struct {
	Employment string `json:"employment,omitempty"` // 雇佣关系号
	PayGroup   string `json:"payGroup,omitempty"`   // 工资组编号
	Worksite   string `json:"worksite,omitempty"`   // 实际工作地点
}

// Request 只在给定职责的适用条件下解算。
type Request struct {
	OrgID  uint32   `json:"orgId"`  // 获权组织
	Match  Match    `json:"match"`  // 本段任职事实
	Duties []string `json:"duties"` // 本次依赖的单一职责
}

// Rule 逐行核准主体、优先级、适用条件及时间范围。
type Rule struct {
	TenantID uint32 `json:"tenantId"` // 企业
	OrgID    uint32 `json:"orgId"`    // 适用组织
	Match    Match  `json:"match"`    // 适用条件
	Duty     string `json:"duty"`     // 单一职责
	Party    string `json:"party"`    // 主体或地点稳定键
	Priority int    `json:"priority"` // 正数，越小越优先
	Period   Period `json:"period"`   // 核准有效期
	Revision int64  `json:"revision"` // 生效版本
	Evidence string `json:"evidence"` // 独立核准依据
}

// Segment 每段按请求职责顺序给出唯一获批记录。
type Segment struct {
	Period Period `json:"period"` // 核验后的生效区间
	Rules  []Rule `json:"rules"`  // 带来源版本与依据的责任记录
}

// Resolve 同一组织内先按完整条件匹配，再按每一生效段分别判断最高优先级。
func Resolve(scope Scope, q Request, rules []Rule) ([]Segment, error) {
	if !scope.valid() || !q.valid() {
		return nil, ErrInvalid
	}
	if !scope.allows(scope.TenantID, q.OrgID) {
		return nil, ErrForbidden
	}
	selected, periods, err := q.selectRules(scope, rules)
	if err != nil {
		return nil, err
	}
	// 任一分段待核，不向下游给出部分确认。
	var result []Segment
	for _, part := range scope.Period.split(periods) {
		matched, err := q.best(part, selected)
		if err != nil {
			return nil, err
		}
		result = append(result, Segment{Period: part, Rules: matched})
	}
	return result, nil
}

// valid 要求至少一项职责且不重复。
func (q Request) valid() bool {
	if q.OrgID == 0 || len(q.Duties) == 0 || !q.Match.valid() {
		return false
	}
	seen := map[string]bool{}
	for _, d := range q.Duties {
		if !knownDuty(d) || seen[d] {
			return false
		}
		seen[d] = true
	}
	return true
}

// knownDuty 法律主体、成本中心与五类基础单一职责独立核对。
func knownDuty(d string) bool {
	return slices.Contains([]string{"EMPLOYER", "OPERATOR", "PAYOR", "WORKSITE", "DECLARANT", "LEGAL", "COST_CENTER"}, d)
}

// valid 不接受用空格、超长字段或控制字符模拟核准条件。
func (m Match) valid() bool {
	for _, s := range []string{m.Employment, m.PayGroup, m.Worksite} {
		if s != "" && !text(s, 64) {
			return false
		}
	}
	return true
}

// matches 各项条件必须同时符合。
func (m Match) matches(v Match) bool {
	return (m.Employment == "" || m.Employment == v.Employment) && (m.PayGroup == "" || m.PayGroup == v.PayGroup) &&
		(m.Worksite == "" || m.Worksite == v.Worksite)
}

// selectRules 排除其他企业、组织、职责和适用条件，筛出本次需要核验的边界。
func (q Request) selectRules(s Scope, rules []Rule) ([]Rule, []Period, error) {
	var selected []Rule
	var periods []Period
	for _, r := range rules {
		if r.TenantID != s.TenantID || r.OrgID != q.OrgID || !slices.Contains(q.Duties, r.Duty) || !r.Match.matches(q.Match) {
			continue
		}
		if !r.Period.valid() {
			return nil, nil, ErrInvalid
		}
		if !s.Period.overlap(r.Period) {
			continue
		}
		// 单一责任不可缺少核准主体或版本。
		if err := r.basis(); err != nil {
			return nil, nil, err
		}
		selected = append(selected, r)
		periods = append(periods, r.Period)
	}
	return selected, periods, nil
}

// basis 责任优先顺序需要明确批准。
func (r Rule) basis() error {
	if !approved(r.Revision, r.Evidence) || !text(r.Party, 64) {
		return ErrMissing
	}
	if r.Priority < 1 {
		return ErrInvalid
	}
	return nil
}

// best 对每项职责保留最高优先级且唯一的责任主体。
func (q Request) best(part Period, selected []Rule) ([]Rule, error) {
	out := make([]Rule, 0, len(q.Duties))
	for _, d := range q.Duties {
		chosen, err := winner(d, part, selected)
		if err != nil {
			return nil, err
		}
		out = append(out, chosen)
	}
	return out, nil
}

// winner 较低优先级的并列不干扰上级核准，禁止按输入顺序打破最高优先级并列。
func winner(d string, part Period, rules []Rule) (Rule, error) {
	var chosen Rule
	tie := false
	for _, r := range rules {
		if r.Duty != d || !r.Period.covers(part) {
			continue
		}
		if chosen.Priority == 0 || r.Priority < chosen.Priority {
			chosen, tie = r, false
		} else if r.Priority == chosen.Priority {
			tie = true
		}
	}
	// 缺失与冲突都必须在采用前处理。
	if chosen.Priority == 0 {
		return Rule{}, ErrMissing
	}
	if tie {
		return Rule{}, ErrConflict
	}
	return chosen, nil
}
