// Package orgfacts 只核对服务端已批准的业务事实，不受理客户端审批、发薪或占额。
package orgfacts

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 错误分类不返回无权组织、人员、工资组或来源的具体信息。
var (
	ErrInvalid   = errors.New("组织事实或期间无效")
	ErrMissing   = errors.New("核准依据不全")
	ErrConflict  = errors.New("组织事实或适用条件冲突")
	ErrForbidden = errors.New("超出本次核准范围")
)

// Period 使用已按账套时区核定的业务日，含起不含止，长期来源可不填截止。
type Period struct {
	From  string `json:"from"`  // 首个生效日
	Until string `json:"until"` // 首个失效日
}

// Scope 必须由服务端按当前访问权与历史映射核定，不可直接绑定客户端字段。
type Scope struct {
	TenantID uint32   `json:"-"` // 已核准企业
	BookID   int64    `json:"-"` // 当前账套
	OrgIDs   []uint32 `json:"-"` // 已授权组织稳定编号
	Period   Period   `json:"-"` // 有限查询期间
}

// valid 有限查询不能用组织零值代替授权。
func (s Scope) valid() bool {
	return s.TenantID > 0 && s.BookID > 0 && len(s.OrgIDs) > 0 && !slices.Contains(s.OrgIDs, 0) &&
		s.Period.Until != "" && s.Period.valid()
}

// allows 先裁剪企业与组织权限，再读取受权事实的业务内容。
func (s Scope) allows(tenant, org uint32) bool {
	return tenant == s.TenantID && slices.Contains(s.OrgIDs, org)
}

// valid 审批来源允许长期有效，零长段与非法日期拒绝采用。
func (p Period) valid() bool {
	return day(p.From) && (p.Until == "" || day(p.Until) && p.From < p.Until)
}

// day 日期格式必须严格为公历年月日。
func day(s string) bool {
	t, err := time.Parse(time.DateOnly, s)
	return err == nil && t.Year() > 0 && t.Format(time.DateOnly) == s
}

// overlap 两个半开期间在同一边界交接时不重叠。
func (p Period) overlap(v Period) bool {
	return (p.Until == "" || v.From < p.Until) && (v.Until == "" || p.From < v.Until)
}

// covers 核准事实必须覆盖整个被采用的有效段。
func (p Period) covers(v Period) bool {
	return p.From <= v.From && (p.Until == "" || v.Until != "" && p.Until >= v.Until)
}

// clip 只对与有限查询相交的有效段求交集。
func (p Period) clip(query Period) Period {
	if p.Until == "" {
		p.Until = query.Until
	}
	return Period{From: max(p.From, query.From), Until: min(p.Until, query.Until)}
}

// split 按生效和截止边界切分，结果按业务日排序，不逐日遍历。
func (p Period) split(periods []Period) []Period {
	points := []string{p.From, p.Until}
	// 不使用查询期间之外的边界。
	for _, period := range periods {
		if p.overlap(period) {
			x := period.clip(p)
			points = append(points, x.From, x.Until)
		}
	}
	slices.Sort(points)
	points = slices.Compact(points)
	// 相邻边界形成连续、唯一的核验区间。
	parts := make([]Period, 0, len(points)-1)
	for i := 1; i < len(points); i++ {
		parts = append(parts, Period{From: points[i-1], Until: points[i]})
	}
	return parts
}

// text 业务稳定键和审批引用不做隐式补值、裁剪或转码。
func text(v string, limit int) bool {
	return v != "" && strings.TrimSpace(v) == v && utf8.ValidString(v) && !strings.ContainsRune(v, 0) && utf8.RuneCountInString(v) <= limit
}

// approved 仅校验已核准材料具备版本和依据，审批真伪与独立性由服务端控制来源保证。
func approved(revision int64, evidence string) bool { return revision > 0 && text(evidence, 500) }
