// 管理时段人员绑定验收：分配只适用于其固定的关联，无绑定分配不能跨越有效关联。
package adminscope_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/continuity"
)

// TestTimelineBindingCurrent 已绑定账号只沿用固定到当前人员关联的分配。
func TestTimelineBindingCurrent(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	stale, current := f.bindingAt(at.Add(-day), true), f.bindingAt(at.Add(-day), false)
	// 同一账号的旧关联存在时，当前关联仍按稳定标识精确匹配。
	f.seed(b, chain{binding: &current})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, at.Add(day))}
	if stale == current || !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineBindingMismatch 已绑定账号不能使用无关联或旧关联固定的分配。
func TestTimelineBindingMismatch(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	stale, current := f.bindingAt(at.Add(-day), true), f.bindingAt(at.Add(-day), false)
	// 无关联分配与旧关联分配均不适用于当前身份。
	e := f.seed(b, chain{})
	f.share(b, chain{binding: &stale}, e.grant)
	got, err := f.timeline()
	expect(t, err, nil)
	if current == 0 || len(got) != 0 {
		t.Fatalf("关联不匹配仍产生覆盖 %+v", got)
	}
}

// TestTimelineBindingFuture 固定到未来关联的分配从关联生效起覆盖，并在关联结束时终止。
func TestTimelineBindingFuture(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	current := f.bindingAt(hour(2), false)
	f.client.HcmPersonBinding.UpdateOneID(current).SetEndedAt(hour(4)).ExecX(f.system())
	f.seed(b, chain{binding: &current})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, hour(2), hour(4))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineUnboundBeforeFuture 无关联分配只覆盖未来关联生效前的未绑定时段。
func TestTimelineUnboundBeforeFuture(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.bindingAt(hour(2), false)
	f.seed(b, chain{})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, hour(2))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineIdentitySchedule 成员和成员角色关系的已知起止时刻均参与覆盖交集。
func TestTimelineIdentitySchedule(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.client.Membership.UpdateOneID(f.member).SetStartAt(hour(2)).SetEndAt(hour(8)).ExecX(f.system())
	f.client.MembershipRole.Update().SetStartAt(hour(3)).SetEndAt(hour(6)).ExecX(f.system())
	f.seed(b, chain{})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, hour(3), hour(6))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}
