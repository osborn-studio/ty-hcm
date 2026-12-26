// 工号按公司跨门店、账套统一受理。调用方在同一事务处理编制、命令及审计。
package data

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// NumberRequest 由服务端从已锁定的原单及完整归属还原，改期须沿用原受理修订。
type NumberRequest struct {
	Zone     string               // 企业核准的公司业务时区
	Lookup   perstore.StaffLookup // 权限和别名已核验的历史
	CaseID   int64                // 原单
	Revision int64                // 本次送审修订
	AcceptNo string               // 原始受理号
	Kind     string               // 入职或跨公司调入
	At       time.Time            // 公司当地办理时刻
}

// NumberReservation 只返回已核旧号或预留行，不给新人提前指定具体号码。
type NumberReservation struct {
	HoldID int64  // 新号预留编号
	Reuse  string // 本人的公司旧号
}

// valid 核原单业务及受理键，导入、草稿不占。
func (q NumberRequest) valid() bool {
	return (q.Kind == "ENTRY" || q.Kind == "TRANSFER") && q.CaseID > 0 && q.Revision > 0 && !q.At.IsZero() &&
		q.Lookup.TenantID > 0 && q.Lookup.Company != "" && strings.TrimSpace(q.AcceptNo) != "" && len(q.AcceptNo) <= 128
}

// ReserveNumber 送审前在企业锁内判断是否沿用，免占编制也必须经过此处。
func ReserveNumber(ctx context.Context, tx *ent.Tx, q NumberRequest) (NumberReservation, error) {
	if err := q.lock(ctx, tx); err != nil {
		return NumberReservation{}, err
	}
	// 原号不消耗新号，不因该公司余量为零而拒绝。
	no, err := q.Lookup.Resolve()
	if err != nil {
		return NumberReservation{}, err
	}
	if no != "" {
		return q.reuse(ctx, tx, no)
	}
	series, err := q.lockSeries(ctx, tx)
	if err != nil {
		return NumberReservation{}, err
	}
	return q.reserve(ctx, tx, series)
}

// lockSeries 锁住目标公司，尚不存在的号段不得自动创建。
func (q NumberRequest) lockSeries(ctx context.Context, tx *ent.Tx) (*ent.HcmPerSeries, error) {
	s, err := tx.HcmPerSeries.Query().Where(hcmperseries.TenantID(q.Lookup.TenantID),
		hcmperseries.CompanyKey(q.Lookup.Company)).ForUpdate().Only(ctx)
	return s, staffMissing(err, perstore.ErrSeriesMissing)
}

// lockedStaffRule 以锁定的号段核计数器、政策及当前水位。
func (q NumberRequest) lockedStaffRule(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (perstore.NumberRule, error) {
	counter, err := tx.HcmPerCounter.Query().Where(hcmpercounter.TenantID(s.TenantID), hcmpercounter.ID(s.CounterID)).ForUpdate().Only(ctx)
	if err != nil {
		return perstore.NumberRule{}, err
	}
	if counter.PolicyID != s.PolicyID || s.MaxIssued > s.VerifiedMax || counter.NextValue != int64(s.VerifiedMax)+1 {
		return perstore.NumberRule{}, perstore.ErrSeriesChanged
	}
	rule := perstore.NumberRule{TenantID: s.TenantID, PolicyID: s.PolicyID, Series: counter.SeriesKey, Prefix: s.Prefix, Width: 5}
	return rule, checkStaffPolicy(ctx, tx, rule, staffPolicyScope{company: s.CompanyKey, at: q.At, zone: q.Zone})
}

// reserve 不重扣有效预留，旧修订已经退还时禁止复活。
func (q NumberRequest) reserve(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (NumberReservation, error) {
	if err := staffAvailability(s); err != nil {
		return NumberReservation{}, err
	}
	if _, err := q.lockedStaffRule(ctx, tx, s); err != nil {
		return NumberReservation{}, err
	}
	// 已有修订先读原资格，未受理时才核新收余额。
	hold, err := q.hold(ctx, tx, s)
	if errors.Is(err, perstore.ErrNumberHoldMissing) {
		return q.accept(ctx, tx, s)
	}
	if err != nil {
		return NumberReservation{}, err
	}
	return currentReservation(hold, s.Generation)
}

// currentReservation 同代未结束的旧单可区分等待和已正式留额。
func currentReservation(hold *ent.HcmPerNumberHold, generation int64) (NumberReservation, error) {
	if hold.Generation == generation && hold.EndedAt == nil && hold.State == "WAITING" {
		return NumberReservation{}, perstore.ErrNumberWaiting
	}
	if hold.State != "RESERVED" || hold.Generation != generation || hold.EndedAt != nil {
		return NumberReservation{}, perstore.ErrSeriesChanged
	}
	return NumberReservation{HoldID: hold.ID}, nil
}

// hold 以原送审修订回读，禁止换单号、受理号借用别人的预留。
func (q NumberRequest) hold(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (*ent.HcmPerNumberHold, error) {
	h, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(s.TenantID), hcmpernumberhold.SeriesID(s.ID),
		hcmpernumberhold.RevisionID(q.Revision)).ForUpdate().Only(ctx)
	if err == nil && (h.CaseID != q.CaseID || h.AcceptNo != q.AcceptNo) {
		return nil, perstore.ErrSeriesChanged
	}
	return h, staffMissing(err, perstore.ErrNumberHoldMissing)
}

// accept 原单新修订须重新取序，受理与预留同成败。
func (q NumberRequest) accept(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (NumberReservation, error) {
	if err := q.checkBalance(ctx, tx, s); err != nil {
		return NumberReservation{}, err
	}
	at, err := lockedAcceptance(ctx, tx, s)
	if err != nil {
		return NumberReservation{}, err
	}
	// 计数只推进受理序，发号上限保持不变。
	n, err := seriesUpdate(tx, s).SetLastSeq(s.LastSeq + 1).Save(ctx)
	if err = oneStaffRow(n, err); err != nil {
		return NumberReservation{}, err
	}
	return q.recordAcceptance(ctx, tx, s, at)
}

// recordAcceptance 修订、原始受理时刻与数量在同一事务落下。
func (q NumberRequest) recordAcceptance(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries, at time.Time) (NumberReservation, error) {
	h, err := tx.HcmPerNumberHold.Create().SetTenantID(s.TenantID).SetCaseID(q.CaseID).SetSeriesID(s.ID).
		SetRevisionID(q.Revision).SetAcceptNo(q.AcceptNo).SetAcceptedAt(at).SetAcceptSeq(int64(s.LastSeq) + 1).
		SetGeneration(s.Generation).SetState("RESERVED").Save(ctx)
	if err != nil {
		return NumberReservation{}, err
	}
	return NumberReservation{HoldID: h.ID}, nil
}

// checkBalance 等待补留的旧单优先，核号代次不同不能假定其已退还。
func (q NumberRequest) checkBalance(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) error {
	rows, err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(s.TenantID), hcmpernumberhold.SeriesID(s.ID),
		hcmpernumberhold.Or(hcmpernumberhold.EndedAtIsNil(), hcmpernumberhold.AcceptNo(q.AcceptNo))).All(ctx)
	if err != nil {
		return err
	}
	return q.checkQueue(rows, s)
}

// checkQueue 已用受理号不能给另一修订重新排队。
func (q NumberRequest) checkQueue(rows []*ent.HcmPerNumberHold, s *ent.HcmPerSeries) error {
	waiting := false
	for _, h := range rows {
		if h.CaseID == q.CaseID || h.AcceptNo == q.AcceptNo || h.Generation != s.Generation || h.State != "RESERVED" && h.State != "WAITING" {
			return perstore.ErrSeriesChanged
		}
		waiting = waiting || h.State == "WAITING"
	}
	// 等候旧单优先于新申请，不能按真实耗尽处置。
	if waiting {
		return perstore.ErrNumberWaiting
	}
	if s.LastSeq == math.MaxInt32 || len(rows) >= perstore.StaffLimit-int(s.VerifiedMax) {
		return perstore.ErrNumberOverflow
	}
	return nil
}

// seriesUpdate 所有号段写都核对原版本和企业。
func seriesUpdate(tx *ent.Tx, s *ent.HcmPerSeries) *ent.HcmPerSeriesUpdate {
	return tx.HcmPerSeries.Update().Where(hcmperseries.ID(s.ID), hcmperseries.TenantID(s.TenantID),
		hcmperseries.Version(s.Version)).AddVersion(1)
}

// oneStaffRow 不丢数据库错误，也不把零行视为成功。
func oneStaffRow(n int, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return perstore.ErrSeriesChanged
	}
	return nil
}

// lock 保护跨账套、跨店新受理和同键回查。
func (q NumberRequest) lock(ctx context.Context, tx *ent.Tx) error {
	if !q.valid() {
		return perstore.ErrNumberRule
	}
	return lockStaffTenant(ctx, tx, q.Lookup.TenantID)
}

// reuse 按当前根核实原始号主，历史归属仍保留在首位主体。
func (q NumberRequest) reuse(ctx context.Context, tx *ent.Tx, no string) (NumberReservation, error) {
	lookup := q.Lookup
	subject := lookup.Root
	// 合并过的号码必须由已核准的工作映射指回首位主体。
	for _, w := range lookup.History {
		if w.TenantID == lookup.TenantID && w.Company == lookup.Company && w.Root == lookup.Root && w.Number == no && w.OriginalSubject != "" {
			if subject != lookup.Root && subject != w.OriginalSubject {
				return NumberReservation{}, perstore.ErrSeriesChanged
			}
			subject = w.OriginalSubject
		}
	}
	return q.checkReuse(ctx, tx, subject, no)
}

// checkReuse 以首位主体回查永久号主，不能把别名直接当作号主。
func (q NumberRequest) checkReuse(ctx context.Context, tx *ent.Tx, subject, no string) (NumberReservation, error) {
	lookup := q.Lookup
	k := staffIdentity{tenant: lookup.TenantID, company: lookup.Company, number: no, owner: subject, current: lookup.Root}
	if err := k.check(ctx, tx); err != nil {
		return NumberReservation{}, err
	}
	_, err := tx.HcmPerStaffOwner.Query().Where(hcmperstaffowner.TenantID(lookup.TenantID),
		hcmperstaffowner.CompanyKey(lookup.Company), hcmperstaffowner.SubjectKey(subject), hcmperstaffowner.StaffNo(no)).Only(ctx)
	if err != nil {
		return NumberReservation{}, staffMissing(err, perstore.ErrStaffOwnerMissing)
	}
	return NumberReservation{Reuse: no}, nil
}

// staffMissing 仅替换已知缺失，真实数据库故障保持原样。
func staffMissing(err, missing error) error {
	if ent.IsNotFound(err) {
		return missing
	}
	return err
}

// staffAvailability 真实用尽、暂停与未知状态分别处置。
func staffAvailability(s *ent.HcmPerSeries) error {
	switch s.State {
	case "NORMAL":
		return nil
	case "FROZEN", "RECHECK":
		return perstore.ErrSeriesSuspended
	case "EXHAUSTED":
		return perstore.ErrNumberOverflow
	default:
		return perstore.ErrSeriesChanged
	}
}
