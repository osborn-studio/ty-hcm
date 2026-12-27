// 同一入职批准正文应同时约束任职免占标志、受控说明和正文标识。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0065ProofEntry 从真实入职预览读取整组原件，只改读入内存的副本。
func TestPER0065ProofEntry(t *testing.T) {
	a, spec := livePayrollRoster(t)
	checkPayrollReply(t, a, spec, payrollPreview(t, a.reader, payrollQuery(spec), 200))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	job, seg := db.HcmPerEmployment.Query().OnlyX(ctx), db.HcmPerSegment.Query().OnlyX(ctx)
	rows := db.HcmPerBasis.Query().AllX(ctx)
	ensure(t, perstore.CheckPayrollBasis(job, seg, rows))
	// 非免占正文不得为免占任职背书。校验失败不能写回正式表。
	changed := *seg
	ref := int64(999)
	changed.SeatExempt, changed.ExemptRef = true, &ref
	if perstore.CheckPayrollBasis(job, &changed, rows) == nil {
		t.Error("普通入职依据被用于免占任职")
	}
	rejectUnknown65(t, job, seg, rows)
}

// rejectUnknown65 即使重算整组摘要，未知字段也不能进入批准件。
func rejectUnknown65(t *testing.T, job *ent.HcmPerEmployment, seg *ent.HcmPerSegment, rows []*ent.HcmPerBasis) {
	t.Helper()
	for _, row := range rows {
		var body object
		ensure(t, json.Unmarshal(row.Facts, &body))
		body["unapprovedField"] = true
		row.Facts, row.Digest = digestSpec(t, body)
	}
	if perstore.CheckPayrollBasis(job, seg, rows) == nil {
		t.Fatal("未知字段被接受")
	}
}
