// 判断一个账号是不是系统管理员：与管理时段同一规则，口令和锁定不影响结果。
package adminscope_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// manages 当前账号是不是系统管理员。
func (f *timelineFixture) manages() (bool, error) {
	return adminscope.Holder{Tenant: f.tenant, User: f.user, At: f.at}.Manages(f.system(), f.client)
}

// holds 核对当前账号是不是系统管理员。
func (f *timelineFixture) holds(want bool) {
	f.t.Helper()
	yes, err := f.manages()
	expect(f.t, err, nil)
	if yes != want {
		f.t.Fatalf("判断不符，得到 %v", yes)
	}
}

// TestHolder 现在管理和已预约的都算，没有分配的人和别的企业不算。
func TestHolder(t *testing.T) {
	f := newTimeline(t)
	f.holds(false)
	b := f.book("ENABLED", "Asia/Shanghai")
	g := f.seed(b, chain{}).grant
	f.holds(true)
	// 另一位从一小时后开始，第一位照旧。
	f.recruit()
	f.holds(false)
	f.share(b, chain{assign: span{from: hour(1)}, scope: span{from: hour(1)}}, g)
	f.holds(true)
	f.use(f.actor)
	f.holds(true)
	f.tenant++
	f.holds(false)
}

// loginFaults 只影响能不能登录，不影响是不是管理员。
var loginFaults = map[string]bool{"账号已锁定": true, "主凭据缺失": true, "主凭据已停用": true, "凭据不是主认证": true,
	"凭据登录名不符": true, "失效版本缺失": true, "账号已停用": true, "账号已删除": true}

// TestHolderIdentity 成员或角色关系失效就不是管理员。账号状态由调用方先核对，这里不重复判断。
func TestHolderIdentity(t *testing.T) {
	each(t, identityCases, func(c identityCase) string { return c.name }, func(t *testing.T, c identityCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f)
		f.holds(loginFaults[c.name])
	})
}

// TestHolderEnded 分配已经到期的人不再是管理员。
func TestHolderEnded(t *testing.T) {
	f := newTimeline(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{assign: span{until: f.at}})
	f.holds(false)
}

// TestHolderFault 查不出来时报错，不能当成不是管理员。缺少条件也一样。
func TestHolderFault(t *testing.T) {
	boom := errors.New("模拟读取故障")
	each(t, timelineFaultCases[:14], func(c faultCase) string { return c.name }, func(t *testing.T, c faultCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.model(f.client, ent.InterceptFunc(func(ent.Querier) ent.Querier {
			return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) { return nil, boom })
		}))
		_, err := f.manages()
		expect(t, err, adminscope.ErrUnavailable)
	})
	f := newTimeline(t)
	for _, h := range []adminscope.Holder{{User: 1, At: time.Now()}, {Tenant: 1, At: time.Now()}, {Tenant: 1, User: 1}} {
		_, err := h.Manages(f.system(), f.client)
		expect(t, err, adminscope.ErrUnavailable)
	}
}
