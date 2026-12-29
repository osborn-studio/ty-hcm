// 资料权限变更仍应保护在审、待到岗和没有可靠结束依据的单据。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERPage0005FieldCancellation 只有当前原单的入职取消可以保留未送审修订。
func TestPERPage0005FieldCancellation(t *testing.T) {
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 3, RootCaseID: 3, RevisionID: 4, Kind: "ENTRY", Stage: "CANCELLED"}
	c := &ent.HcmCase{TenantID: 1, BookID: 2, ID: 3, CurrentNo: 1, BusinessCode: "PER"}
	r := &ent.HcmRevision{TenantID: 1, BookID: 2, CaseID: 3, ID: 4, RevisionNo: 1, FormKey: "entry", ApprovalState: "DRAFT"}
	require.True(t, fieldDocketFinished(d, c, r, nil))
	for _, s := range []string{"PENDING", "APPROVED", "RETURNED", "WITHDRAWN", "BLOCKED"} {
		r.ApprovalState = s
		require.False(t, fieldDocketFinished(d, c, r, nil), s)
	}
	// 串账、旧修订、其他业务草稿不能仅凭取消标记跳过。
	r.ApprovalState = "DRAFT"
	c.CurrentNo++
	require.False(t, fieldDocketFinished(d, c, r, nil))
	c.CurrentNo--
	d.Kind = "EXIT"
	require.False(t, fieldDocketFinished(d, c, r, nil))
	r.ApprovalState = "VOID"
	require.True(t, fieldDocketFinished(d, c, r, nil))
}

// TestPERPage0005FieldExecution 确认未入职、批准后取消及异常终止共用封止依据，成功办结须有实际回执。
func TestPERPage0005FieldExecution(t *testing.T) {
	c := &ent.HcmCase{TenantID: 1, BookID: 2, ID: 3, CurrentNo: 1, BusinessCode: "PER"}
	r := &ent.HcmRevision{TenantID: 1, BookID: 2, CaseID: 3, ID: 4, RevisionNo: 1, ApprovalState: "APPROVED"}
	now, proof := time.Now().UTC(), "synthetic"
	for _, kind := range []string{"ENTRY", "MOVE", "EXIT"} {
		d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 3, RevisionID: 4, Kind: kind, Stage: "TERMINATED"}
		e := &ent.HcmExecution{TenantID: 1, BookID: 2, RevisionID: 4, State: "READY"}
		require.False(t, fieldDocketFinished(d, c, r, e))
		// 确认未入职的登记另记 CANCELLED，结论仍取实际执行。
		if kind == "ENTRY" {
			d.Stage = "CANCELLED"
		}
		e.State, e.FinishedAt = "TERMINATED", &now
		require.False(t, fieldDocketFinished(d, c, r, e))
		e.EvidenceRef = &proof
		require.True(t, fieldDocketFinished(d, c, r, e))
		e.State, e.ResultRef, e.ReceiptKey = "APPLIED", &proof, &proof
		require.True(t, fieldDocketFinished(d, c, r, e))
	}
}
