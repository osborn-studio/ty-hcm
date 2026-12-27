// 真实主库批次才可在后台领锁，任务和本次业务来源同时核实。
package directory

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0064BatchJob 同一批次只允许系统任务按原使用人、企业及账套办理。
func TestPER0064BatchJob(t *testing.T) {
	ctx, db := data60(t)
	batch64(ctx, db, 1)
	actor := roles.Actor{TenantID: 1, UserID: 1, BookID: 2}
	j := batchJob{ID: 1, Actor: actor}
	if err := lockJob64(ctx, db, j); err != nil {
		t.Fatal(err)
	}
	// 即使批次属实，普通成员也不能作为系统任务取锁。
	if err := lockJob64(viewer.WithMember(t.Context(), 1, 1), db, j); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("办理人冒用任务", err)
	}
	j.Actor.BookID = 3
	if err := lockJob64(ctx, db, j); err == nil {
		t.Fatal("跨账套领锁")
	}
	j.Actor = actor
	j.ID = 2
	if err := lockJob64(ctx, db, j); err == nil {
		t.Fatal("不存在的任务")
	}
}

// batch64 只造已受理记录，未产生文件。
func batch64(ctx context.Context, db *ent.Client, id int64) {
	db.HcmPerBatch.Create().SetID(id).SetTenantID(1).SetBookID(2).SetKind("EXPORT").SetOwnerID(1).SetBindingID(1).
		SetCommandID(id).SetScopeDigest(orgDigest(id)).SetSnapshotVersion(1).SetCriteria([]byte("{}")).SetDigest(orgDigest("文件", id)).
		SetState("RECEIVED").SetCreatedAt(time.Now()).SetExpiresAt(time.Now().Add(time.Hour)).ExecX(ctx)
}

// lockJob64 只核验锁与库时钟，不处理文件。
func lockJob64(ctx context.Context, db *ent.Client, j batchJob) error {
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		v, e := j.lock(ctx, tx)
		if e != nil {
			return e
		}
		if v.Now.IsZero() || v.Guard <= 0 {
			return roles.ErrConflict
		}
		return nil
	}).Err
}
