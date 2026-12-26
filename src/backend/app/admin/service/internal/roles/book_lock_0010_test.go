// 两个真实选账入口复用同一账号、企业和绑定，分别用独立连接观测加锁顺序。
package roles

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010BookLockOrder 两个账套都必须在取得企业锁之前锁账号，在其后锁绑定。
func TestPER0010BookLockOrder(t *testing.T) {
	s, a := postgresStore(t)
	other := scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	ctx := viewer.NewSystemViewerContext(t.Context())
	user := int64(a.UserID)
	// 补足初始账号的合成绑定，不改已有绑定。
	if !s.client.HcmPersonBinding.Query().Where(b.UserID(user), b.EndedAtIsNil()).ExistX(ctx) {
		s.client.HcmPersonBinding.Create().SetUserID(user).SetPersonKey("synthetic").SetEvidenceRef("approved").SetBoundAt(time.Now().UTC()).ExecX(ctx)
	}
	// 先确认账号行真实存在，避免以查空冒充被锁。
	s.client.HcmAccountEpoch.GetX(ctx, user)
	probe := &bookLockProbe{db: s.client, user: user, tenant: int64(a.TenantID)}
	s.client.HcmTenantGuard.Intercept(probe.beforeGuard(t))
	// 用两个有效选择分别验证相同的锁序。
	a.SelectionEnabled, a.Choice = true, bookChoice(a.BookID)
	probe.check(t, s, a)
	a.BookID, a.Choice = other, bookChoice(other)
	probe.check(t, s, a)
}

// bookLockProbe 在每笔事务进入企业锁前观察一次，忽略取时及探测自身的查询。
type bookLockProbe struct {
	db       *ent.Client // 独立连接池。
	user     int64       // 当前账号。
	tenant   int64       // 两个账套共用的企业。
	observed atomic.Bool // 已观察过本次加锁。
}

// beforeGuard 确认账号已被占有且绑定尚可由另一事务锁定。
func (p *bookLockProbe) beforeGuard(t *testing.T) ent.Interceptor {
	ctx := viewer.NewSystemViewerContext(t.Context())
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			// 只观察原事务首次查询企业控制行时的锁集合。
			if !p.observed.Swap(true) {
				skip := sql.WithLockAction(sql.SkipLocked)
				accounts := p.db.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(p.user)).ForUpdate(skip).AllX(ctx)
				bindings := p.db.HcmPersonBinding.Query().Where(b.UserID(p.user), b.EndedAtIsNil()).ForUpdate(skip).AllX(ctx)
				// 跳过被锁的账号后应仍能取得当前绑定。
				if len(accounts) != 0 || len(bindings) != 1 {
					t.Error("企业锁前未独占账号或已抢先锁定绑定")
				}
			}
			return next.Query(c, q)
		})
	})
}

// check 业务回调开始时验证同一企业锁及绑定锁都没有提前释放。
func (p *bookLockProbe) check(t *testing.T, s *Store, a Actor) {
	t.Helper()
	p.observed.Store(false)
	var called bool
	outcome := s.TryWork(t.Context(), a, AccountOperation{Write: true, Run: func(ctx context.Context, _ *ent.Tx, _ AccountSnapshot) error {
		called = true
		// 独立连接此时不能再取得企业行或绑定。
		skip := sql.WithLockAction(sql.SkipLocked)
		guards := p.db.HcmTenantGuard.Query().Where(hcmtenantguard.ID(p.tenant)).ForUpdate(skip).AllX(ctx)
		bindings := p.db.HcmPersonBinding.Query().Where(b.UserID(p.user), b.EndedAtIsNil()).ForUpdate(skip).AllX(ctx)
		if len(guards) != 0 || len(bindings) != 0 {
			t.Error("业务回调未持有企业与绑定锁")
		}
		return nil
	}})
	// 两处探测都必须实际执行，提前返回也算失败。
	if outcome.Err != nil || !called || !p.observed.Load() {
		t.Fatalf("账套 %d 未完成锁内复核 %v", a.BookID, outcome.Err)
	}
}
