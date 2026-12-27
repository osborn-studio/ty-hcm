// 重核以企业锁、号段和计数器为界。调用方须同事务核完在途、固化证据并办理退单和受阻。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// NumberRecheck 输入须来自服务端锁内核清的原始受理证据全集，不能由客户端指定旧单。
type NumberRecheck struct {
	Approval   SeriesApproval             // 本次双人核准修订
	Generation int64                      // 复核针对的号段代次
	Rows       []perstore.NumberCandidate // 全部未办成旧单，含当年未记预留的原送审
}

// numberRebuild 只在同一事务持有，不能跨请求暂存。
type numberRebuild struct {
	NumberRecheck                      // 已核准的申请范围
	series        *ent.HcmPerSeries    // 待重核号段
	counter       *ent.HcmPerCounter   // 已锁定的旧计数器
	queue         perstore.NumberQueue // 原单处置结果
	lastSeq       int32                // 包含补登原单的受理上限
}

// RecheckStaffSeries 核清全部旧单与计数器、重建并核对本代预留之后才允许收新单。
func RecheckStaffSeries(ctx context.Context, tx *ent.Tx, q NumberRecheck) (perstore.NumberQueue, error) {
	if err := lockStaffTenant(ctx, tx, q.Approval.Review.Rule.TenantID); err != nil {
		return perstore.NumberQueue{}, err
	}
	p := numberRebuild{NumberRecheck: q}
	if err := p.lock(ctx, tx); err != nil {
		return perstore.NumberQueue{}, err
	}
	if err := p.validate(ctx, tx); err != nil {
		return perstore.NumberQueue{}, err
	}
	// 先留给旧单，禁止在两步之间提交。
	if err := p.rebuild(ctx, tx); err != nil {
		return perstore.NumberQueue{}, err
	}
	if err := p.commitSeries(ctx, tx); err != nil {
		return perstore.NumberQueue{}, err
	}
	return p.queue, nil
}

// lock 可用中的旧号段不能直接被一次过期核准覆盖。
func (p *numberRebuild) lock(ctx context.Context, tx *ent.Tx) error {
	r := p.Approval.Review
	s, err := tx.HcmPerSeries.Query().Where(hcmperseries.TenantID(r.Rule.TenantID), hcmperseries.CompanyKey(r.Company),
		hcmperseries.StateIn("FROZEN", "RECHECK"), hcmperseries.Generation(p.Generation)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if p.Approval.Revision < 1 || p.Approval.Revision == s.CheckRevisionID || p.Approval.CheckedAt.Before(s.CheckedAt) {
		return perstore.ErrSeriesChanged
	}
	p.series, p.lastSeq = s, s.LastSeq
	// 计数器只允许在原公司序列上调高。
	p.counter, err = tx.HcmPerCounter.Query().Where(hcmpercounter.TenantID(s.TenantID), hcmpercounter.ID(s.CounterID),
		hcmpercounter.PolicyID(r.Rule.PolicyID), hcmpercounter.SeriesKey(r.Rule.Series)).ForUpdate().Only(ctx)
	if err != nil || s.PolicyID == r.Rule.PolicyID {
		return err
	}
	return p.checkSuccessor(ctx, tx)
}

// checkSuccessor 续版后只接受已核准的后继版本，号段始终保留初始采用记录。
func (p *numberRebuild) checkSuccessor(ctx context.Context, tx *ent.Tx) error {
	row, err := tx.HcmPerPolicy.Get(ctx, p.counter.PolicyID)
	if err != nil {
		return err
	}
	_, err = staffLineage(ctx, tx, p.series, row)
	return err
}

// validate 核准下限至少覆盖旧核准、已发、计数器及所有新查到的历史。
func (p *numberRebuild) validate(ctx context.Context, tx *ent.Tx) error {
	s, r := p.series, p.Approval.Review
	if r.VerifiedMax < max(s.VerifiedMax, s.MaxIssued) || int64(r.VerifiedMax)+1 < p.counter.NextValue {
		return perstore.ErrSeriesChanged
	}
	// 换政策不允许更换本公司简称以绕开已发上限。
	rule, err := r.Check(nil)
	if err != nil {
		return err
	}
	if rule.Prefix != s.Prefix {
		return perstore.ErrSeriesPolicy
	}
	// 复核库内旧号，不以报来的历史替代。
	if err = p.Approval.verify(ctx, tx, rule); err != nil {
		return err
	}
	p.queue, err = perstore.ReviewNumberQueue(r, p.Rows)
	return err
}

// commitSeries 先对齐计数器与核准上限，再开收或标为确已用尽。
func (p *numberRebuild) commitSeries(ctx context.Context, tx *ent.Tx) error {
	r, c := p.Approval.Review, p.counter
	err := oneStaffRow(tx.HcmPerCounter.Update().Where(hcmpercounter.TenantID(c.TenantID), hcmpercounter.ID(c.ID),
		hcmpercounter.Version(c.Version)).SetNextValue(int64(r.VerifiedMax) + 1).SetPolicyID(r.Rule.PolicyID).AddVersion(1).Save(ctx))
	if err != nil {
		return err
	}
	state := "NORMAL"
	if p.queue.Exhausted {
		state = "EXHAUSTED"
	}
	// 保持已发下限，旧单保留原受理序，不能借重核换公司或重开号段。
	return oneStaffRow(seriesUpdate(tx, p.series).SetVerifiedMax(r.VerifiedMax).
		SetLastSeq(p.lastSeq).SetCheckRevisionID(p.Approval.Revision).SetCheckedAt(p.Approval.CheckedAt).SetState(state).Save(ctx))
}
