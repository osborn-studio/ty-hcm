// 复核报到和工作按当地日拆分，跨月和夏令时不改变业务日。
package perstore

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// originalSource 以同一原始来源跨工作、重开及更正复用。
func originalSource() FollowupSource {
	return FollowupSource{TenantID: 1, Episode: "visit-7", Kind: "PAY", Origin: "line-1"}
}

// TestPER0038Calendar 同一来源逐日登记，日期列保留业务日，不受运行进程时区影响。
func TestPER0038Calendar(t *testing.T) {
	s := originalSource()
	days, err := s.Days(orgfacts.Period{From: "2028-02-28", Until: "2028-03-02"}, "Asia/Shanghai")
	if err != nil || len(days) != 3 || days[1].Period != "D20280229" || days[2].Period != "D20280301" {
		t.Fatal(days, err)
	}
	if days[0].Item == "" || days[0].Item != days[2].Item || days[1].Until.Format(time.DateOnly) != "2028-03-01" {
		t.Fatal("同一明细跨日漂移")
	}
	// 夏令时切换日仍为一个当地日。
	spring, err := s.Days(orgfacts.Period{From: "2026-03-08", Until: "2026-03-10"}, "America/New_York")
	if err != nil || len(spring) != 2 || spring[1].Period != "D20260309" {
		t.Fatal("按小时错误切日", err)
	}
	checkNoDay(t, s, days[0].Item)
}

// checkNoDay 无期间只留一项，防止误用开放尾或非法日期。
func checkNoDay(t *testing.T, s FollowupSource, key string) {
	t.Helper()
	days, err := s.Days(orgfacts.Period{}, "UTC")
	if err != nil || len(days) != 1 || days[0].From != nil || days[0].Until != nil || days[0].Period != "NONE" || days[0].Item != key {
		t.Fatal("无日项误拆", days, err)
	}
	// 不猜缺失边界或不存在的日期。
	for _, p := range []orgfacts.Period{{From: "2026-01-01"}, {Until: "2026-01-02"}, {From: "2026-02-29", Until: "2026-03-01"}} {
		if _, err = s.Days(p, "UTC"); err == nil {
			t.Fatal("错误日期仍通过", p)
		}
	}
}

// TestPER0038Stable 首次来源唯一，不能借切换企业、类别、来源或报到共用旧明细。
func TestPER0038Stable(t *testing.T) {
	original := originalSource()
	key, err := original.ItemKey()
	if err != nil || len(key) != 64 {
		t.Fatal(key, err)
	}
	// 键不依赖人员别名、办理修订或交接日期。
	for _, change := range []func(*FollowupSource){
		func(s *FollowupSource) { s.TenantID++ }, func(s *FollowupSource) { s.Origin = "line-2" },
		func(s *FollowupSource) { s.Episode = "visit-8" }, func(s *FollowupSource) { s.Kind = "ATTENDANCE" },
	} {
		other := original
		change(&other)
		if got, e := other.ItemKey(); e != nil || got == key {
			t.Fatal("明细键串用", e)
		}
	}
	checkDailyKeys(t)
}

// checkDailyKeys 两把唯一键使用持久跟进号，禁止临时下标和空编号。
func checkDailyKeys(t *testing.T) {
	t.Helper()
	source, instruction, err := FollowupKeys(103)
	if err != nil || source != "FR7.103" || instruction != "PF7.103" {
		t.Fatal(source, instruction, err)
	}
	if _, _, err = FollowupKeys(0); err == nil {
		t.Fatal("空编号")
	}
}

// TestPER0038Bound 闰年可一次登记，跨日越界在逐日展开前整笔拒绝。
func TestPER0038Bound(t *testing.T) {
	s := originalSource()
	span := orgfacts.Period{From: "2028-01-01", Until: "2029-01-01"}
	days, err := s.Days(span, "America/New_York")
	if err != nil || len(days) != 366 || days[365].Period != "D20281231" {
		t.Fatal(len(days), err)
	}
	// 多一天应给出明确分段提示，不能截断返回。
	span.Until = "2029-01-02"
	days, err = s.Days(span, "America/New_York")
	if len(days) != 0 || err == nil || err.Error() != "单次最多登记 366 天，请分段登记" {
		t.Fatal(len(days), err)
	}
}
