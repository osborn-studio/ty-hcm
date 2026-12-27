// 自管事务必须先取得公共锁。隔离企业使用独立连接模拟平台正在撤权。
package data

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// blocked21 阻塞企业控制行，业务回调不得提前执行。
func blocked21(t *testing.T, db *ent.Client, ctx context.Context, run func(context.Context) error) {
	t.Helper()
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 独立事务在同一行上排队，超时必须退出。
	tx.HcmTenantGuard.Query().ForUpdate().OnlyX(ctx)
	limited, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err = run(limited); err == nil || limited.Err() == nil {
		t.Fatal("未等待企业锁即返回")
	}
}

// TestPER0019ReadLock 读普通资料前锁住企业和当前账号。
func TestPER0019ReadLock(t *testing.T) {
	ctx, r, _ := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic"))
	r.Authorize = func(context.Context, *ent.Tx, SecretRead) (string, error) {
		t.Fatal("未取锁即验权")
		return "", nil
	}
	blocked21(t, r.DB, ctx, func(c context.Context) error { _, err := r.Read(c, q); return err })
}

// TestPER0020UploadLock 在执行业务守卫前取得统一锁。
func TestPER0020UploadLock(t *testing.T) {
	u, ctx, _ := fixture20(t)
	u.Guard = func(context.Context, *ent.Tx, UploadPlan) error {
		t.Fatal("未取锁即进入上传守卫")
		return nil
	}
	blocked21(t, u.Store.DB, ctx, func(c context.Context) error { _, err := u.Begin(c, plan20([]byte("synthetic"))); return err })
}

// TestPER0021ViewLock 失败审计与核看都需要企业锁，撤权不能阻止记录已授权的失败。
func TestPER0021ViewLock(t *testing.T) {
	f := originals21(t)
	ticket := f.start(t, 0)
	f.repo.Revision = func(context.Context, *ent.Tx, per.ViewRequest) (per.OriginalSet, error) {
		t.Fatal("未取锁即锁修订")
		return per.OriginalSet{}, nil
	}
	blocked21(t, f.repo.Store.DB, f.ctx, func(c context.Context) error { _, err := f.repo.Start(c, ticket.Request); return err })
	blocked21(t, f.repo.Store.DB, f.ctx, func(c context.Context) error { return f.repo.Failed(c, ticket) })
	if f.repo.Failed(f.ctx, ticket) != nil {
		t.Fatal("无法记录传输中断")
	}
}

// TestPER0020OutsideLock 分块收齐后到就绪、合件前须先拿到存储删除互斥。
func TestPER0020OutsideLock(t *testing.T) {
	u, ctx, _ := fixture20(t)
	raw := image21(t, "png")
	p := plan20(raw)
	begin20(t, ctx, u, p)
	missing := u
	missing.Store.Jobs.WithParts = nil
	if _, err := missing.Receive(ctx, part20(p, 1, raw)); err == nil {
		t.Fatal("未取删除互斥即落盘")
	}
	// 重新受理后不能无互斥合件。
	if _, err := u.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := missing.Attach(ctx, p, adopt20()); err == nil {
		t.Fatal("未取删除互斥即合件")
	}
}

// TestPER0021ChangedDependencies 账号不变时，也不能复用换绑前的依赖。
func TestPER0021ChangedDependencies(t *testing.T) {
	ctx, r, _ := editions19(t)
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	k := materialKeys{actor: r.Session, target: materialTarget{tenant: 1, book: 2, user: 7, binding: 9}}
	if _, err = k.discover(ctx, tx); err != nil {
		t.Fatal(err)
	}
	r.DB.HcmPersonBinding.UpdateOneID(9).AddVersion(1).ExecX(ctx)
	if _, err = k.discover(ctx, tx); !errors.Is(err, roles.ErrWorkSetChanged) {
		t.Fatal("未发现绑定代次变化")
	}
}
