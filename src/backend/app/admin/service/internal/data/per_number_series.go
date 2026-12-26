// 公司工号双核与建序列同事务，永久号不参与工号计数。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// SeriesApproval 上层已核权并绑定到核号原册和公司编号政策。
type SeriesApproval struct {
	Zone      string                     // 核准的公司业务时区
	Review    perstore.StaffSeriesReview // 实际主体和历史上限证据
	Revision  int64                      // 核号修订
	CheckedAt time.Time                  // 已核对的当地时刻
}

// staffSpec 只取编号政策中用于复核公司、序列及格式的字段。
type staffSpec struct {
	Company string `json:"companyKey"` // 真实公司
	Series  string `json:"seriesKey"`  // 核准公司序列
	Prefix  string `json:"prefix"`     // 公司简称
	Width   int    `json:"width"`      // 固定五位
}

// OpenStaffSeries 只允许首次核准创建，换版必须在原序列上核水位。
func OpenStaffSeries(ctx context.Context, tx *ent.Tx, q SeriesApproval) error {
	tenant := q.Review.Rule.TenantID
	if q.Revision < 1 || q.CheckedAt.IsZero() {
		return perstore.ErrNumberRule
	}
	if err := lockStaffTenant(ctx, tx, tenant); err != nil {
		return err
	}
	// 使用企业目录查简称，不以办理账套隔离。
	rule, err := q.check(ctx, tx)
	if err != nil {
		return err
	}
	counter, err := tx.HcmPerCounter.Create().SetTenantID(tenant).SetSeriesKey(rule.Series).
		SetNextValue(int64(q.Review.VerifiedMax) + 1).SetPolicyID(rule.PolicyID).Save(ctx)
	if err != nil {
		return err
	}
	return q.open(ctx, tx, rule, counter.ID)
}

// check 对照当前全部公司和锁定的核准政策，不能用准备中的政策创建序列。
func (q SeriesApproval) check(ctx context.Context, tx *ent.Tx) (perstore.NumberRule, error) {
	companies, err := tx.HcmPerSeries.Query().Where(hcmperseries.TenantID(q.Review.Rule.TenantID)).All(ctx)
	if err != nil {
		return perstore.NumberRule{}, err
	}
	// 首次建序列必须核对企业内其他公司的全部简称。
	prefixes := make(map[string]string)
	for _, row := range companies {
		if row.CompanyKey == q.Review.Company {
			return perstore.NumberRule{}, perstore.ErrSeriesChanged
		}
		prefixes[row.CompanyKey] = row.Prefix
	}
	rule, err := q.Review.Check(prefixes)
	if err != nil {
		return perstore.NumberRule{}, err
	}
	return rule, q.verify(ctx, tx, rule)
}

// verify 首建与双人重核共用同一份历史、政策检查。
func (q SeriesApproval) verify(ctx context.Context, tx *ent.Tx, rule perstore.NumberRule) error {
	if err := checkStoredHistory(ctx, tx, q.Review); err != nil {
		return err
	}
	return checkStaffPolicy(ctx, tx, rule, staffPolicyScope{company: q.Review.Company, at: q.CheckedAt, zone: q.Zone})
}

// staffPolicyScope 当地业务日必须由核准时区确定。
type staffPolicyScope struct {
	zone    string    // 核准时区，不采用服务器默认值
	company string    // 目标公司
	at      time.Time // 当地办理时刻
}

// checkStaffPolicy 同企业已核版本必须可用且格式逐项一致。
func checkStaffPolicy(ctx context.Context, tx *ent.Tx, r perstore.NumberRule, scope staffPolicyScope) error {
	row, err := tx.HcmPerPolicy.Query().Where(hcmperpolicy.ID(r.PolicyID), hcmperpolicy.TenantID(r.TenantID),
		hcmperpolicy.Kind("NUMBER"), hcmperpolicy.State("CONFIRMED")).Only(ctx)
	if err != nil {
		return err
	}
	return scope.validate(row, r)
}

// validate 按办理地点的业务日和双人凭据核对政策。
func (scope staffPolicyScope) validate(row *ent.HcmPerPolicy, r perstore.NumberRule) error {
	if !scope.effective(row) {
		return perstore.ErrSeriesPolicy
	}
	// 双人绑定、决定时刻和核准格式都不可缺。
	if row.MakerBindingID == nil || row.CheckerBindingID == nil || *row.MakerBindingID == *row.CheckerBindingID ||
		row.DecisionAt == nil || row.DecisionAt.After(scope.at) || row.VoidedAt != nil {
		return perstore.ErrSeriesPolicy
	}
	var spec staffSpec
	if json.Unmarshal(row.Spec, &spec) != nil || spec != (staffSpec{scope.company, r.Series, r.Prefix, 5}) {
		return perstore.ErrSeriesPolicy
	}
	return nil
}

// open 初始受理序为零，真实耗尽也不得重开新号。
func (q SeriesApproval) open(ctx context.Context, tx *ent.Tx, rule perstore.NumberRule, counter int64) error {
	state := "NORMAL"
	if q.Review.VerifiedMax == perstore.StaffLimit {
		state = "EXHAUSTED"
	}
	return tx.HcmPerSeries.Create().SetTenantID(rule.TenantID).SetCompanyKey(q.Review.Company).
		SetPrefix(rule.Prefix).SetCounterID(counter).SetVerifiedMax(q.Review.VerifiedMax).
		SetPolicyID(rule.PolicyID).SetState(state).SetGeneration(1).SetCheckRevisionID(q.Revision).
		SetCheckedAt(q.CheckedAt).SetMaxIssued(0).Exec(ctx)
}

// effective 首末字段为 PostgreSQL 的 date，只有办理瞬间需换算到核准时区。
func (scope staffPolicyScope) effective(row *ent.HcmPerPolicy) bool {
	if scope.zone == "" || scope.zone == "Local" || scope.at.IsZero() || row.ValidFrom.IsZero() {
		return false
	}
	loc, err := time.LoadLocation(scope.zone)
	if err != nil {
		return false
	}
	day := scope.at.In(loc).Format(time.DateOnly)
	return row.ValidFrom.Format(time.DateOnly) <= day && (row.ValidUntil == nil || day < row.ValidUntil.Format(time.DateOnly))
}
