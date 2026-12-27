// 核准劳务免占从密封发单到到岗共享原单，审批和实际任职不暴露说明。
package server_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// laborCatalog0037 本人核验、审批核看与到岗按三项独立许可办理。
func laborCatalog0037(items []object) []object {
	rows := reviewCatalog0037(slices.Clone(items))
	exec := executionItems(items)
	return append(rows, exec[len(exec)-2:]...)
}

const reason0037 = "已核准的合成劳务免占说明"

// TestPER0037LaborExemption 零编制下正式免占发单仍须留号、核验、审批并亲验。
func TestPER0037LaborExemption(t *testing.T) {
	limit := int64(1)
	x := startFormalWith0037(t, formalOptions0037{Limit: &limit})
	v := x.fillFormal0037(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: reason0037})
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	db, ctx := v.db.Client, v.ctx
	// 零席不等于零号，核看与批准也不能跳步。
	if db.HcmPerSeat.Query().Where(seat.RevisionID(v.d.RevisionID)).ExistX(ctx) || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" {
		t.Fatal("免占仍预留编制或漏留工号")
	}
	v.view(t, x.checker, sent)
	ap := approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))
	x.arrive0037(t, v, ap)
	if db.HcmPerSeat.Query().Where(seat.RevisionID(v.d.RevisionID)).ExistX(ctx) || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("免占到岗未按批准办理")
	}
	rev := db.HcmRevision.GetX(ctx, v.d.RevisionID)
	v.basisLabor0037(t, rev)
}

// basisLabor0037 第七批回查要求受控原因属于实际本人、主岗和原核准依据。
func (v *intake0035) basisLabor0037(t *testing.T, r *ent.HcmRevision) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	seg := db.HcmPerSegment.Query().Where(s.RevisionID(r.ID)).OnlyX(ctx)
	if !seg.SeatExempt || seg.ExemptRef == nil {
		t.Fatal("未保存免占标志及原因")
	}
	secret := db.HcmPerSecret.GetX(ctx, *seg.ExemptRef)
	job := db.HcmPerEmployment.GetX(ctx, seg.EmploymentID)
	if secret.PersonID == nil || *secret.PersonID != job.PersonID || secret.Item != "EXEMPT_REASON" || secret.Cipher == nil {
		t.Fatal("未按本人密封独立原因")
	}
	v.verifyExempt0037(t, job, seg)
	// 依据只存不可读引用，不能夹入工资和说明。
	q := db.HcmPerBasis.Query().Where(b.SegmentID(seg.ID), b.Kind("QUOTA")).OnlyX(ctx)
	var fact object
	ensure(t, json.Unmarshal(q.Facts, &fact))
	_, digest := digestSpec(t, fact)
	if q.Digest != digest || fact["seatExempt"] != true || fact["exemptRef"] != float64(secret.ID) || fact["relation"] != "LABOR" || fact["segmentNo"] != seg.SegmentNo || bytes.Contains(q.Facts, []byte(reason0037)) || bytes.Contains(r.Snapshot, []byte(reason0037)) {
		t.Fatal("免占核准依据不完整或泄露说明")
	}
}

// verifyExempt0037 调动与工资回查读取本次实际落库的同一组依据。
func (v *intake0035) verifyExempt0037(t *testing.T, job *ent.HcmPerEmployment, seg *ent.HcmPerSegment) {
	t.Helper()
	rows := v.db.Client.HcmPerBasis.Query().Where(b.SegmentID(seg.ID)).AllX(v.ctx)
	if !perstore.ExemptBasis(seg, rows) {
		t.Fatal("调动无法辨认原入职核准的免占依据")
	}
	ensure(t, perstore.CheckPayrollBasis(job, seg, rows))
}
