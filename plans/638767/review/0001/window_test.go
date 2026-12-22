// 核对空时区、取消查询与同一笔预约撤销的真实授权判定。
package scopeproof

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestORG01PersonalZoneFailure 仅在隔离 SQLite 模拟存量空值。正式库有非空约束。
func TestORG01PersonalZoneFailure(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	// 数据库查询被取消不能视为正常无记录。
	if zone, err := BookZone(ctx, f.db, f.key.TenantID, f.book); err == nil || zone != "" {
		t.Fatal("失败的查询返回正常结果")
	}
	// 单独制造空值，不修改表约束。
	f.db.HcmBook.UpdateOneID(f.book).Modify(func(s *sql.UpdateBuilder) { s.Set("time_zone", "") }).ExecX(f.ctx)
	if zone, err := BookZone(f.ctx, f.db, f.key.TenantID, f.book); err == nil || zone != "" {
		t.Fatal("空时区被视为有效")
	}
}

// ORG01Window 提供真实查询夹具供外部测试包核对访问策略。
func ORG01Window(t *testing.T, independent bool) (*ent.Client, Key) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	d := f.direct(g, "ALLOW")
	day := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	// 按原单 18 时、预约 16 时、另一路 20 时建立两组正反例。
	f.db.HcmDirectGrant.UpdateOneID(d.ID).SetValidUntil(day.Add(10 * time.Hour)).SetRevokedAt(day.Add(8 * time.Hour)).ExecX(f.ctx)
	if independent {
		f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").SetValidUntil(day.Add(12 * time.Hour)).ExecX(f.ctx)
	}
	f.key.BookID = f.book
	return f.db, f.key
}
