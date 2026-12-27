// 通过真实业务变更和另一个经办事务验证企业控制行的先后顺序。
package server_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// linkWorker 新经办账号只在隔离测试库使用，避免两笔事务先在相同账号处等待。
type linkWorker struct {
	*jobWait0010
	actor roles.Actor // 独立经办人
}

// linkSession 接收同步信号后通过另一条连接申请平台锁。
func linkSession(ctx context.Context, db *ent.Client) linkWorker {
	u := db.User.Create().SetTenantID(1).SetUsername("link-worker").SetRealname("合成人员").SetStatus("NORMAL").SaveX(ctx)
	db.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(ctx)
	w := &jobWait0010{db: db, start: make(chan struct{}), arrive: make(chan struct{})}
	return linkWorker{w, roles.Actor{TenantID: 1, UserID: u.ID}}
}

// operate 在取得企业锁后才能检查或更新实际业务行。
func (w linkWorker) operate(ctx context.Context, op func(context.Context, *ent.Tx) error) error {
	ctx = context.WithValue(ctx, w.jobWait0010, true)
	return roles.AttemptTransaction(ctx, w.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, w.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return op(ctx, tx)
	}).Err
}

// afterPerson 真实合并或创建人员时才让第二条连接进入企业锁。
func (w linkWorker) afterPerson(ctx context.Context, op func(context.Context, *ent.Tx) error) <-chan error {
	w.observe()
	done := make(chan error, 1)
	go func() {
		if err := untilLock0010(ctx, w.start); err != nil {
			done <- err
			return
		}
		done <- w.operate(ctx, op)
	}()
	return done
}

// TestPER0030ClaimMerge 合并前拒绝异主，合并事务持锁期间启动的认领只能看到新归属。
func TestPER0030ClaimMerge(t *testing.T) {
	a, pair := mergePair(t)
	approved := a.resolveApproval(t, a.resolutionSource(t, "MERGE", pair))
	q := pendingAction(t, a.reader, entryAction(approved, "DISPATCH"))
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 25*time.Second)
	defer cancel()
	w := linkSession(ctx, a.db.Client)
	to := w.db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0008")).OnlyX(ctx)
	claim := rosterClaim0030(to)
	if err := w.operate(ctx, claim); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("合并前允许异主", err)
	}
	// 两笔原件并发核实，失败方不能留下认领。
	done := w.afterPerson(ctx, claim)
	got := a.reader.call(t, approvalPath+"change", q, 200)
	ensure(t, <-done)
	if got["execution"] != "APPLIED" || w.db.HcmPerStaffOwner.Query().OnlyX(ctx).SubjectKey != to.PersonKey {
		t.Fatal("未按新归属认领")
	}
}

// rosterClaim0030 原号归并前登记在另一份档案下。
func rosterClaim0030(to *ent.HcmPerPerson) func(context.Context, *ent.Tx) error {
	claim := data.RosterClaim{TenantID: 1, Company: "co1", Subject: to.PersonKey, Number: "0007", RevisionID: to.RevisionID, Proof: "roster",
		Period: orgfacts.Period{From: "2022-02-01", Until: "2023-01-01"}, PreparedBy: "hr1", CheckedBy: "hr2", Verified: true}
	return func(ctx context.Context, tx *ent.Tx) error {
		_, err := data.ClaimRosterOwner(ctx, tx, claim)
		return err
	}
}

// seatDocument0032 从已核准的数据库记录取企业、账套和修订。
func seatDocument0032(r *ent.HcmRevision) data.SeatDocument {
	return data.SeatDocument{TenantID: r.TenantID, BookID: r.BookID, CaseID: r.CaseID, RevisionID: r.ID}
}

// TestPER0032OnboardReturn 旧到岗先持有控制行，退回只能看到已转实的席位。
func TestPER0032OnboardReturn(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	q := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 25*time.Second)
	defer cancel()
	w := linkSession(ctx, a.db.Client)
	doc := seatDocument0032(w.db.HcmRevision.Query().OnlyX(ctx))
	// 在旧执行已持有人员锁时请求退席。
	done := w.afterPerson(ctx, func(c context.Context, tx *ent.Tx) error {
		return doc.Release(c, tx, data.SeatRelease{Reason: "CANCEL", Proof: "cancel", At: time.Now()})
	})
	got := a.reader.call(t, approvalPath+"change", q, 200)
	if err := <-done; !errors.Is(err, orgfacts.ErrConflict) || got["execution"] != "APPLIED" {
		t.Fatal("旧到岗与退席未串行", err, got["execution"])
	}
	verifyOnboard(t, a)
}
