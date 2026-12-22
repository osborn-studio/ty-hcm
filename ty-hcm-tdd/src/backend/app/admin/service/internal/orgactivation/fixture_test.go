// 隔离 PostgreSQL 中采用真实开通与原目录作为测试前提。
package orgactivation_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"os"
	"testing"
	"time"

	// 通过原始开通入口创建合成企业。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/pkg/entgo/viewer"
)

// fixture 只操作测试专用随机模式。
type fixture struct {
	t     *testing.T          // 当前测试
	db    *ent.Client         // 原目录
	ctx   context.Context     // 已核准视图
	q     orgactivation.Query // 核准日历及企业
	actor int64               // 审批申请人
	guard int64               // 变更前企业配置版本
}

// expect 只比较错误分类，避免敏感上下文进入输出。
func expect(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("得到 %v，期望 %v", got, want)
	}
}

// setup 使用原开通入口建立本企业根、账套、首管及版本控制行。
func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	expect(t, err, nil)
	t.Cleanup(db.Close)
	expect(t, db.Prepare(ctx), nil)
	// 核验时刻按企业当地日历确定，不依赖服务器时区。
	f := &fixture{t: t, ctx: ctx, db: db.Client}
	f.open()
	f.baseline()
	return f
}

// open 在隔离企业核准首管，查询时刻取当天零点。
func (f *fixture) open() {
	f.t.Helper()
	now := time.Now().UTC()
	r, err := provision.Apply(f.ctx, f.db, provision.Input{CustomerKey: "activation", Name: "合成企业", Kind: "GROUP", TimeZone: "Asia/Shanghai",
		BookCode: "GROUP", BookName: "总账", Username: "test_admin", AdminName: "合成首管", Password: rand.Text(), PersonKey: "operator",
		From: now.Add(-time.Hour), Until: now.Add(24 * time.Hour), RequestKey: rand.Text(), Operator: "operator", Evidence: "approved"})
	expect(f.t, err, nil)
	f.actor = r.AdminUserID
	f.guard = f.db.HcmTenantGuard.GetX(f.ctx, r.TenantID).Version
	f.q = orgactivation.Query{TenantID: uint32(r.TenantID), Root: uint32(r.RootOrgID), Zone: "Asia/Shanghai"}
	today, err := orgclock.Day(now, f.q.Zone)
	expect(f.t, err, nil)
	f.q.At, err = orgclock.Start(today, f.q.Zone)
	expect(f.t, err, nil)
}

// baseline 旧单位首版已经应用，不应在下一次预约变更重复生成。
func (f *fixture) baseline() {
	f.db.OrgUnit.UpdateOneID(f.q.Root).SetPath("/").ExecX(f.ctx)
	f.revision(f.q.Root, 0, -2).SetName("合成企业").SetCode("activation").SetKind("GROUP").SetAppliedAt(f.q.At.Add(-time.Hour)).ExecX(f.ctx)
}

// day 业务日期作为纯日历值写入。
func (f *fixture) day(offset int) time.Time {
	day, err := orgclock.Day(f.q.At, f.q.Zone)
	expect(f.t, err, nil)
	d, err := time.Parse(time.DateOnly, day)
	expect(f.t, err, nil)
	return d.AddDate(0, 0, offset)
}

// revision 每笔核准有独立编号，沿用原平台组织编号。
func (f *fixture) revision(id, parent uint32, offset int) *ent.HcmOrgVersionCreate {
	day := f.day(offset)
	at, err := orgclock.Start(day.Format(time.DateOnly), f.q.Zone)
	expect(f.t, err, nil)
	code := fmt.Sprintf("unit-%d", id)
	r := f.db.HcmOrgVersion.Create().SetOrgID(int64(id)).SetTenantID(int64(f.q.TenantID)).SetActorID(f.actor).
		SetKind("DEPARTMENT").SetName(code).SetCode(code).SetStatus("ON").SetValidFrom(day).SetEffectiveAt(at).
		SetApprovalID(fmt.Sprintf("approval-%d-%d", id, offset)).SetEvidence("独立核准")
	if parent != 0 {
		r.SetParentID(int64(parent))
	}
	return r
}
