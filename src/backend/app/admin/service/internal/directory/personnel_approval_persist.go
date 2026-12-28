// 修订、预占、审批任务及待执行指令在同一事务落库。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	// 使用已经核验的版本和审批迁移结果。
	"go-wind-admin/app/admin/service/internal/per"
)

// submitLocked 在调用方已取得企业锁和单据锁后完成原送审写入及回执。
func (t *approvalTicket) submitLocked(move per.ApprovalMove, q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	return t.commitLocked(move, q, req)
}

// commitLocked 共用预览校验和落库顺序，不让其他审批动作产生第二份实现。
func (t *approvalTicket) commitLocked(move per.ApprovalMove, q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	// 预览后的权限、路由、版本和原件变化一律失效。
	if t.proof != q.Proof {
		return nil, ErrConflict
	}
	before := t.Value.Version
	if err := t.persistMove(move, q); err != nil {
		return nil, err
	}
	return t.finishApproval(req, before)
}

// persistMove 先推进原单条件版本，再保存本修订及其副作用。
func (t *approvalTicket) persistMove(move per.ApprovalMove, q *api.PersonnelApprovalAction) error {
	t.Value = move.Next
	if q.Action == "REVISE" {
		return t.reviseEntry()
	}
	if err := t.bumpCase(); err != nil {
		return err
	}
	// 保存后才可改变预占和任务。
	if err := t.saveProgress(q.Action); err != nil {
		return err
	}
	if err := t.sourceAndSeat(move, q); err != nil {
		return err
	}
	return t.advanceApproval(move, q)
}

// sourceAndSeat 仅合法受理与关闭可以改变持有状态。
func (t *approvalTicket) sourceAndSeat(move per.ApprovalMove, q *api.PersonnelApprovalAction) error {
	if t.body.History != nil {
		return nil
	}
	// 资料更正在同一批准事务内采用，不建立执行来源；只占用同一人修改在办。
	if t.body.Profile != nil {
		return t.profileSeat(move, q)
	}
	if q.Action == "SUBMIT" {
		return t.submitSource(move)
	}
	// 撤回和退回需一并归还来源，任何失败均回滚。
	if !move.ReleaseSeat {
		return nil
	}
	return t.releaseSource(q)
}

// profileSeat 资料更正只维护同一人修改在办，不登记入职来源和名额。
func (t *approvalTicket) profileSeat(move per.ApprovalMove, q *api.PersonnelApprovalAction) error {
	if q.Action == "SUBMIT" {
		return t.reserveDocket()
	}
	if move.ReleaseSeat {
		return t.closeProfileExclusion()
	}
	return nil
}

// submitSource 普通原单受理先占来源再核名额。
func (t *approvalTicket) submitSource(move per.ApprovalMove) error {
	// 来源占用失败时整笔回滚，不留下半张单。
	if err := t.claimEntry(); err != nil {
		return err
	}
	return t.submitSeats(move.HoldSeat)
}

// releaseSource 撤回和退回同时释放来源与名额。
func (t *approvalTicket) releaseSource(q *api.PersonnelApprovalAction) error {
	// 先关闭来源占用再归还原单，保持同一锁内顺序。
	// 改期只退新增日期的预留，不关闭原单来源。
	if !t.dateChild() {
		if err := t.closeClaim("RELEASED"); err != nil {
			return err
		}
		// 离职关联单以原雇佣在办互斥，无独立排他占用需要归还。
		if t.body.ExitLink != nil {
			return nil
		}
	}
	return t.releaseDocket(q.Action, orgDigest(q))
}

// advanceApproval 先关闭旧待办，再生成后继或执行。
func (t *approvalTicket) advanceApproval(move per.ApprovalMove, q *api.PersonnelApprovalAction) error {
	// 非活动状态没有当前待办。
	if len(t.tasks) > 0 && (move.CloseTask || t.tasks[len(t.tasks)-1].State == "BLOCKED") {
		if err := t.closeTask(&api.WorkAction{Action: q.Action, Generation: q.Generation}); err != nil {
			return err
		}
	}
	if move.Ready {
		if t.body.History != nil {
			return t.adoptHistory()
		}
		// 资料更正由批准命令统一采用，不能走入职执行。
		if t.body.Profile != nil {
			return nil
		}
		// 历史复核在终审事务内结案，不调用入职处理器。
		return t.readyEntry()
	}
	if move.OpenTask || move.Next.State == "BLOCKED" && q.Action != "SUSPEND" {
		return t.openApproval()
	}
	return nil
}

// saveProgress 核对原版行后写入当前进度，原快照不改。
func (t *approvalTicket) saveProgress(action string) error {
	r, v := t.row, t.Value
	t.body.Progress = &v
	if v.State == "APPROVED" {
		t.body.Approved = workActor(t.me)
	}
	// 只写入当前修订，原审批快照单独冻结。
	data, err := json.Marshal(t.body)
	if err != nil {
		return err
	}
	u := t.Tx.HcmRevision.UpdateOne(r).Where(hcmrevision.Version(r.Version), hcmrevision.ApprovalState(r.ApprovalState)).
		SetVersion(v.Version).SetUpdatedAt(t.Now).SetPayload(data).SetApprovalState(v.State)
	return t.applyProgress(u, action)
}

// applyProgress 沿用公共流程步骤和受阻字段。
func (t *approvalTicket) applyProgress(u *ent.HcmRevisionUpdateOne, action string) error {
	t.setStep(u)
	if action == "SUBMIT" {
		if err := t.freeze(u); err != nil {
			return err
		}
	}
	// 决定原因仅保留核准的退回说明。
	if t.Value.Reason != "" {
		u.SetDecisionReason(t.Value.Reason)
	}
	if t.Value.Step == 0 {
		u.SetDecidedAt(t.Now)
	}
	// 按旧行条件实际落库。
	var err error
	t.row, err = u.Save(t.ctx)
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	return err
}

// freeze 保留当前批准所需的身份、来源、原件内容摘要及名额依据。
func (t *approvalTicket) freeze(u *ent.HcmRevisionUpdateOne) error {
	p, v := t.body, t.Value
	snapshot := map[string]any{"company": t.record.CompanyKey, "store": p.Store, "sourceKey": p.Key, "sourceVersion": p.Version,
		"draftVersion": t.row.Version, "sourceSystem": p.SourceSystem, "fileDigest": p.Digest, "entry": p.entryPayload, "seat": t.seat, "owner": v.Owner, "submitter": v.Submitter, "basis": v.Frozen, "rule": t.fixed.rule}
	// 无办理登记的存量原单不改变原快照结构。
	if t.docketBasis != nil {
		snapshot["docket"] = t.docketBasis
	}
	// 仅整段退占需要逐片替代清单，部分退占仍沿用释放手续。
	if t.relation != nil {
		if plan := t.relation.historyPlan(); len(plan) > 0 {
			snapshot["seatReplacements"] = plan
		}
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	u.SetSnapshot(raw).SetSubmittedAt(t.Now).SetAcceptNo("PER-" + rand.Text()).SetFlowRuleID(v.Frozen.RuleID).
		SetEffectiveAt(v.Frozen.EffectiveAt).SetBusinessDate(t.day).SetSubmitterBindingID(v.Submitter.BindingID)
	return nil
}

// revisionRef 以实际修订关联审批和后续执行。
func (t *approvalTicket) revisionRef() string {
	return fmt.Sprintf("PER-%s-%d", t.sourceKind(), t.row.ID)
}
