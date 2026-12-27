// 同批手机查阅记录与启动本次导出的受控入口同号。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// TestPER0019ExportTrace 已有导出任务跟踪时，不能在资料读取处另换一号。
func TestPER0019ExportTrace(t *testing.T) {
	f := phones19(t)
	ctx, err := perlog.Begin(f.ctx, "CreatePersonnelExport")
	if err != nil {
		t.Fatal(err)
	}
	tx := f.locked(t)
	defer cleanup.Finish(tx.Rollback)
	if _, err = f.repo.ExportPhones(ctx, tx, f.batch, f.rows); err != nil {
		t.Fatal(err)
	}
	if tx.HcmEvent.Query().OnlyX(ctx).TraceID != perlog.Trace(ctx) {
		t.Fatal("导出批量查阅事件丢失原入口跟踪号")
	}
}

// TestPER0019ReadTrace 详情查阅凭据沿用外层已登记动作。
func TestPER0019ReadTrace(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("ID"))
	q := write19(t, ctx, r, []byte("synthetic"))
	ctx, err := perlog.Begin(ctx, "PersonnelDetail")
	if err != nil {
		t.Fatal(err)
	}
	body, err := r.Read(ctx, q)
	defer clear(body)
	if err != nil || db.HcmPerViewLog.Query().OnlyX(ctx).TraceKey != perlog.Trace(ctx) {
		t.Fatal("详情查阅凭据与入口跟踪号不同")
	}
}

// TestPER0022PhotoTrace 识别服务已开启本机任务时，取图查阅记录应归于本次任务。
func TestPER0022PhotoTrace(t *testing.T) {
	f := setup22(t)
	ctx, err := perlog.Begin(f.ctx, "PERSONNEL")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := f.repo.Photo(ctx, f.claim(t))
	defer clear(raw)
	if err != nil || f.repo.Store.DB.HcmPerViewLog.Query().OnlyX(ctx).TraceKey != perlog.Trace(ctx) {
		t.Fatal("识别取图凭据与本机任务跟踪号不同")
	}
}
