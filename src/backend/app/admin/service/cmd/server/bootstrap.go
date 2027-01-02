// 受控本机引导仅适用于全新的验收库。普通登录和服务启动均不可触发。
package main

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// errInitDeployed 部署库只用 provision 开通，不建本机验收企业。
var errInitDeployed = errors.New("已登记部署库，不能执行 init-local，请改用 provision")

// initialGrant 在尝试迁移前检查显式输入，禁止猜测账套或默认授权时长。
func initialGrant() (adminseed.Input, error) {
	in := adminseed.Input{Code: strings.TrimSpace(os.Getenv("PLAT_BOOK_CODE")), Name: strings.TrimSpace(os.Getenv("PLAT_BOOK_NAME")),
		TimeZone: strings.TrimSpace(os.Getenv("PLAT_BOOK_ZONE")), Evidence: strings.TrimSpace(os.Getenv("PLAT_APPROVAL"))}
	// 缺少批准依据或管理范围时不连接授权写入路径。
	if in.Evidence == "" || in.Code == "" || in.Name == "" || in.TimeZone == "" || in.TimeZone == "Local" {
		return in, errors.New("请明确管理账套、时区和批准依据")
	}
	if _, err := time.LoadLocation(in.TimeZone); err != nil {
		return in, errors.New("账套时区无效")
	}
	until, err := time.Parse(time.RFC3339, os.Getenv("PLAT_ADMIN_UNTIL"))
	// 只接受带偏移量的未来失效时刻。
	if err != nil || !until.After(time.Now()) {
		return in, errors.New("缺少有效管理期限")
	}
	in.Until = until.UTC()
	return in, nil
}

// bootstrap 仅结构准备在事务外执行。所有企业、身份及权限数据原子写入。
func bootstrap(ctx context.Context, db *localdb.Database) error {
	in, err := initialGrant()
	// 未获批准时连初始化迁移也不执行。
	if err != nil {
		return err
	}
	if err = db.Prepare(ctx); err != nil {
		return err
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := db.Client.Tx(ctx)
	// 事务不可用时不能降级为分步写入。
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	if err = initialize(ctx, tx, in); err != nil {
		return err
	}
	return tx.Commit()
}

// initialize 账号、角色、管理范围和初始审计共用一次事务。
func initialize(ctx context.Context, tx *ent.Tx, in adminseed.Input) error {
	a, err := localdb.AccountInTx(ctx, tx, os.Getenv("PLAT_ADMIN"), os.Getenv("PLAT_PASSWORD"))
	// 旧企业或账号冲突均阻断后续授权。
	if err != nil {
		return err
	}
	if err = roles.EnsurePresetsInTx(ctx, tx, a.TenantID); err != nil {
		return err
	}
	in.TenantID, in.UserID, in.MembershipID = a.TenantID, a.UserID, a.MembershipID
	in.RoleID, err = localdb.BindInTx(ctx, tx, a)
	// 仅在平台关系已经建立后设置授权起点。
	if err != nil {
		return err
	}
	in.From = time.Now().UTC()
	_, err = adminseed.Create(ctx, tx, in)
	return err
}
