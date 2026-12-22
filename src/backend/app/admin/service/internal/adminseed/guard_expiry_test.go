// 在独立 PostgreSQL 模式中验证首个管理员等待企业锁期间到期的处理。
package adminseed

import (
	"context"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
)

// TestAdminSeedPostgresGuardExpiry 在首个管理员已排队之后结束其成员关系，初始化必须被拒绝。
func TestAdminSeedPostgresGuardExpiry(t *testing.T) {
	f := prepare(t, postgresClient(t))
	ctx, cancel := context.WithTimeout(sysContext(t), 12*time.Second)
	defer cancel()
	// 只锁企业控制行，不修改该行，确保等待方不会因行版本更新而重新计算旧查询。
	holder, err := f.client.Tx(ctx)
	expect(t, err, nil)
	defer cleanup.Finish(holder.Rollback)
	_, err = holder.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(f.tenant.ID))).
		ForUpdate().Only(ctx)
	expect(t, err, nil)
	// 在等待者拿到锁之前结束该成员，验证失败不会产生任何授权记录。
	pid, done := queueSeed(t, ctx, f)
	expireWaitingMember(t, holder, f, pid)
	expect(t, holder.Commit(), nil)
	expect(t, <-done, ErrForbidden)
	expectEmpty(t, f.residue(t))
	expectGuard(t, f, 1)
}

// queueSeed 在另一个真实事务中启动初始化，保留该连接的服务端进程编号作争锁取证。
func queueSeed(t *testing.T, ctx context.Context, f *fixture) (int, <-chan error) {
	t.Helper()
	tx, err := f.client.Tx(ctx)
	expect(t, err, nil)
	// 连接编号只取本次测试的事务，不枚举其他连接。
	pid, err := tx.HcmTenantGuard.Query().Modify(func(q *sql.Selector) { q.SelectExpr(sql.Raw("pg_backend_pid()")) }).Int(ctx)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		// 无论被测逻辑是否误放行，测试事务均回滚后再通知主协程。
		_, result := Create(ctx, tx, f.input())
		if err := tx.Rollback(); err != nil {
			result = err
		}
		done <- result
	}()
	return pid, done
}

// expireWaitingMember 用数据库证据确认当前事务确实挡住了初始化，然后按同一数据库时钟结束成员资格。
func expireWaitingMember(t *testing.T, holder *ent.Tx, f *fixture, pid int) {
	t.Helper()
	// 预留一次本机发起查询的调度窗口，是否发生阻塞以 PostgreSQL 实测为准。
	time.Sleep(400 * time.Millisecond)
	var rows []struct {
		Version int64     // 持锁企业的配置版本
		Stamp   time.Time // 初始化被阻塞期间的数据库时刻
	}
	err := holder.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(f.tenant.ID))).
		Select(hcmtenantguard.FieldVersion).Modify(blockedSeedTime(pid)).Scan(sysContext(t), &rows)
	expect(t, err, nil)
	// 缺少真实等待关系时，不能把一次普通到期判断报告成并发验证。
	if len(rows) != 1 || rows[0].Stamp.IsZero() {
		t.Fatal("未观察到初始化等待企业锁")
	}
	expect(t, holder.Membership.UpdateOneID(f.member.ID).SetEndAt(rows[0].Stamp).Exec(sysContext(t)), nil)
}

// blockedSeedTime 仅当当前持锁事务是指定初始化事务的阻塞者时返回时钟。
func blockedSeedTime(pid int) func(*sql.Selector) {
	return func(q *sql.Selector) {
		// 进程编号使用 Ent 参数绑定，避免将编号拼进 SQL。
		q.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("pg_backend_pid() = ANY(pg_blocking_pids(")
			b.Arg(pid)
			b.WriteString("))")
		}))
		q.AppendSelectAs("clock_timestamp()", "stamp")
	}
}
