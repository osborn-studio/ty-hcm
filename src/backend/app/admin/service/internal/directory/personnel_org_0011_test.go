// 未建档单据按当前修订和真实执行凭据判断，阶段显示名称不决定是否办结。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0011DocketState 办结依据必须与同企业账套的当前原单及修订一致。
func TestPER0011DocketState(t *testing.T) {
	row := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 3, RevisionID: 4}
	c := &ent.HcmCase{ID: 3, TenantID: 1, BookID: 2, CurrentNo: 5, BusinessCode: "PER"}
	r := &ent.HcmRevision{ID: 4, TenantID: 1, BookID: 2, CaseID: 3, RevisionNo: 5}
	for _, state := range []string{"DRAFT", "PENDING", "RETURNED", "WITHDRAWN", "BLOCKED", "APPROVED", "MISSING", "VOID"} {
		r.ApprovalState = state
		if docketFinished(row, c, r, nil) != (state == "VOID") {
			t.Errorf("无执行回执时未正确识别修订状态 %s", state)
		}
	}
	docketMismatches(t, row, c, r)
	r.ApprovalState = "APPROVED"
	docketReceipts(t, row, c, r)
}

// docketMismatches 不能用别账套作废记录、旧修订或不存在的原单越过影响检查。
func docketMismatches(t *testing.T, row *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision) {
	t.Helper()
	if docketFinished(row, nil, r, nil) || docketFinished(row, c, nil, nil) {
		t.Fatal("缺少原单或修订仍通过")
	}
	other := *c
	other.BookID++
	stale := *r
	stale.RevisionNo--
	if docketFinished(row, &other, r, nil) || docketFinished(row, c, &stale, nil) {
		t.Fatal("串账或过期修订仍通过")
	}
}

// docketReceipts 执行中、终态凭据不全及错账都须继续保护。
func docketReceipts(t *testing.T, row *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision) {
	t.Helper()
	now := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	proof := "approved"
	e := &ent.HcmExecution{TenantID: 1, BookID: 2, RevisionID: r.ID, State: "APPLIED", FinishedAt: &now, ReceiptKey: &proof}
	if docketFinished(row, c, r, e) {
		t.Fatal("缺事实引用却判断生效")
	}
	e.ResultRef = &proof
	if !docketFinished(row, c, r, e) {
		t.Fatal("有效生效回执仍阻断")
	}
	docketTermination(t, row, c, r)
}

// docketTermination 终止须有可核的封止依据。
func docketTermination(t *testing.T, row *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision) {
	t.Helper()
	now := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	proof := "approved"
	e := &ent.HcmExecution{TenantID: 1, BookID: 2, RevisionID: r.ID, State: "TERMINATED", FinishedAt: &now}
	// 仅有终态和结束时间不足以证明可以解除组织限制。
	if docketFinished(row, c, r, e) {
		t.Fatal("无封止依据却判断终止")
	}
	// 补齐当前账套证据后才应放行。
	e.EvidenceRef = &proof
	if !docketFinished(row, c, r, e) {
		t.Fatal("有据终止仍阻断")
	}
	// 其他账套的证明不能关闭本单。
	e.BookID++
	if docketFinished(row, c, r, e) {
		t.Fatal("串账终止仍通过")
	}
}
