// 关联改期只按父修订复核不可变安排，不要求新提交人重持原上传凭据。
package directory

import (
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// dateDigest 父修订、原岗位和新增日期间共同冻结，不重做原入职审批。
func (t *approvalTicket) dateDigest(version int64) (string, error) {
	parent, seat, err := t.dateParent()
	if err != nil {
		return "", err
	}
	p := t.body
	if parent.SourceSystem != p.SourceSystem || !dateSameOriginal(parent, p.entryPayload) || seat.Arrival != parent.Data.GetArrivalDate() {
		return "", ErrConflict
	}
	// 连续改期只对当前未封代补差，原冻结安排仍取原批准。
	root, err := t.dateRoot()
	if err != nil {
		return "", err
	}
	seat.Arrival = root.Instr.EffectiveDay.Format(time.DateOnly)
	t.seat = seat
	return orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, p.entryPayload, p.SourceSystem, seat), nil
}

// dateParent 原单已批修订不可改，也不接受其他根或草稿充当父版。
func (t *approvalTicket) dateParent() (approvalPayload, perstore.SeatProof, error) {
	var parent approvalPayload
	var frozen struct{ Seat perstore.SeatProof }
	d := t.owners.docket
	if d.ParentRevisionID == nil {
		return parent, frozen.Seat, ErrConflict
	}
	row, err := t.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(d.TenantID), hcmrevision.BookID(d.BookID),
		hcmrevision.ID(*d.ParentRevisionID), hcmrevision.CaseID(d.RootCaseID), hcmrevision.ApprovalState("APPROVED")).Only(t.ctx)
	if err != nil || json.Unmarshal(row.Payload, &parent) != nil || json.Unmarshal(row.Snapshot, &frozen) != nil {
		return approvalPayload{}, frozen.Seat, ErrConflict
	}
	return parent, frozen.Seat, nil
}

// dateSameOriginal 只有日期、段号和占用来源可随关联单变化，其余安排逐项相同。
func dateSameOriginal(parent approvalPayload, child entryPayload) bool {
	a, b := parent.Data, child.Data
	if a == nil || b == nil || parent.Store != child.Store || parent.Object != child.Object ||
		parent.Key != child.Key || parent.Version != child.Version || parent.Digest != child.Digest {
		return false
	}
	return a.GetEmployerKey() == b.GetEmployerKey() && a.GetRelation() == b.GetRelation() && a.GetWorksiteKey() == b.GetWorksiteKey() &&
		a.GetPositionKey() == b.GetPositionKey() && a.GetPayGroup() == b.GetPayGroup() && a.GetQuotaKey() == b.GetQuotaKey() &&
		a.GetStaffNo() == b.GetStaffNo() && a.GetNote() == b.GetNote()
}
