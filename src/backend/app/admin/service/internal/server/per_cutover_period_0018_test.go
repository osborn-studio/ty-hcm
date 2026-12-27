// 切换后的旧批准不得越过新期间锁，按真实受理和投递两笔事务验证。
package server_test

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// legacyMove18 用未登记的转正批准跨过停写切换，原核算依据始终允许。
func legacyMove18(t *testing.T) *closing0017 {
	t.Helper()
	a := termsSetup(t)
	a.allowPeriod(t, "", "")
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	a.publishTerms(t)
	ready := a.termApproved(t, q)
	cutover18(t, a.approvalEnv)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("term")).OnlyX(ctx)
	// 排除新登记单误入旧分支，并确认切换本身没有挡住合法办理。
	if db.HcmPerDocket.Query().ExistX(ctx) {
		t.Fatal("旧转正已有登记")
	}
	a.reader.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 200)
	return &closing0017{termEnv: a, row: r, ready: ready}
}

// TestPER0018OldPeriod 预览后启锁时，原签名和重新预览都不得取得执行权。
func TestPER0018OldPeriod(t *testing.T) {
	a := legacyMove18(t)
	q := pendingAction(t, a.reader, entryAction(a.ready, "DISPATCH"))
	a.lock(t)
	a.reader.call(t, approvalPath+"change", q, 409)
	a.reader.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.AttemptNo != 0 || e.State != "READY" {
		t.Fatal("切换后越锁取得执行权")
	}
	a.statusAt(t, 0, "PROBATION")
}

// TestPER0018OldDelivery 受理已提交后、实际投递前出现的锁也必须阻断写入。
func TestPER0018OldDelivery(t *testing.T) {
	a := legacyMove18(t)
	injectPER0010Commit(a.db.Client, func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if err := next.Commit(ctx, tx); err != nil {
				return err
			}
			// 后继投递事务必须看见新锁。
			a.lock(t)
			return nil
		})
	})
	got := approvalConfirm(t, a.reader, entryAction(a.ready, "DISPATCH"))
	if got["execution"] != "CHECKING" {
		t.Fatal("受理后启锁仍改写了原期间", got["execution"])
	}
	a.statusAt(t, 0, "PROBATION")
}

// TestPER0018OldCorrection 独立纠错不是任职异动，切换后无锁时仍能按原批准收尾。
func TestPER0018OldCorrection(t *testing.T) {
	a := resolutionSetup(t)
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	ready := a.resolveApproval(t, a.resolutionSource(t, "NUMBER", resolutionNumber()))
	cutover18(t, a.approvalEnv)
	q := entryAction(ready, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	if got["execution"] != "APPLIED" || a.db.Client.HcmPerResolution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("切换误拦无锁的旧纠错或重复采用")
	}
}
