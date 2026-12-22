// 判定时刻独立可控，授权、事实和业务日均走原查询。
package scopeproof

import (
	"testing"
	"time"
)

// TestORG01PersonalWindows 原单十八时截止、十六时撤销，角色有无独立授权各做一次。
func TestORG01PersonalWindows(t *testing.T) {
	for _, independent := range []bool{false, true} {
		f := setup(t)
		f.catalog("v1")
		grant := f.grant(f.role)
		direct := f.direct(grant, "ALLOW")
		day := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
		// 上海 16、18、20 时分别为 UTC 08、10、12 时。
		f.db.HcmDirectGrant.UpdateOneID(direct.ID).SetValidUntil(day.Add(10 * time.Hour)).SetRevokedAt(day.Add(8 * time.Hour)).ExecX(f.ctx)
		if independent {
			f.put(f.assignment, grant, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").SetValidUntil(day.Add(12 * time.Hour)).ExecX(f.ctx)
		}
		f.checkWindow(day, independent)
		// 个人撤销不应改写原定期限。
		original := f.db.HcmDirectGrant.GetX(f.ctx, direct.ID)
		if !original.ValidUntil.Equal(day.Add(10*time.Hour)) || original.RevokedAt == nil || !original.RevokedAt.Equal(day.Add(8*time.Hour)) {
			t.Fatal("原单和撤销未独立保留")
		}
	}
}

// checkWindow 冻结同一批授权事实，移动判定时钟核对精确边界。
func (f *fixture) checkWindow(day time.Time, independent bool) {
	start, stop, end := f.key.At, day.Add(8*time.Hour), day.Add(12*time.Hour)
	extra := 0
	if independent {
		extra = 1
	}
	f.key.At = start.Add(-time.Microsecond)
	f.expect(0)
	// 任一独立授权均不得延长直授。
	for _, at := range []time.Time{start, stop.Add(-time.Second), stop.Add(-time.Microsecond)} {
		f.key.At = at
		rows := f.expect(1 + extra)
		if rows[0].DirectID == 0 || !rows[0].Until.Equal(stop) {
			f.t.Fatal("直授截止应为上海 16 时")
		}
	}
	f.checkRoleOnly(stop, end, extra)
}

// checkRoleOnly 直授失效后仅凭同一角色自身的完整授权继续访问。
func (f *fixture) checkRoleOnly(stop, end time.Time, extra int) {
	for _, at := range []time.Time{stop, stop.Add(2 * time.Hour), end.Add(-time.Microsecond)} {
		f.key.At = at
		rows := f.expect(extra)
		if extra == 1 && (rows[0].GrantID == 0 || !rows[0].Until.Equal(end)) {
			f.t.Fatal("独立角色授权应持续到上海 20 时")
		}
	}
	// 角色截止当刻及之后均失效。
	f.key.At = end
	f.expect(0)
	f.key.At = end.Add(time.Microsecond)
	f.expect(0)
}

// TestORG01PersonalBusinessDay 单日截止以本账套次日零点核对，纽约转换日分别为 23 和 25 小时。
func TestORG01PersonalBusinessDay(t *testing.T) {
	checkSingleDay(t, "Asia/Kathmandu", "2026-02-02", "2026-02-01T18:15:00Z")
	checkSingleDay(t, "America/New_York", "2026-03-08", "2026-03-08T05:00:00Z")
	checkSingleDay(t, "America/New_York", "2026-11-01", "2026-11-01T04:00:00Z")
}

// checkSingleDay 三个独立例子以日历事实为期望。
func checkSingleDay(t *testing.T, zone, day, start string) {
	t.Helper()
	f := setup(t)
	at, err := time.Parse(time.RFC3339, start)
	if err != nil {
		t.Fatal(err)
	}
	// 重建授权的起止以覆盖本地整日。
	f.key.At = at
	f.db.HcmAssignment.UpdateOneID(f.assignment).SetValidFrom(at).SetValidUntil(at.Add(48 * time.Hour)).ExecX(f.ctx)
	f.db.HcmBook.UpdateOneID(f.book).SetTimeZone(zone).ExecX(f.ctx)
	f.catalog("v1")
	g := f.grant(f.role)
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").SetDateFrom(date).SetDateTo(date).ExecX(f.ctx)
	f.verifyDuration(day, at)
}

// verifyDuration 以已知转换日的实际时长核对截止，不复用生产实现。
func (f *fixture) verifyDuration(day string, at time.Time) {
	lengths := map[string]int{"2026-02-02": 24, "2026-03-08": 23, "2026-11-01": 25}
	f.checkDayEnd(day, at.Add(time.Duration(lengths[day])*time.Hour))
}

// checkDayEnd 业务日含当日，资格在次日零点终止。
func (f *fixture) checkDayEnd(day string, end time.Time) {
	row := f.expect(1)[0]
	if row.First != day || row.Last != day || !row.Until.Equal(end) {
		f.t.Fatal("单日核算日期或次日零点不符")
	}
	f.key.At = end.Add(-time.Microsecond)
	f.expect(1)
	f.key.At = end
	f.expect(0)
}

// TestORG01PersonalSwitched 选择在读取中途变化时不得返回旧账内容。
func TestORG01PersonalSwitched(t *testing.T) {
	f := withScope(t)
	f.key.BookID = f.book
	// 错企业的同号账套不提供时区，本企业原选择可以读取。
	zone, err := BookZone(f.ctx, f.db, f.key.TenantID+1, f.book)
	if err != nil || zone != "" {
		t.Fatal("跨企业取得时区")
	}
	zone, err = BookZone(f.ctx, f.db, f.key.TenantID, f.book)
	if err != nil || zone != "Asia/Shanghai" {
		t.Fatal("原选择未取得时区")
	}
	// 核算开始后切走，原结果必须废弃。
	f.key.Choice = &changedBook{}
	rows, err := Current(t.Context(), f.db, f.key)
	if err == nil || len(rows) > 0 {
		t.Fatal("切账后旧快照未失效")
	}
}
