// 改动单经办核查独立留痕，不改审批申请、审批候选或原截止。
package directory

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ErrExitRecheck 对外只说明补核步骤，不返回发生变化的资料。
var ErrExitRecheck = errors.New("离职改动需要经办补记核查")

// exitCheck 同一份原申请的只读核查依据，按实际办理日和当前经办代比较。
type exitCheck struct {
	Handler flow.Actor         // 核查人当前绑定。
	Epoch   int64              // 当时的接手代次。
	Source  string             // 原申请及原截止。
	Review  perstore.ExitCheck // 实际核查日、范围与资料。
}

// exitChecked 补核回执只含原关联单的可见元数据，终审后仍能按原号回读。
type exitChecked struct {
	Basis exitCheck                     // 经办冻结依据。
	Reply *api.PersonnelApprovalReceipt // 原补核结果。
}

// checkBasis 日期、受影响的工作与卡版各自冻结，时钟和审批人不进入经办的签名。
func (v *exitReview) checkBasis(t *approvalTicket, actor flow.Actor) (exitCheck, error) {
	day, err := exitDay(v.arrangement(), v.Now)
	if err != nil {
		return exitCheck{}, err
	}
	return t.exitCheck(actor, day, v.recovery), nil
}

// exitDay 办理地当天，跨日以原截止所在时区为准。
func exitDay(a per.ExitArrangement, now time.Time) (string, error) {
	st, err := a.At(now)
	if err != nil {
		return "", err
	}
	return now.In(st.Cutoff.Location()).Format(time.DateOnly), nil
}

// exitCheck 清单和批准入口用同一份依据比较，两处不会一边放行一边拦下。
func (t *approvalTicket) exitCheck(actor flow.Actor, day string, r *perstore.ExitRecovery) exitCheck {
	b := perstore.ExitCheck{Day: day}
	if r != nil {
		b.Materials, b.Card, b.Recovery = orgDigest(r.Profiles), r.CardRef(), !r.HistoryOnly
		b.Scope = orgDigest(r.Jobs, r.Segments)
	}
	return exitCheck{Handler: actor, Epoch: t.owners.docket.OwnerEpoch, Source: orgDigest(t.row.ID, t.body.ExitLink), Review: b}
}

// recheckKey 同一修订的核查记录共用一个事件号，按先后取最新一份。
func recheckKey(id int64) string {
	return fmt.Sprintf("EXIT_RECHECK-%d", id)
}

// latestExitCheck 原凭据遗失时停批，仍允许当前合格经办补记。
func (t *approvalTicket) latestExitCheck() (*ent.HcmPerEvidence, error) {
	r := t.row
	row, err := t.Tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.RevisionID(r.ID), e.EventKey(recheckKey(r.ID))).Order(ent.Desc(e.FieldID)).ForShare().First(t.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// requireExitCheck 不允许审批人通过刷新预览替代经办核查。
func (v *exitReview) requireExitCheck(t *approvalTicket) error {
	a, ok := t.currentHandler()
	if !ok || !v.authorizedExit(a, v.link.Action) || !v.handlerScope(a) {
		return ErrForbidden
	}
	current, err := v.checkBasis(t, a)
	if err != nil {
		return err
	}
	row, err := t.latestExitCheck()
	if err != nil {
		return err
	}
	// 旧提交的经办、版本或资料不一致时保留原申请和独立退回路径。
	checked, ok := checkedBasis(row, a)
	if !ok || checked != current {
		return ErrExitRecheck
	}
	v.checked, v.checkedID = checked.Review, row.ID
	return nil
}

// checkedBasis 只认本人当前绑定写下且未被改动的核查依据。
func checkedBasis(row *ent.HcmPerEvidence, a flow.Actor) (exitCheck, bool) {
	var saved exitChecked
	if row == nil || row.BindingID != a.BindingID || json.Unmarshal(row.Basis, &saved) != nil || row.Digest != orgDigest(saved) {
		return exitCheck{}, false
	}
	return saved.Basis, true
}

// appendExitCheck 核查证据与受理命令同事务追加，原审批版本不变。
func (t *approvalTicket) appendExitCheck(v *exitReview, cmd *ent.HcmCommand) error {
	a := workActor(t.me)
	b, err := v.checkBasis(t, a)
	if err != nil {
		return err
	}
	saved := exitChecked{Basis: b, Reply: t.receipt()}
	raw, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	r := t.row
	return t.Tx.HcmPerEvidence.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetCommandID(cmd.ID).
		SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).SetEventKey(recheckKey(r.ID)).
		SetEdition(cmd.ID).SetDigest(orgDigest(saved)).SetBasis(raw).Exec(t.ctx)
}

// recheckExitLink 仅关联单实际经办可以补核，先认原号再看当前审批进度。
func (t *approvalTicket) recheckExitLink(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if !t.recheckHandler() {
		return nil, ErrForbidden
	}
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	return t.runRecheck(q, req, write)
}

// runRecheck 已受理的原命令不受后来审批进度影响。
func (t *approvalTicket) runRecheck(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if write {
		old, err := t.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			return t.recheckReceipt(old.ID)
		}
	}
	if t.Value.State != "PENDING" || q.RevisionNo != fmt.Sprint(t.Value.Number) || q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return nil, ErrConflict
	}
	return t.refreshExitCheck(q, req, write)
}

// replayLinkAccess 不准从旧经办或审批人的原号取得核查记录。
func (t *approvalTicket) replayLinkAccess(l *exitLink) bool {
	return t.authorizedExit(workActor(t.me), l.Action)
}

// refreshExitCheck 锁内重查当前工作和有效截止，原申请字段仅从冻结修订读取。
func (t *approvalTicket) refreshExitCheck(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.loadExitLink(); err != nil {
		return nil, err
	}
	v := t.exitReview
	if err := v.reviewProposal(nil); err != nil {
		return nil, err
	}
	old, err := t.latestExitCheck()
	if err != nil {
		return nil, err
	}
	// 同一申请上再次补记也必须使旧审批预览失效。
	t.proof = orgDigest(t.Guard, t.owners.docket.Version, workActor(t.me), old, v.link, v.cut, v.dates, v.recovery, v.restore)
	if !write {
		return t.previewReceipt(), nil
	}
	if q.Proof != t.proof {
		return nil, ErrConflict
	}
	return t.recordExitCheck(req)
}

// recordExitCheck 记录本次补核绑定，审批人不能借此修改原内容。
func (t *approvalTicket) recordExitCheck(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = t.appendExitCheck(t.exitReview, cmd); err != nil {
		return nil, err
	}
	_, err = t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Before: t.Value.Version, After: t.Value.Version, Receipt: t.row.ID})
	return t.receipt(), err
}

// recheckReceipt 仅回读同一命令在当前修订上实际追加的证据。
func (t *approvalTicket) recheckReceipt(id int64) (*api.PersonnelApprovalReceipt, error) {
	r := t.row
	row, err := t.Tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.RevisionID(r.ID), e.CommandID(id), e.BindingID(t.me.BindingID), e.EventKey(recheckKey(r.ID))).Only(t.ctx)
	if err != nil {
		return nil, err
	}
	var saved exitChecked
	if json.Unmarshal(row.Basis, &saved) != nil || saved.Reply == nil || orgDigest(saved) != row.Digest {
		return nil, ErrConflict
	}
	return saved.Reply, nil
}

// handlerScope 接手人也须覆盖核查涉及的全部工作，不能只靠原店许可。
func (v *exitReview) handlerScope(a flow.Actor) bool {
	if v.recovery == nil {
		return true
	}
	if !v.exitScope(a, strings.ToLower(v.link.Action), "submit", "DRAFT") {
		return false
	}
	return v.restore == nil || !v.restore.Active || v.link.Revoke || v.exitScope(a, "entry", "submit", "DRAFT")
}

// recheckHandler 列表和办理共用原经办、当前修订及实时权限，补核不能由审批人代做。
func (t *approvalTicket) recheckHandler() bool {
	if t.owners == nil || t.me == nil || t.body.ExitLink == nil {
		return false
	}
	a, ok := t.currentHandler()
	return ok && a == workActor(t.me) && t.matchesDocket(t.owners.docket) && t.replayLinkAccess(t.body.ExitLink)
}
