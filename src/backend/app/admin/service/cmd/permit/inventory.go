// 清点在部署机执行，连接规则与正式服务相同，只读不写。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	// 只用迁移包登记的最终结构，不在这里改动迁移。
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

var (
	errRead  = errors.New("读不到目标库的结构，请检查安装账号的权限")
	errFence = errors.New("停写检查没有通过：停用账号必须存在、不能登录、没有连接，并且没有别的普通账号能写这个模式")
)

// inventory 核对停用账号后输出清单。连接失败的原因来自 localdb，都是固定文案。
func (c command) inventory(ctx context.Context, args []string) error {
	set := flag.NewFlagSet("inventory", flag.ContinueOnError)
	names := set.String("retired", "", "已停用的旧账号，多个用逗号隔开")
	if err := parse(set, args); err != nil {
		return err
	}
	retired := strings.Split(*names, ",")
	if !validNames(retired) {
		return errUsage
	}
	// 参数合规以后才连接目标库。
	db, err := c.open(ctx, c.env("PLAT_DSN"))
	if err != nil {
		return err
	}
	defer db.Close()
	// 清点失败时不输出半份清单。
	m, err := takeInventory(ctx, db, retired)
	if err != nil {
		return err
	}
	return c.report(m)
}

// takeInventory 只读取库名、模式、账号和结构，企业只计数。
func takeInventory(ctx context.Context, db *localdb.Database, retired []string) (manifest, error) {
	scope, err := db.PERScope(ctx)
	if err != nil {
		return manifest{}, err
	}
	if db.PERFenceReady(ctx, scope.Installer, retired) != nil {
		return manifest{}, errFence
	}
	now, err := db.PERInventory(ctx)
	if err != nil {
		return manifest{}, errRead
	}
	// 登记的最终结构随程序走，签发时用来发现两边程序不是同一版。
	return manifest{Kind: kindInventory, Database: scope.Database, Schema: scope.Schema, Installer: scope.Installer, Mark: scope.Mark,
		Server: scope.Server, Retired: retired, Stage: now.Stage, Fingerprint: now.Fingerprint, Tenants: len(now.Tenants),
		Target: migrations.PERGuardFingerprint(), TakenAt: time.Now().UTC().Truncate(time.Second)}, nil
}

// report 输出清单，并当场说明这个库能不能签，不用等签发人退回。
func (c command) report(m manifest) error {
	if err := c.write(m); err != nil {
		return err
	}
	note := "这份清单可以拿去签发"
	if _, err := m.next(); err != nil {
		note = "这份清单不能签发，" + err.Error()
	}
	if _, err := fmt.Fprintln(c.tip, note); err != nil {
		return errOutput
	}
	return nil
}
