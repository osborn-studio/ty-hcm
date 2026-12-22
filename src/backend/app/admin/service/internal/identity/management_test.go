// 仅有平台角色投影的旧账号可以登录，但不能管理任何账套。
package identity

import (
	"context"
	"entgo.io/ent"
	"testing"
	"time"
)

// TestMemberMissingScope 不选第一条账套，也不因管理员编码授予管理权。
func TestMemberMissingScope(t *testing.T) {
	f := newFixture(t)
	f.grant("platform:admin", "PRESET", true)
	tok := f.login(t)
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	// 登录有效，管理能力仍缺少 HR 分配依据。
	if a.Admin || a.UserID != f.userID {
		t.Fatal("缺少账套与成员管理范围时仍获得管理权或丢失账号身份")
	}
}

// TestMemberNoTimeStitch 预设关系到期时另一份授权才生效，不存在同时管理的时刻。
func TestMemberNoTimeStitch(t *testing.T) {
	f := newFixture(t)
	f.grant("platform:admin", "PRESET", true)
	f.management(t)
	tok := f.login(t)
	at := time.Now().UTC().Add(time.Minute)
	f.db.MembershipRole.Update().SetEndAt(at).ExecX(f.ctx)
	f.db.HcmAssignment.Update().SetValidFrom(at).ExecX(f.ctx)
	clock := at.Add(-time.Second)
	f.manager.now = func() time.Time { return clock }
	// 平台关系读取完毕，进入范围核验前刚好跨过到期时刻。
	f.db.HcmRoleProfile.Intercept(advanceClock(&clock, at))
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	if !clock.Equal(at) || a.Admin || a.BookID != 0 {
		t.Fatal("跨时点拼出了从未同时有效的管理权限")
	}
}

// advanceClock 确保用例实际跨过边界，避免依赖系统休眠。
func advanceClock(clock *time.Time, at time.Time) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			*clock = at
			return next.Query(ctx, q)
		})
	})
}
