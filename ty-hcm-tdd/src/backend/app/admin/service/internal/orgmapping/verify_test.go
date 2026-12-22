// 真实 PostgreSQL 隔离模式验证映射读取时的企业边界与启用状态。
package orgmapping

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// store 仅允许专用测试库，测试结束自动清理生成的独立模式。
func store(t *testing.T) (*ent.Client, context.Context) {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置本机隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// 应用正式映射约束。
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return db.Client, ctx
}

// ledgerRow 在当前隔离模式中登记账套和已有核准范围。
func ledgerRow(ctx context.Context, db *ent.Client, b *ent.HcmBook, r *ent.HcmBookOrg) *ent.HcmBookOrg {
	id := db.HcmBook.Create().SetTenantID(b.TenantID).SetStatus(b.Status).SetTimeZone(b.TimeZone).
		SetCode(b.Code).SetName(b.Code).SaveX(ctx).ID
	return db.HcmBookOrg.Create().SetTenantID(b.TenantID).SetBookID(id).SetBusiness(r.Business).SetPurpose(r.Purpose).
		SetOrgID(r.OrgID).SetIncludeChildren(r.IncludeChildren).SetValidFrom(r.ValidFrom).SetNillableValidUntil(r.ValidUntil).
		SetEvidence("独立核准测试").SaveX(ctx)
}

// TestVerifyPostgres 另一企业和过期的历史范围不影响本次申请，未来变更仍会阻止多主。
func TestVerifyPostgres(t *testing.T) {
	db, ctx := store(t)
	q, books := timeline(), ledger()
	books[0].Code, books[1].Code = "direct", "brand"
	direct := ledgerRow(ctx, db, books[0], link(7, 5, false))
	ledgerRow(ctx, db, books[1], link(8, 3, true))
	// 另一企业引用不存在于当前树的组织，必须在数据库内隔离。
	foreign := &ent.HcmBook{TenantID: 2, Code: "other", Status: "ENABLED", TimeZone: "UTC"}
	ledgerRow(ctx, db, foreign, link(12, 999, false))
	// 本企业早已到期的映射不能按今日组织补算。
	addExpired(ctx, db, q.At)
	if n, err := Verify(ctx, db, q); n != 0 || !errors.Is(err, ErrConflict) {
		t.Fatalf("预约冲突 %d %v", n, err)
	}
	// 当旧映射恰好结束于变更时刻，参与的两本账套均计一次。
	db.HcmBookOrg.UpdateOne(direct).SetValidUntil(instant(1, 16)).ExecX(ctx)
	if n, err := Verify(ctx, db, q); n != 2 || err != nil {
		t.Fatalf("企业隔离或时刻核对异常 %d %v", n, err)
	}
	checkCanceled(t, ctx, db)
}

// checkCanceled 查询中断不返回零本账套的成功回执。
func checkCanceled(t *testing.T, ctx context.Context, db *ent.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if n, err := Verify(ctx, db, timeline()); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后得到 %d %v", n, err)
	}
}

// addExpired 只用于核对已截止的历史映射。
func addExpired(ctx context.Context, db *ent.Client, at time.Time) {
	old := link(15, 910, false)
	old.ValidUntil = &at
	ledgerRow(ctx, db, &ent.HcmBook{TenantID: 1, Code: "expired", Status: "ENABLED", TimeZone: "UTC"}, old)
}

// TestVerifyInvalid 未核准的数据库客户端或企业参数在查询前即拒绝。
func TestVerifyInvalid(t *testing.T) {
	if n, err := Verify(t.Context(), nil, timeline()); n != 0 || !errors.Is(err, ErrConflict) {
		t.Fatalf("缺少核准来源 %d %v", n, err)
	}
}
