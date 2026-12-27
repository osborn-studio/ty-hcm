// 导出读取方只能使用本次成功取得的人员锁，不接受复用其他事务、账号或批次的依据。
package roles

import (
	"context"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0064PersonnelHeld 验证账号归属与事务边界，读操作不能把企业共享锁当作办理锁。
func TestPER0064PersonnelHeld(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := s.client.Tx(ctx)
	expect(t, err, nil)
	if HoldsPersonnel(tx, a, 1) {
		t.Fatal("尚未取得人员锁")
	}
	_, err = LockPersonnel(ctx, tx, a, AccountOperation{})
	expect(t, err, nil)
	// 查锁不能借给另一位经办人或选择的账套。
	other, book := a, a
	other.UserID++
	book.BookID++
	if !HoldsPersonnel(tx, a, 1) || HoldsPersonnel(tx, other, 1) || HoldsPersonnel(tx, book, 1) {
		t.Fatal("人员锁与本次身份不符")
	}
	expect(t, tx.Commit(), nil)
	if HoldsPersonnel(tx, a, 1) {
		t.Fatal("提交后仍能复用人员锁")
	}
}

// TestPER0064BatchHeld 同企业不同导出批次、未参与取锁的账号不得沿用后台锁。
func TestPER0064BatchHeld(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := s.client.HcmPerBatch.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetOwnerID(int64(a.UserID)).
		SetBindingID(1).SetKind("EXPORT").SetCommandID(1).SetScopeDigest(strings.Repeat("a", 64)).
		SetSnapshotVersion(1).SetCriteria([]byte("{}")).SetState("RECEIVED").SetExpiresAt(time.Now().Add(time.Hour)).SetDigest(strings.Repeat("b", 64)).SaveX(ctx)
	tx, err := s.client.Tx(ctx)
	expect(t, err, nil)
	_, err = LockPersonnelJob(ctx, tx, b, func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{a.UserID}, nil })
	expect(t, err, nil)
	// 后台只授权已登记任务的原账号。
	other := a
	other.UserID++
	if !HoldsPersonnel(tx, a, b.ID) || HoldsPersonnel(tx, a, b.ID+1) || HoldsPersonnel(tx, other, b.ID) {
		t.Fatal("后台人员锁未绑定原批及账号")
	}
	expect(t, tx.Rollback(), nil)
	if HoldsPersonnel(tx, a, b.ID) {
		t.Fatal("回滚后仍能复用人员锁")
	}
}
