// 正式名单的雇主启用日和企业永久号直接来自双人核准版本。
package perstore

import (
	"context"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
	"time"
)

// OpeningPolicy 每次预检及采用重验，不从原工作簿指定政策编号。
type OpeningPolicy struct {
	Enable *ent.HcmPerPolicy // 启用原件
	Day    time.Time         // 核准启用日
	Zone   string            // 工作所属时区
	Rule   NumberRule        // 永久号计数器
}

// OpeningSite 采用行内门店的雇主政策，企业永久号仍取受理时的核准配置。
type OpeningSite struct {
	Company  string // 实际雇主
	Store    string // 行内门店
	Existing bool   // 在册补缺
}

// OpeningPolicy 同一适用范围不允许重复命中，已在册补缺不另取永久号规则。
func (q Lookup) OpeningPolicy(ctx context.Context, db *ent.Client, site OpeningSite) (OpeningPolicy, error) {
	unit := q
	unit.Store = site.Store
	row, err := unit.openingRule(ctx, db, site.Company, "ENABLE")
	if err != nil {
		return OpeningPolicy{}, err
	}
	spec, err := parseApproval(row.Spec)
	if err != nil || spec.enable == nil || spec.enable.Employer != site.Company {
		return OpeningPolicy{}, roles.ErrConflict
	}
	// 按实际门店核准启用日。
	day, err := time.Parse(time.DateOnly, spec.enable.From)
	if err != nil || day.After(q.Day) {
		return OpeningPolicy{}, roles.ErrConflict
	}
	// 仅在新建档时需要企业永久号序列，既有档案只补工作。
	var rule NumberRule
	if !site.Existing {
		rule, err = q.personSeries(ctx, db)
	}
	return OpeningPolicy{Enable: row, Day: day, Zone: spec.enable.Zone, Rule: rule}, err
}

// personSeries 永久号从已核准计数器的正式版本取得。
func (q Lookup) personSeries(ctx context.Context, db *ent.Client) (NumberRule, error) {
	person, err := q.openingRule(ctx, db, "", "PERSON")
	if err != nil {
		return NumberRule{}, err
	}
	num, err := parsePolicy("NUMBER", person.Spec)
	if err != nil {
		return NumberRule{}, err
	}
	rule := NumberRule{TenantID: q.Tenant, PolicyID: person.ID, Series: num.Series, Prefix: num.Prefix, Width: num.Width}
	return rule, nil
}

// openingRule 业务键由核准政策推导，再交统一读口验签、验范围、验用途。
func (q Lookup) openingRule(ctx context.Context, db *ent.Client, company, subtype string) (*ent.HcmPerPolicy, error) {
	unit, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	kind := "NUMBER"
	match := map[string]any{"subtype": subtype, "bookScope": []int64{q.Book}, "orgScope": []int64{unit}}
	if company != "" {
		kind = "APPROVAL"
		match["companyKey"] = company
	}
	// 只接受一份已签认且当天有效的正式原件。
	row, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind(kind), p.State("CONFIRMED"),
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day)), func(s *sql.Selector) { s.Where(sqljson.ValueContains(s.C(p.FieldSpec), match)) }).Only(ctx)
	if err != nil {
		return nil, err
	}
	return q.PolicyAt(ctx, db, PolicyRead{Kind: kind, Key: row.PolicyKey})
}
