// 先核归属与号额，碰撞只提交冻结。正式成功时序列、永久号主和用毕状态同事务写入。
package data

import (
	"context"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// NumberExecution 由已锁定的批准修订和指令生成，不接受客户端自行设置执行状态。
type NumberExecution struct {
	Request      NumberRequest // 原单受理及本次回查
	ApprovedRoot string        // 冻结申请的人员根
	Proof        string        // 核准号主的受控依据
	Phase        string        // 执行中或结果回查
}

// NumberOutcome 事务内结果，冻结时调用方仅记录受阻，不得进入工作写入。
type NumberOutcome struct {
	Number  string // 已办成的号或本次同事务待用号
	OwnerID int64  // 永久号主
	Frozen  bool   // 发现碰撞，禁止继续执行
}

// IssueNumber 仅处理需要新号的在办申请，同一修订用毕后只回读原号。
func IssueNumber(ctx context.Context, tx *ent.Tx, x NumberExecution) (NumberOutcome, error) {
	q := x.Request
	if x.Phase != "EXECUTING" && x.Phase != "UNKNOWN" || x.ApprovedRoot != q.Lookup.Root || strings.TrimSpace(x.Proof) == "" {
		return NumberOutcome{}, perstore.ErrNumberRule
	}
	if err := q.lock(ctx, tx); err != nil {
		return NumberOutcome{}, err
	}
	// 企业锁后再锁公司，不允许跨公司回读原结果。
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return NumberOutcome{}, err
	}
	// 由原单和送审修订定位唯一预留。
	h, err := q.hold(ctx, tx, s)
	if err != nil {
		return NumberOutcome{}, err
	}
	return x.confirm(ctx, tx, s, h)
}

// confirm 用毕先回读，不能因末号暂停而给原单换号。
func (x NumberExecution) confirm(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries, h *ent.HcmPerNumberHold) (NumberOutcome, error) {
	if h.State == "USED" && h.OwnerID != nil {
		return x.readOwner(ctx, tx, *h.OwnerID)
	}
	if x.Phase != "EXECUTING" || s.State != "NORMAL" || h.Generation != s.Generation || h.State != "RESERVED" || h.EndedAt != nil || h.OwnerID != nil {
		return NumberOutcome{}, perstore.ErrSeriesChanged
	}
	return x.issue(ctx, tx, s, h)
}

// readOwner 防止重传借用同一号段上其他修订的号主。
func (x NumberExecution) readOwner(ctx context.Context, tx *ent.Tx, id int64) (NumberOutcome, error) {
	q := x.Request
	owner, err := tx.HcmPerStaffOwner.Query().Where(hcmperstaffowner.ID(id), hcmperstaffowner.TenantID(q.Lookup.TenantID),
		hcmperstaffowner.CompanyKey(q.Lookup.Company), hcmperstaffowner.SubjectKey(x.ApprovedRoot),
		hcmperstaffowner.RevisionID(q.Revision), hcmperstaffowner.ProofKey(x.Proof)).Only(ctx)
	if err != nil {
		return NumberOutcome{}, staffMissing(err, perstore.ErrStaffOwnerMissing)
	}
	return NumberOutcome{Number: owner.StaffNo, OwnerID: id}, nil
}

// issue 号主、原册和政策复核通过后才调用既有计数器。
func (x NumberExecution) issue(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries, h *ent.HcmPerNumberHold) (NumberOutcome, error) {
	no, err := x.Request.Lookup.Resolve()
	if err != nil {
		return NumberOutcome{}, err
	}
	// 临时核回旧号须先重新核定原批准及预留。
	if no != "" {
		return NumberOutcome{}, perstore.ErrSeriesChanged
	}
	// 计数器和有效编号政策都必须与号段一致。
	rule, err := x.Request.lockedStaffRule(ctx, tx, s)
	if err != nil {
		return NumberOutcome{}, err
	}
	candidate, err := perstore.StaffCandidate(rule, s.VerifiedMax)
	if err != nil {
		return NumberOutcome{}, err
	}
	return x.preflight(ctx, tx, issueSource{s, h, rule, candidate})
}

// preflight 碰撞不进入写工作步骤，计数器不变，旧代预留暂停。
func (x NumberExecution) preflight(ctx context.Context, tx *ent.Tx, src issueSource) (NumberOutcome, error) {
	r := perstore.StaffSeriesReview{Rule: src.rule, Company: src.series.CompanyKey, VerifiedMax: src.series.VerifiedMax}
	covered, err := storedHistoryCovered(ctx, tx, r)
	if err != nil {
		return NumberOutcome{}, err
	}
	if !covered {
		return freezeStaff(ctx, tx, src.series)
	}
	return x.consume(ctx, tx, src)
}

// freezeStaff 先升代停发，业务调用方须将阻碍与回查意图一并提交。
func freezeStaff(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (NumberOutcome, error) {
	err := oneStaffRow(seriesUpdate(tx, s).SetState("FROZEN").AddGeneration(1).Save(ctx))
	if err != nil {
		return NumberOutcome{}, err
	}
	// 仍保留原代和原受理顺序，双核后才按新代恢复。
	err = tx.HcmPerNumberHold.Update().Where(hcmpernumberhold.TenantID(s.TenantID), hcmpernumberhold.SeriesID(s.ID),
		hcmpernumberhold.EndedAtIsNil(), hcmpernumberhold.State("RESERVED")).SetState("WAITING").AddVersion(1).Exec(ctx)
	return NumberOutcome{Frozen: err == nil}, err
}

// issueSource 在同一个锁定快照上已核对的发号来源。
type issueSource struct {
	series    *ent.HcmPerSeries     // 公司号段
	hold      *ent.HcmPerNumberHold // 本代有效预留
	rule      perstore.NumberRule   // 既有计数器的核准规则
	candidate string                // 已排除碰撞的候选号
}

// consume 计数器、号主及用毕必须与外层建工作事务同成败。
func (x NumberExecution) consume(ctx context.Context, tx *ent.Tx, src issueSource) (NumberOutcome, error) {
	no, err := perstore.NextNumber(ctx, tx, src.rule)
	if err != nil {
		return NumberOutcome{}, err
	}
	if no != src.candidate {
		return NumberOutcome{}, perstore.ErrSeriesChanged
	}
	// 永久号主按本次核定的原主体落账。
	s := src.series
	owner, err := tx.HcmPerStaffOwner.Create().SetTenantID(s.TenantID).SetCompanyKey(s.CompanyKey).SetStaffNo(no).
		SetSubjectKey(x.ApprovedRoot).SetRevisionID(x.Request.Revision).SetProofKey(x.Proof).Save(ctx)
	if err != nil {
		return NumberOutcome{}, err
	}
	return x.finish(ctx, tx, src, owner)
}

// finish 先更新号段水位，再关闭本修订预留。
func (x NumberExecution) finish(ctx context.Context, tx *ent.Tx, src issueSource, owner *ent.HcmPerStaffOwner) (NumberOutcome, error) {
	if err := advanceStaff(ctx, tx, src.series); err != nil {
		return NumberOutcome{}, err
	}
	err := oneStaffRow(holdUpdate(tx, src.hold).SetState("USED").SetOwnerID(owner.ID).SetEndedAt(x.Request.At).Save(ctx))
	if err != nil {
		return NumberOutcome{}, err
	}
	return NumberOutcome{Number: owner.StaffNo, OwnerID: owner.ID}, nil
}

// advanceStaff 发出末号立即停收，核准剩余旧单前不能推定终止。
func advanceStaff(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) error {
	issued := s.VerifiedMax + 1
	update := seriesUpdate(tx, s).SetVerifiedMax(issued).SetMaxIssued(issued)
	if issued == perstore.StaffLimit {
		update.SetState("RECHECK")
	}
	return oneStaffRow(update.Save(ctx))
}
