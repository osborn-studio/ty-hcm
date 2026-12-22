// 管理时段显式拒绝验收：适用 DENY 按时段切除允许覆盖，其他账套不受影响。
package adminscope_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// deny 为当前账套追加一条指定时段的显式拒绝修订，无需成员范围或开启菜单。
func (f *timelineFixture) deny(b *ent.HcmBook, s span) {
	f.grant(b, chain{effect: "DENY", menuOff: true, revision: 2, grant: s})
}

// TestTimelineDenyCurrent 当前适用的显式拒绝优先于完整允许证据。
func TestTimelineDenyCurrent(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	f.deny(b, span{})
	got, err := f.timeline()
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("显式拒绝未覆盖允许 %+v", got)
	}
}

// TestTimelineDenyFuture 未来部分拒绝将同一管理员的覆盖切成前后两段。
func TestTimelineDenyFuture(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	f.deny(b, span{from: hour(2), until: hour(4)})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, hour(2)), f.cover(b, f.actor, hour(4), at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineDenyRevoked 拒绝的预约撤销只缩短拒绝段，不延长原允许授权。
func TestTimelineDenyRevoked(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{scope: span{until: hour(8)}})
	f.deny(b, span{from: hour(2), until: hour(8), revoked: ptr(hour(4))})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, hour(2)), f.cover(b, f.actor, hour(4), hour(8))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineDenyOnlyBook 一个账套的拒绝不得切除另一账套的完整允许。
func TestTimelineDenyOnlyBook(t *testing.T) {
	f := newTimeline(t)
	a, b := f.book("ENABLED", "Asia/Shanghai"), f.book("ENABLED", "Asia/Shanghai")
	f.seed(a, chain{})
	f.seed(b, chain{})
	f.deny(a, span{})
	got, err := f.timeline()
	expect(t, err, nil)
	want := []continuity.Window{f.cover(b, f.actor, at, at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}
