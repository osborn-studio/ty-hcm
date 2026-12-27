// 后台维护不能使用请求身份，只有任务本身可以定位待处理的企业和资料。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0019MaintenanceLock 重封必须等本件保存期对应企业的锁，用户请求不得办理。
func TestPER0019MaintenanceLock(t *testing.T) {
	ctx, old, r := editions19(t)
	q := write19(t, ctx, old, []byte("synthetic"))
	blocked21(t, r.DB, ctx, func(c context.Context) error { _, err := r.Reseal(c, q.Ref, 1); return err })
	if _, err := r.Reseal(viewer.WithMember(ctx, 7, 1), q.Ref, 1); err == nil {
		t.Fatal("人员请求可重封")
	}
	// 另一份资料的用途不能替代本件。
	id := r.DB.HcmPerRetention.Query().OnlyIDX(ctx)
	write19(t, ctx, old, []byte("synthetic-other"))
	r.DB.HcmPerRetention.DeleteOneID(id).ExecX(ctx)
	if _, err := r.Reseal(ctx, q.Ref, 1); err == nil {
		t.Fatal("借用其他用途重封")
	}
}

// TestPER0019NoRetirementJob 即使已有后继版本也不能无任务退役。
func TestPER0019NoRetirementJob(t *testing.T) {
	ctx, _, r := editions19(t)
	write19(t, ctx, r, []byte("synthetic-new"))
	plain := SecretRepo{DB: r.DB, Keys: r.Keys}
	if plain.Retire(ctx, "ID", 1, approved19) == nil {
		t.Fatal("未提供任务仍退钥")
	}
}

// TestPER0020NoCleanupJob 未提供真实任务时不得封闭或外删。
func TestPER0020NoCleanupJob(t *testing.T) {
	u, ctx, now := fixture20(t)
	send20(t, ctx, u, []byte("synthetic"))
	*now = now.Add(25 * time.Hour)
	u.Store = SecretRepo{DB: u.Store.DB, Keys: u.Store.Keys}
	if _, err := u.Sweep(ctx, 1, 0); err == nil || u.Store.DB.HcmPerPart.Query().OnlyX(ctx).State != "READY" {
		t.Fatal("未提供任务仍清扫")
	}
}

// TestPER0056MaintenanceLock 保存期必须属于本件，清除守卫在企业锁内运行。
func TestPER0056MaintenanceLock(t *testing.T) {
	f := fixture56(t)
	blocked21(t, f.repo.Store.DB, f.ctx, func(c context.Context) error { _, err := f.repo.Seal(c, f.q.Ref); return err })
	if _, err := f.repo.Seal(viewer.WithMember(f.ctx, 7, 1), f.q.Ref); err == nil {
		t.Fatal("人员请求可清除")
	}
}

// TestPER0056SealOutsideLock 外置载体在没有取得删除互斥时不得进入封闭。
func TestPER0056SealOutsideLock(t *testing.T) {
	f := fixture56(t)
	f.scope.Size = uint64(len(*f.row().Cipher))
	f.row().Update().ClearCipher().SetObjectKey("synthetic").ExecX(f.ctx)
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); err == nil || f.row().EraseState != "OPEN" {
		t.Fatal("未取得外置件互斥即封闭")
	}
}
