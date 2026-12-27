// 配置人员确认 STAFF 时接入既有计数器。核准事实、历史依据与号段在同一命令事务提交。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// StaffPublication 仅在配置命令核准、取得真实命令号之后填入。
type StaffPublication struct {
	Policy   *ent.HcmPerPolicy // 正式核准后的同版本
	Command  *ent.HcmCommand   // 本次核准命令
	Member   int64             // 真实核准人的在用主成员
	Previous int64             // 配置人核对的前版
}

// publishedNumbers 取自已核准原件，不从接口接收序列或审批身份。
type publishedNumbers struct {
	staffSpec
	Subtype  string `json:"subtype"`     // 人员编号与公司工号分开
	Evidence string `json:"maxEvidence"` // 历史号段核对依据
	Zone     string `json:"zone"`        // 实际经营时区
}

// staffLedger 只使用配置发布事务已经锁住的计数器。
type staffLedger struct {
	StaffPublication
	spec     publishedNumbers   // 已核原件
	approval SeriesApproval     // 核号信息
	counter  *ent.HcmPerCounter // 发布动作唯一计数器
	before   *ent.HcmPerSeries  // 续版前的公司号段
}

// Link 在配置流程本身已核权、核两位不同自然人之后接入公司序列。
func (q StaffPublication) Link(ctx context.Context, tx *ent.Tx) error {
	p := q.Policy
	if p == nil || tx == nil || q.Command == nil || q.Command.BookID == nil || q.Command.TenantID != p.TenantID {
		return roles.ErrInvalid
	}
	// 非公司编号不在此处创建独立受理号段。
	if p.Kind != "NUMBER" || p.State != "CONFIRMED" {
		return roles.ErrInvalid
	}
	x := staffLedger{StaffPublication: q}
	if json.Unmarshal(p.Spec, &x.spec) != nil {
		return roles.ErrConflict
	}
	if x.spec.Subtype != "STAFF" {
		return nil
	}
	return x.confirmed(ctx, tx)
}

// confirmed 核准版必须有能追溯的独立签名。
func (x *staffLedger) confirmed(ctx context.Context, tx *ent.Tx) error {
	p := x.Policy
	if p.MakerBindingID == nil || p.CheckerBindingID == nil || p.DecisionAt == nil || p.VoidedAt != nil {
		return roles.ErrConflict
	}
	// 只有企业历史复核完整才能把双人决定落到号段。
	if err := x.load(ctx, tx); err != nil {
		return err
	}
	return x.record(ctx, tx)
}

// load 先确认公司，再找与本次发布绑定的唯一计数器，不允许换版时更换计数器。
func (x *staffLedger) load(ctx context.Context, tx *ent.Tx) error {
	p := x.Policy
	a, err := tx.HcmPerSeries.Query().Where(s.TenantID(p.TenantID), s.CompanyKey(x.spec.Company)).ForUpdate().Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	x.before = a
	// 只接本次政策命令已经创建或换版的真实计数器。
	counter, err := tx.HcmPerCounter.Query().Where(c.TenantID(p.TenantID), c.PolicyID(p.ID), c.SeriesKey(x.spec.Series)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if counter.NextValue <= 0 || counter.NextValue > perstore.StaffLimit+1 {
		return roles.ErrConflict
	}
	x.counter = counter
	return x.signers(ctx, tx)
}

// signers 审核人与准备人取锁内实际绑定，不以命令填写的名称代替。
func (x *staffLedger) signers(ctx context.Context, tx *ent.Tx) error {
	p := x.Policy
	maker, err := tx.HcmPersonBinding.Get(ctx, *p.MakerBindingID)
	if err != nil {
		return err
	}
	checker, err := tx.HcmPersonBinding.Get(ctx, *p.CheckerBindingID)
	if err != nil {
		return err
	}
	return x.check(ctx, tx, [2]string{maker.PersonKey, checker.PersonKey})
}

// check 重用五位流水、历史全集与企业简称核准，冻结或待重核状态不得由换版复开。
func (x *staffLedger) check(ctx context.Context, tx *ent.Tx, people [2]string) error {
	p, a := x.Policy, x.spec
	n := perstore.NumberRule{TenantID: p.TenantID, PolicyID: p.ID, Series: a.Series, Prefix: a.Prefix, Width: a.Width}
	r := perstore.StaffSeriesReview{Rule: n, Company: a.Company, PreparedBy: people[0], CheckedBy: people[1], Complete: a.Evidence != "", VerifiedMax: int32(x.counter.NextValue - 1)}
	if x.before != nil {
		if err := x.ensurePrior(ctx, tx); err != nil {
			return err
		}
		r.PreviousMax = x.before.VerifiedMax
	}
	x.approval = SeriesApproval{Zone: a.Zone, Review: r, CheckedAt: *p.DecisionAt}
	return x.history(ctx, tx)
}

// history 时间未到的版本可以提前核准。实际留号时仍按当时的公司业务日查有效性。
func (x *staffLedger) history(ctx context.Context, tx *ent.Tx) error {
	p, a, r := x.Policy, x.spec, x.approval.Review
	rows, err := tx.HcmPerSeries.Query().Where(s.TenantID(p.TenantID), s.CompanyKeyNEQ(a.Company)).All(ctx)
	if err != nil {
		return err
	}
	prefixes := map[string]string{}
	for _, row := range rows {
		prefixes[row.CompanyKey] = row.Prefix
	}
	if _, err = r.Check(prefixes); err != nil {
		return roles.ErrConflict
	}
	return checkStoredHistory(ctx, tx, r)
}

// ensurePrior 普通换版不能抹去未办结的留额，不能跳过冻结重核。
func (x *staffLedger) ensurePrior(ctx context.Context, tx *ent.Tx) error {
	a := x.before
	if a.CounterID != x.counter.ID || x.Previous <= 0 || a.Prefix != x.spec.Prefix || a.State != "NORMAL" || a.MaxIssued > a.VerifiedMax {
		return roles.ErrConflict
	}
	if _, err := staffLineage(ctx, tx, a, x.Policy); err != nil {
		return err
	}
	if int64(a.VerifiedMax)+1 == x.counter.NextValue {
		return nil
	}
	// 水位上调后仍须容纳在途已受理名额。
	held, err := tx.HcmPerNumberHold.Query().Where(h.TenantID(a.TenantID), h.SeriesID(a.ID), h.EndedAtIsNil()).Count(ctx)
	if err != nil {
		return err
	}
	if x.counter.NextValue-1+int64(held) > perstore.StaffLimit {
		return roles.ErrConflict
	}
	return nil
}

// record 核号修订仅承载核对依据，批准原件始终是双人政策，不创建业务审批任务。
func (x *staffLedger) record(ctx context.Context, tx *ent.Tx) error {
	p, c, r := x.Policy, x.Command, x.approval.Review
	root, err := tx.HcmCase.Create().SetTenantID(p.TenantID).SetBookID(*c.BookID).SetBusinessCode("PER").SetCompanyKey(r.Company).
		SetObjectKey(fmt.Sprintf("staff-check-%d", p.ID)).Save(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{"policy": p.ID, "digest": p.Digest, "company": r.Company, "previous": r.PreviousMax, "verified": r.VerifiedMax,
		"maker": *p.MakerBindingID, "checker": *p.CheckerBindingID, "history": x.spec.Evidence, "counter": x.counter.ID, "next": x.counter.NextValue})
	if err != nil {
		return err
	}
	// 修订和证据只写核号摘要，不复制原册号码与本人明文。
	rev, err := tx.HcmRevision.Create().SetTenantID(p.TenantID).SetBookID(root.BookID).SetCaseID(root.ID).SetRevisionNo(root.CurrentNo).
		SetOwnerMemberID(x.Member).SetOwnerBindingID(*p.CheckerBindingID).SetFormKey("staff_check").SetFormVersion("1").
		SetPayload(raw).SetApprovalState("DRAFT").Save(ctx)
	if err != nil {
		return err
	}
	x.approval.Revision = rev.ID
	return x.bind(ctx, tx, raw)
}

// bind 同一修订写核准凭据并接原水位，普通换版保留所有原预留的代次和受理顺序。
func (x *staffLedger) bind(ctx context.Context, tx *ent.Tx, raw []byte) error {
	p, c, q := x.Policy, x.Command, x.approval
	err := tx.HcmPerEvidence.Create().SetTenantID(p.TenantID).SetBookID(*c.BookID).SetRevisionID(q.Revision).SetCommandID(c.ID).
		SetActorKey(q.Review.CheckedBy).SetMemberID(x.Member).SetBindingID(*p.CheckerBindingID).SetEventKey("STAFF_CHECK").SetEdition(p.RevisionNo).
		SetBasis(raw).SetDigest(sumText(raw)).Exec(ctx)
	if err != nil {
		return err
	}
	if x.before == nil {
		return q.open(ctx, tx, q.Review.Rule, x.counter.ID)
	}
	// 普通换版绝不改写已发最大号和已受理次序。
	return tx.HcmPerSeries.UpdateOne(x.before).Where(s.Version(x.before.Version), s.PolicyID(x.before.PolicyID), s.Generation(x.before.Generation)).
		SetVerifiedMax(q.Review.VerifiedMax).SetCheckRevisionID(q.Revision).SetCheckedAt(q.CheckedAt).AddVersion(1).Exec(ctx)
}
