// 两人核对过的登记内容在这里变成清理作业，停用时把作业终止。清理任务自己的判断不在这里。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sweepNodes 如实写明这条作业由谁核准：准备人提交后，由另一位有核对权的人确认，只有这一步。
const sweepNodes = `[{"Code":"config","Mode":"REVIEW","Action":"config_confirm"}]`

// SweepPublication 由配置命令在同一事务里交来。提交时只检查，确认时才写作业。
type SweepPublication struct {
	Policy  *ent.HcmPerPolicy // 刚保存的登记版本
	Command *ent.HcmCommand   // 本次配置命令
	Member  int64             // 本次办理人的在用成员
	Now     time.Time         // 本次事务的数据库时刻
}

// SweepPolicyKey 每家企业只有一个固定的规则键，同键的版本前后相接。
func SweepPolicyKey(tenant int64) string { return fmt.Sprintf("upload-sweep-%d", tenant) }

// sweepLedger 一次登记或停用要用到的事实。
type sweepLedger struct {
	SweepPublication
	spec    perstore.PolicyDescriptor // 已解析的登记内容
	active  []*ent.HcmExecution       // 本企业还没结束的清理作业
	maker   *ent.HcmPersonBinding     // 准备人
	checker *ent.HcmPersonBinding     // 核对人
}

// Link 只处理暂存清理的登记内容，其他资料原样放过。拒绝核准时不留任何作业记录。
func (q SweepPublication) Link(ctx context.Context, tx *ent.Tx) error {
	p := q.Policy
	if p == nil || tx == nil || q.Command == nil || q.Command.BookID == nil || q.Command.TenantID != p.TenantID {
		return roles.ErrInvalid
	}
	spec, err := perstore.DescribePolicy(p.Kind, p.Spec)
	if err != nil || spec.Subtype != "SWEEP" || p.State == "DECLINED" {
		return err
	}
	// 提交和确认各查一遍，中间被别人改过就办不成。
	x := sweepLedger{SweepPublication: q, spec: spec}
	if err = x.check(ctx, tx); err != nil || p.State != "CONFIRMED" {
		return err
	}
	if spec.Enabled {
		return x.register(ctx, tx)
	}
	return x.stop(ctx, tx)
}

// immediate 键固定、即时生效、不设截止日。作业一确认就生效，预约日期或截止日会让规则和作业对不上。
func (x *sweepLedger) immediate() bool {
	p := x.Policy
	zone, err := time.LoadLocation(x.spec.Zone)
	return err == nil && p.PolicyKey == SweepPolicyKey(p.TenantID) && p.ValidUntil == nil &&
		p.ValidFrom.Format(time.DateOnly) <= x.Now.In(zone).Format(time.DateOnly)
}

// check 登记时不能已有作业，停用时必须有。按整个企业查，换一个账套也不能登记出第二条。
func (x *sweepLedger) check(ctx context.Context, tx *ent.Tx) error {
	if !x.immediate() {
		return roles.ErrInvalid
	}
	// 还没结束的作业都算数，不只看待执行的。
	var err error
	x.active, err = tx.HcmExecution.Query().Where(e.TenantID(x.Policy.TenantID), e.HandlerCode("PER_UPLOAD_SWEEP"), e.EffectKey("SWEEP"),
		e.StateNotIn("APPLIED", "TERMINATED")).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if x.spec.Enabled == (len(x.active) == 0) {
		return nil
	}
	return roles.ErrConflict
}

// register 依次写流程依据、原单、已核准修订和作业，任何一步失败都整笔退回。
func (x *sweepLedger) register(ctx context.Context, tx *ent.Tx) error {
	if err := x.signers(ctx, tx); err != nil {
		return err
	}
	rule, err := x.rule(ctx, tx)
	if err != nil {
		return err
	}
	rev, err := x.revision(ctx, tx, rule)
	if err != nil {
		return err
	}
	// 作业登记后从确认时刻起有效，不补跑以前的轮次。
	p, name := x.Policy, x.name()
	value := flow.Execution{State: "READY", Version: 1, DueAt: x.Now, InitiatorKey: x.maker.PersonKey,
		Identity: flow.Effect{TenantID: uint32(p.TenantID), BookID: rev.BookID, InstructionKey: name, HandlerCode: "PER_UPLOAD_SWEEP", EffectKey: "SWEEP", InputDigest: p.Digest}}
	_, err = flowstore.Create(ctx, tx, flowstore.NewExecution{RevisionID: rev.ID, InitiatorBindingID: x.maker.ID, OwnerMemberID: x.Member, ExecutorKey: "personnel-upload-sweep", Value: value})
	return err
}

// name 原单、流程依据和作业都用政策原号命名，方便互相倒查。
func (x *sweepLedger) name() string { return fmt.Sprintf("upload-sweep-%d", x.Policy.ID) }

// signers 准备人和核对人取政策上记录的实际身份，不从命令内容里取。
func (x *sweepLedger) signers(ctx context.Context, tx *ent.Tx) error {
	p := x.Policy
	if p.MakerBindingID == nil || p.CheckerBindingID == nil || p.DecisionAt == nil {
		return roles.ErrConflict
	}
	var err error
	if x.maker, err = tx.HcmPersonBinding.Get(ctx, *p.MakerBindingID); err != nil {
		return err
	}
	x.checker, err = tx.HcmPersonBinding.Get(ctx, *p.CheckerBindingID)
	return err
}

// rule 把这次两人核对的规则存成一份流程依据，只给本作业用。发布人和时刻取自核对结果。
func (x *sweepLedger) rule(ctx context.Context, tx *ent.Tx) (int64, error) {
	p, units := x.Policy, make([]string, 0, len(x.spec.Units))
	for _, id := range x.spec.Units {
		units = append(units, fmt.Sprint(id))
	}
	scope, err := json.Marshal(units)
	if err != nil {
		return 0, err
	}
	// 作业没有截止日，停用靠终止作业。
	until := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	row, err := tx.HcmFlowRule.Create().SetTenantID(p.TenantID).SetBookID(*x.Command.BookID).SetRuleKey(x.name()).SetRevisionNo(1).
		SetCompanyKey(x.spec.Company).SetBusinessCode("PER_CONFIG").SetFormKey("upload_sweep").SetScopeSpec(scope).SetNodes([]byte(sweepNodes)).
		SetValidFrom(p.ValidFrom).SetValidUntil(until).SetPublishedAt(*p.DecisionAt).SetPublishedBy(x.checker.UserID).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// revision 原单只有这一版，送审和核准的人与时刻都取自政策。
func (x *sweepLedger) revision(ctx context.Context, tx *ent.Tx, rule int64) (*ent.HcmRevision, error) {
	p, name := x.Policy, x.name()
	root, err := tx.HcmCase.Create().SetTenantID(p.TenantID).SetBookID(*x.Command.BookID).SetBusinessCode("PER").SetCompanyKey(x.spec.Company).
		SetObjectKey(name).SetCurrentNo(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	// 依据编号、命令号和两位办理人一并留在修订里。
	raw, err := json.Marshal(map[string]any{"policy": p.ID, "digest": p.Digest, "proof": p.ApprovalRef, "command": x.Command.ID, "maker": x.maker.ID, "checker": x.checker.ID})
	if err != nil {
		return nil, err
	}
	return tx.HcmRevision.Create().SetTenantID(p.TenantID).SetBookID(root.BookID).SetCaseID(root.ID).SetRevisionNo(1).
		SetOwnerMemberID(x.Member).SetOwnerBindingID(x.checker.ID).SetFormKey("upload_sweep").SetFormVersion("1").SetPayload(raw).SetSnapshot(raw).
		SetFlowRuleID(rule).SetSubmittedAt(p.CreatedAt).SetSubmitterBindingID(x.maker.ID).SetAcceptNo(rand.Text()).
		SetDecidedAt(*p.DecisionAt).SetApprovalState("APPROVED").Save(ctx)
}

// stop 沿用现有的执行状态规则：先记为受阻，再凭停用依据终止。分块和原单都不动。
func (x *sweepLedger) stop(ctx context.Context, tx *ent.Tx) error {
	row := x.active[0]
	if len(x.active) != 1 || row.BookID != *x.Command.BookID {
		return roles.ErrConflict
	}
	owner, err := tx.HcmPersonBinding.Get(ctx, row.InitiatorBindingID)
	if err != nil {
		return err
	}
	block := flow.Command{Action: "DISPATCH", Authorized: true}
	if row, err = x.step(ctx, tx, sweepStep{row, owner.PersonKey, block}); err != nil {
		return err
	}
	// 终止后不能恢复，要再清理须重新登记。
	end := flow.Command{Action: "TERMINATE", Authorized: true, Permanent: true, CommandID: x.Command.ID,
		Reason: "停用上传暂存清理，依据 " + x.Policy.ApprovalRef, EvidenceRef: fmt.Sprintf("policy:%d", x.Policy.ID)}
	_, err = x.step(ctx, tx, sweepStep{row, owner.PersonKey, end})
	return err
}

// sweepStep 作业的一次状态变化。
type sweepStep struct {
	before *ent.HcmExecution // 变化前的作业
	person string            // 原登记人的自然人键
	change flow.Command      // 要做的变化
}

// step 由现有规则算出下一状态，再按原版本保存。
func (x *sweepLedger) step(ctx context.Context, tx *ent.Tx, s sweepStep) (*ent.HcmExecution, error) {
	old, err := flowstore.Read(s.before, s.person)
	if err != nil {
		return nil, err
	}
	s.change.ExpectedVersion, s.change.At = old.Version, x.Now
	next, err := flow.Execute(old, s.change)
	if err != nil {
		return nil, err
	}
	return flowstore.Update(ctx, tx, flowstore.UpdateExecution{Before: s.before, Next: next, At: x.Now})
}
