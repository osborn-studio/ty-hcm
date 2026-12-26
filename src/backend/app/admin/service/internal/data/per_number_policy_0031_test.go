// 政策首末是日期，业务时刻按公司核准时区还原，不借服务器所在时区。
package data

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// midnightPolicy 核准业务期间含 2 月 29 日当地整天，数据库日期本身不做跨区换算。
func midnightPolicy() (*ent.HcmPerPolicy, perstore.NumberRule) {
	start := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	end, approved := start.AddDate(0, 0, 1), start.AddDate(0, 0, -3)
	maker, checker := int64(1), int64(2)
	p := &ent.HcmPerPolicy{ValidFrom: start, ValidUntil: &end, DecisionAt: &approved, MakerBindingID: &maker, CheckerBindingID: &checker,
		Spec: []byte(`{"companyKey":"J","seriesKey":"staff-no-J","prefix":"J","width":5}`)}
	return p, perstore.NumberRule{TenantID: 1, Series: "staff-no-J", Prefix: "J", Width: 5}
}

// TestPER0031PolicyDay 上海首日和失效日的零点前后一秒，调用方使用本机时区表示同一瞬间。
func TestPER0031PolicyDay(t *testing.T) {
	p, rule := midnightPolicy()
	first := time.Date(2028, 2, 28, 16, 0, 0, 0, time.UTC)
	for _, seconds := range []int{-1, 0, 86399, 86400} {
		instant := first.Add(time.Duration(seconds) * time.Second).In(time.Local)
		scope := staffPolicyScope{company: "J", at: instant, zone: "Asia/Shanghai"}
		want := seconds >= 0 && seconds < 86400
		if err := scope.validate(p, rule); (err == nil) != want {
			t.Errorf("当地政策边界 %s 接受应为 %v，实际 %v", instant, want, err)
		}
	}
}

// TestPER0031FrozenPrefix 暂停中的公司仍保留简称。
func TestPER0031FrozenPrefix(t *testing.T) {
	c := prepareNumbers(t, 42)
	freezeForReview(t, c)
	other := seriesWithPrefix(t, c, "Y", "J")
	if err := startSeries(t, c, other); !errors.Is(err, perstore.ErrSeriesPolicy) {
		t.Fatal("重复使用冻结公司的简称", err)
	}
}

// TestPER0031PrefixRace 两个公司同时核准相同简称，只有一组号段及计数器落库。
func TestPER0031PrefixRace(t *testing.T) {
	c := staffDatabase(t)
	a, b := seriesWithPrefix(t, c, "J", "K"), seriesWithPrefix(t, c, "Y", "K")
	results := make(chan error, 2)
	for _, q := range []SeriesApproval{a, b} {
		go func() { results <- startSeries(t, c, q) }()
	}
	one, two := <-results, <-results
	if one != nil {
		one, two = two, one
	}
	// 败方应收到业务冲突，不应等到数据库唯一键报错。
	if one != nil || !errors.Is(two, perstore.ErrSeriesPolicy) {
		t.Fatal("简称未按企业锁串行", one, two)
	}
	checkPrefixWinner(t, c)
}

// checkPrefixWinner 争同简称的失败方不能落下孤立计数器。
func checkPrefixWinner(t *testing.T, c *ent.Client) {
	t.Helper()
	if n, err := c.HcmPerSeries.Query().Count(t.Context()); err != nil || n != 1 {
		t.Fatal("号段数不符", n, err)
	}
	if n, err := c.HcmPerCounter.Query().Count(t.Context()); err != nil || n != 1 {
		t.Fatal("残余计数器", n, err)
	}
}

// TestPER0031PolicyZone 缺少有效核准时区不得用宿主环境替代，西半球账套也不提前放行。
func TestPER0031PolicyZone(t *testing.T) {
	p, rule := midnightPolicy()
	p.ValidUntil = nil
	for _, zone := range []string{"", "Local", "No/SuchZone", "America/Los_Angeles"} {
		scope := staffPolicyScope{company: "J", at: p.ValidFrom.In(time.Local), zone: zone}
		if err := scope.validate(p, rule); !errors.Is(err, perstore.ErrSeriesPolicy) {
			t.Fatal("错误按服务器日期生效", zone, err)
		}
	}
	scope := staffPolicyScope{company: "J", at: p.ValidFrom.Add(8 * time.Hour).In(time.Local), zone: "America/Los_Angeles"}
	if err := scope.validate(p, rule); err != nil {
		t.Fatal("西半球业务日已生效", err)
	}
}
