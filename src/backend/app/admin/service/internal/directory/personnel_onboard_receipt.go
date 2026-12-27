// 同库投递在原企业锁下核对已提交的尝试和事务结果。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/flow"
)

// entryAuditKey 保留本地投递的证明，外部未决指令绝不能由本地封止。
func (t *entryExecution) entryAuditKey(cmd *ent.HcmCommand, next flow.Execution) string {
	if (t.local != nil || t.term != nil) && next.State == "CHECKING" && t.current.State == "READY" {
		return localAttempt(next)
	}
	return cmd.RequestDigest
}

// localAttempt 证明绑定具体指令和唯一尝试。
func localAttempt(s flow.Execution) string {
	return orgDigest("PER_LOCAL", s.Identity, s.AttemptNo)
}

// handleEntry 只有明确核准的本地服务才能生成同库回执，其他处理方保持原协议。
func (t *entryExecution) handleEntry(mode string) (flow.Receipt, error) {
	if t.processor != nil {
		return t.processor.Handle(t.ctx, t.Tx, t.entryCall(mode))
	}
	if (t.local == nil && t.body.Term == nil) || !t.confirmAttempt() {
		return flow.Receipt{}, ErrConflict
	}
	v := t.current
	r := flow.Receipt{Identity: v.Identity, AttemptNo: v.AttemptNo}
	// 只有本次受理后提交的派发才写正式行。
	if mode == "DISPATCH" && t.entryIssue() == "" {
		return t.entryReceipt(r)
	}
	return t.checkLocal(mode, r)
}

// entryReceipt 先确认号额没有冻结，再产生与原尝试相同的业务结果。
func (t *entryExecution) entryReceipt(r flow.Receipt) (flow.Receipt, error) {
	frozen, err := t.applyNumber()
	if err != nil {
		return flow.Receipt{}, err
	}
	if frozen {
		return t.checkLocal("CHECK", r)
	}
	r.Outcome, r.ReceiptKey, r.ResultRef = "APPLIED", localAttempt(t.current), fmt.Sprintf("employment:E%d", t.row.ID)
	if t.term != nil {
		r.ResultRef = t.revisionRef()
	}
	return r, nil
}

// checkLocal 仅能查证同库未生效，回查本身绝不建人。
func (t *entryExecution) checkLocal(mode string, r flow.Receipt) (flow.Receipt, error) {
	v := t.current
	if mode != "CHECK" && mode != "SEAL" || !t.openClaim() {
		return flow.Receipt{}, ErrConflict
	}
	r.Sealed, r.EvidenceRef, r.Outcome = true, localAttempt(v), "NOT_APPLIED"
	if mode == "SEAL" {
		r.Outcome = "TERMINATED"
	}
	return r, nil
}

// confirmAttempt 持锁复核登记的投递意图，发生断连时以库内事务结果为准。
func (x *entryExecution) confirmAttempt() bool {
	r := x.row
	applied, err := x.Tx.HcmPerEffect.Query().Where(hcmpereffect.TenantID(r.TenantID), hcmpereffect.RevisionID(r.ID)).Exist(x.ctx)
	if err != nil || applied {
		return false
	}
	events, err := x.Tx.HcmEvent.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.ObjectKey(caseRef(x.record.ID))).All(x.ctx)
	if err != nil {
		return false
	}
	// 同一修订的相同尝试号，外部执行不会写入这个标记。
	for _, event := range events {
		var l workLog
		if json.Unmarshal(event.Details, &l) == nil && l.Revision == x.Value.Number && l.ReasonDigest == localAttempt(x.current) && l.Receipt == "CHECKING" {
			return true
		}
	}
	return false
}
