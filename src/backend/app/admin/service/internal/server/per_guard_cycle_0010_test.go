// 用真实 PostgreSQL 等待环验证目录模式和按企业、人员顺序加锁的写事务。
package server_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010DirectoryMergeCycle 目录事务在登记审计前进入合并所用的人员锁。另一条连接先拿企业，再核同一人。
func TestPER0010DirectoryMergeCycle(t *testing.T) {
	f := directoryFixture(t)
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 15*time.Second)
	defer cancel()
	p := cyclePerson0010(t, f, ctx)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	probe := &mergeProbe0010{db: f.db.Client, person: p.ID}
	f.db.Client.DirectoryChange.Use(probe.onDirectory(ctx))
	// 即使外层有界重试成功，也不允许掩盖底层死锁。
	defer func() {
		if probe.deadlock.Load() {
			t.Error("两条真实连接触发 SQLSTATE 40P01")
		}
	}()
	f.call(t, "org-units", directoryInput0010(), 200)
	if !probe.checked.Load() || probe.deadlock.Load() {
		t.Fatal("先人员后企业与另一连接形成 40P01 或未核实顺序")
	}
}

// cyclePerson0010 单独建立业务绑定，保持目录管理员的登录身份不变。
func cyclePerson0010(t *testing.T, f *fixture, ctx context.Context) *ent.HcmPerPerson {
	t.Helper()
	m := &matchEnv{fixture: f, book: f.db.Client.HcmBook.Query().OnlyX(ctx)}
	if !f.db.Client.HcmPersonBinding.Query().ExistX(ctx) {
		db := f.db.Client
		user := db.User.Create().SetTenantID(1).SetUsername("cycle-worker").SetRealname("合成人员").SetStatus("NORMAL").SaveX(ctx)
		db.HcmAccountEpoch.Create().SetID(int64(user.ID)).ExecX(ctx)
		db.HcmPersonBinding.Create().SetUserID(int64(user.ID)).SetPersonKey("m1").SetBoundAt(time.Now().UTC()).SetEvidenceRef("synthetic").ExecX(ctx)
	}
	return m.matchPerson(t, m.book.ID, "P0301", "f")
}

// mergeProbe0010 两条真实连接只在隔离模式持有测试数据，不依赖延时猜测先后。
type mergeProbe0010 struct {
	db       *ent.Client // 当前模式。
	person   int64       // 双方核对的同一档案。
	checked  atomic.Bool // 本轮实际进入。
	deadlock atomic.Bool // 任一方出现死锁都不能被重试掩盖。
}

// onDirectory 在真实目录事务使用与合并一致的人员排他锁和最终企业版本更新。
func (p *mergeProbe0010) onDirectory(ctx context.Context) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			tx, err := mu.(*ent.DirectoryChangeMutation).Tx()
			if err != nil {
				return nil, err
			}
			if err = p.inspect(ctx, tx); err != nil {
				return nil, err
			}
			return next.Mutate(c, mu)
		})
	}
}

// inspect 新顺序下另一连接必须跳过企业行。仅旧顺序能进入互等路径，数据库真实返回 40P01。
func (p *mergeProbe0010) inspect(ctx context.Context, first *ent.Tx) error {
	other, err := p.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer cleanup.Finish(other.Rollback)
	skip := sql.WithLockAction(sql.SkipLocked)
	ids, err := other.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).ForUpdate(skip).IDs(ctx)
	if err != nil {
		return err
	}
	// 合并事务尚未锁住人员时，企业行归属已经确定。
	if err = p.lockPerson(ctx, first); err != nil {
		return err
	}
	p.checked.Store(true)
	if len(ids) > 0 {
		return p.cycle(ctx, first, other)
	}
	return first.HcmTenantGuard.UpdateOneID(1).AddVersion(1).Exec(ctx)
}

// lockPerson 实际申请目标档案的排他锁。
func (p *mergeProbe0010) lockPerson(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.HcmPerPerson.Query().Where(hcmperperson.ID(p.person)).ForUpdate().OnlyID(ctx)
	return err
}

// cycle 两笔事务各持有一把锁再请求对方的行。检测到受害者后 PostgreSQL 自动释放其行锁。
func (p *mergeProbe0010) cycle(ctx context.Context, first, other *ent.Tx) error {
	result := make(chan error, 1)
	go func() { result <- p.lockPerson(ctx, other) }()
	err := first.HcmTenantGuard.UpdateOneID(1).AddVersion(1).Exec(ctx)
	peer := <-result
	var state interface{ SQLState() string }
	if errors.As(errors.Join(err, peer), &state) && state.SQLState() == "40P01" {
		p.deadlock.Store(true)
	}
	return err
}
