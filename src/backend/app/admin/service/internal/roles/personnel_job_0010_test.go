// 导出清理没有登录人，用已登记的受控产物定位企业。这里只核任务身份与取锁，不做文件操作。
package roles

import (
	"context"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010JobArtifact 查键两次，关联账号变化必须整笔撤销。伪造企业或已消失产物不授锁。
func TestPER0010JobArtifact(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := s.client.HcmPerArtifact.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetBatchID(1).
		SetKind("ROSTER").SetFileID(1).SetFileVersion("1").SetDigest(strings.Repeat("a", 64)).
		SetManifest([]byte("{}")).SetState("READY").SaveX(ctx)
	var calls int
	// 后台发现的关联账号也不能在企业行之后补锁。
	result := AttemptTransaction(ctx, s.client, func(tx *ent.Tx) error {
		_, err := LockPersonnelJob(ctx, tx, row, func(context.Context, *ent.Tx) ([]uint32, error) {
			calls++
			return []uint32{a.UserID + uint32(calls-1)}, nil
		})
		return err
	})
	if calls != 2 || !result.Retryable() {
		t.Fatal("后台没有按锁后集合回滚", result)
	}
	checkArtifact0010(t, s, row)
}

// checkArtifact0010 使用存在的另一企业，不能把企业不存在当成越界检查。
func checkArtifact0010(t *testing.T, s *Store, row *ent.HcmPerArtifact) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	other := makeActor(t, s)
	tx, err := s.client.Tx(ctx)
	expect(t, err, nil)
	_, err = LockPersonnelJob(ctx, tx, row, nil)
	expect(t, err, nil)
	fake := *row
	fake.TenantID = int64(other.TenantID)
	_, err = LockPersonnelJob(ctx, tx, &fake, nil)
	expect(t, err, ErrForbidden)
	// 只有真实仍存在的受控产物才可使用。
	tx.HcmPerArtifact.DeleteOneID(row.ID).ExecX(ctx)
	_, err = LockPersonnelJob(ctx, tx, row, nil)
	expect(t, err, ErrForbidden)
	expect(t, tx.Rollback(), nil)
}
