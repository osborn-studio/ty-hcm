// 本地公共平台唯一后端服务入口。
package main

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
	"log"
	"os"

	"github.com/go-kratos/kratos/v2"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// main 不向控制台打印凭据、数据库串或第三方异常内容。
func main() {
	// 入口只记录受控失败分类。
	if err := run(context.Background(), os.Args[1:]); err != nil {
		log.Fatalf("PLAT_START_FAILED %T，请检查本机端口、初始化状态和配置", err)
	}
}

// run 不在启动和重启时重置数据。
func run(ctx context.Context, args []string) error {
	init, err := options(args)
	// 未识别的入口不连接数据库。
	if err != nil {
		return err
	}
	db, err := localdb.Open(ctx, os.Getenv("PLAT_DSN"))
	if err != nil {
		return err
	}
	defer db.Close()
	// 两个运维命令执行后均立即退出，不提供 HTTP 入口。
	if init {
		return bootstrap(ctx, db)
	}
	if len(args) == 1 && args[0] == "recover-admin" {
		return recoverAdmin(ctx, db)
	}
	return serve(db)
}

// serve 仅普通启动需要配置传输密钥。
func serve(db *localdb.Database) error {
	key, err := transmissionKey()
	if err != nil {
		return err
	}
	// 先启动后台清理，退出时按相反顺序停止。
	stop := startServers(db.Client)
	defer stop()
	mode, err := directoryMode()
	if err != nil {
		return err
	}
	return runAdmin(db, key, mode)
}

// transmissionKey 未配置有效口令传输密钥时拒绝启动。
func transmissionKey() (string, error) {
	key := os.Getenv("VITE_AES_KEY")
	if n := len(key); n != 16 && n != 24 && n != 32 {
		return "", errors.New("缺少平台口令传输配置")
	}
	return key, nil
}

// startServers 启动专号到期与导出清理，并返回逆序停止函数。
func startServers(db *ent.Client) func() {
	stopCleanup := startPersonnelCleanup(db)
	stopEntryExpiry, _ := startPersonnelEntryExpiry(db)
	return func() {
		stopEntryExpiry()
		stopCleanup()
	}
}

// directoryMode 旧入口停用开关与目录模式互斥规则在此统一校验。
func directoryMode() (directory.Mode, error) {
	mode := directory.LegacyMode
	// 独立目录模式不能与其他专用模式叠加。
	if os.Getenv("PLAT_DIRECTORY_ONLY") == "1" {
		mode = directory.DirectoryMode
	}
	if os.Getenv("PLAT_WORKSPACE") == "1" {
		if mode != directory.LegacyMode {
			return mode, errors.New("通用目录与整合模式不能同时启用")
		}
		mode = directory.WorkspaceMode
	}
	// 账套隔离只在整合模式上开启，其他组合拒绝启动。
	if os.Getenv("PLAT_BOOKS") == "1" {
		if mode != directory.WorkspaceMode {
			return mode, errors.New("账套隔离只允许在整合模式中使用")
		}
		mode = directory.BooksMode
	}
	return mode, nil
}

// runAdmin 专用环境补权限点后启动管理服务，普通兼容模式不清理现有记录。
func runAdmin(db *localdb.Database, key string, mode directory.Mode) error {
	if mode != directory.LegacyMode {
		ctx := viewer.NewSystemViewerContext(context.Background())
		if err := directory.SeedPermissions(ctx, db.Client); err != nil {
			return err
		}
	}
	return kratos.New(kratos.Name("hcm.admin"), kratos.Server(wireServer(db.Client, key, mode))).Run()
}
