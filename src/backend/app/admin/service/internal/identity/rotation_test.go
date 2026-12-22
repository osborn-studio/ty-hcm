// 续期与账号停用必须在同一身份版本上确定先后顺序。
package identity

import (
	"context"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestRefreshDuringChange 账号版本已由另一事务加锁推进，不允许在提交前偷偷签发旧令牌。
func TestRefreshDuringChange(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未提供隔离 PostgreSQL 库")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	if err != nil {
		t.Fatal("无法创建隔离模式")
	}
	defer db.Close()
	expect(t, db.Prepare(t.Context()), nil)
	f := postgresAccount(t, db)
	tok := f.login(t)
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	defer cleanup.Finish(tx.Rollback)
	tx.HcmAccountEpoch.Update().AddVersion(1).SetInvalidatedAt(time.Now()).ExecX(f.ctx)
	waitForRotation(t, f, tx, tok)
}

// waitForRotation 先确认请求已进入真实版本读取，避免把尚未调度的协程当成阻塞。
func waitForRotation(t *testing.T, f fixture, tx *ent.Tx, tok Tokens) {
	seen := make(chan struct{}, 2)
	f.db.HcmAccountEpoch.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			select {
			case seen <- struct{}{}:
			default:
			}
			return next.Query(ctx, q)
		})
	}))
	done := make(chan error, 1)
	go func() {
		_, err := f.manager.Refresh(f.ctx, tok.Refresh)
		done <- err
	}()
	verifyBlocked(t, tx, seen, done)
}

// verifyBlocked 锁释放后必须拒绝失效的旧会话，续期不能成功。
func verifyBlocked(t *testing.T, tx *ent.Tx, seen <-chan struct{}, done <-chan error) {
	select {
	case <-seen:
	case <-time.After(8 * time.Second):
		t.Fatal("续期未读取账号版本")
	}
	select {
	case unexpected := <-done:
		t.Fatalf("写事务尚未结束，续期已经完成，错误类型 %T", unexpected)
	case <-time.After(500 * time.Millisecond):
	}
	expect(t, tx.Commit(), nil)
	select {
	case err := <-done:
		expect(t, err, ErrUnauthenticated)
	case <-time.After(8 * time.Second):
		t.Fatal("身份核验未在写事务完成后返回")
	}
}
