// 当前业务日按账套时区判断，历史有效期不替代当前权限。
package scopeproof

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERPage0004BusinessDay 同一请求查多份授权只解析一次时区，选账变更后重算。
func TestPERPage0004BusinessDay(t *testing.T) {
	day := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	s := &reader{book: &ent.HcmBook{TimeZone: "Asia/Shanghai"}, k: Key{At: day.Add(-time.Hour)}}
	scope := &ent.HcmMemberScope{DateFrom: day, DateTo: day}
	n := testing.AllocsPerRun(10, func() {
		if _, ok := s.businessDay(scope); !ok {
			t.Fatal("有效业务日未生效")
		}
	})
	s.book.TimeZone = "UTC"
	if _, ok := s.businessDay(scope); ok || n != 0 {
		t.Fatalf("账套时区未隔离复用，每份授权分配 %.0f 次", n)
	}
}

// TestPeriod 同一 UTC 时刻不同业务时区的首末日不能混淆。
func TestPeriod(t *testing.T) {
	f := setup(t)
	s, err := subject(f.ctx, f.db, f.key)
	if err != nil || s == nil {
		t.Fatal("未读取账套", err)
	}
	// UTC 尚未跨日，上海已经进入首个有效日。
	at := f.key.At
	day := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	sc := ent.HcmMemberScope{AssignmentID: f.assignment, RoleID: int64(f.role), DateFrom: day, DateTo: day,
		ValidFrom: at, ValidUntil: day.AddDate(0, 0, 2)}
	g := ent.HcmGrant{RoleID: int64(f.role), ValidFrom: at, ValidUntil: day.AddDate(0, 0, 1)}
	end, ok := s.deadline(&sc, &g)
	if !ok || !end.Equal(day.Add(16*time.Hour)) {
		t.Fatal("上海当日的截止不是次日零点", end)
	}
	// 预约撤权提前到生效时刻。
	g.RevokedAt = &day
	if end, ok = s.deadline(&sc, &g); !ok || !end.Equal(day) {
		t.Fatal("不能晚于预约撤销", end)
	}
	checkPeriod(t, s, sc, g)
}

// checkPeriod 无效时间、范围关系或账套时区一律隐藏。
func checkPeriod(t *testing.T, s *reader, sc ent.HcmMemberScope, g ent.HcmGrant) {
	for name, change := range map[string]func(*ent.HcmMemberScope){
		"预约":    func(v *ent.HcmMemberScope) { v.ValidFrom = s.k.At.Add(time.Hour) },
		"过期":    func(v *ent.HcmMemberScope) { v.ValidUntil = s.k.At },
		"业务日失效": func(v *ent.HcmMemberScope) { v.DateTo = s.k.At },
		"个人撤销":  func(v *ent.HcmMemberScope) { v.RevokedAt = &s.k.At },
		"角色错位":  func(v *ent.HcmMemberScope) { v.RoleID++ },
		"其他分配":  func(v *ent.HcmMemberScope) { v.AssignmentID++ },
	} {
		// 保留初始样本，每项只变动一个条件。
		item := sc
		change(&item)
		if _, ok := s.deadline(&item, &g); ok {
			t.Error("错误放行", name)
		}
	}
	s.book.TimeZone = "Local"
	if _, ok := s.deadline(&sc, &g); ok {
		t.Fatal("不能信任本机时区")
	}
}
