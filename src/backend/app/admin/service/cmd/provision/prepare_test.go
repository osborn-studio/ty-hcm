// 仅准备数据结构，验证不会触发旧的单租户引导或创建任何客户。
package main

import (
	"bytes"
	"context"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPrepareOnly 从空模式执行命令，在命令输出成功的瞬间核对真实结构和空表。
func TestPrepareOnly(t *testing.T) {
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供专用隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal("无法打开本次隔离模式")
	}
	out := &preparedOutput{t: t, ctx: ctx, db: db}
	cmd := command{out: out, env: func(string) string { return dsn }, open: func(context.Context, string) (*localdb.Database, error) {
		return db, nil
	}}
	if err = cmd.run(ctx, "prepare", bytes.NewReader(nil)); err != nil || !out.success {
		db.Close()
		t.Fatal("无法单独准备空库")
	}
}

// preparedOutput 在命令释放本次随机模式前对照系统数据。
type preparedOutput struct {
	t       *testing.T        // 当前测试
	ctx     context.Context   // 只读对照视图
	db      *localdb.Database // 本测试的随机模式
	success bool              // 确认完成结构回读
}

// Write 只在输出准备成功结果时回查表结构，不保留日志或业务数据。
func (o *preparedOutput) Write(data []byte) (int, error) {
	db, ctx := o.db.Client, o.ctx
	if db.Tenant.Query().CountX(ctx)+db.User.Query().CountX(ctx)+db.OrgUnit.Query().CountX(ctx)+db.Role.Query().CountX(ctx)+
		db.HcmProvision.Query().CountX(ctx)+db.HcmBook.Query().CountX(ctx)+db.HcmBookOrg.Query().CountX(ctx) != 0 {
		o.t.Fatal("准备空库意外产生企业或账号")
	}
	o.success = true
	return len(data), nil
}
