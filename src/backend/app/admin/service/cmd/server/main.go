// 本地公共平台唯一后端服务入口。
package main

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
	"log"
	"os"

	"github.com/go-kratos/kratos/v2"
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
	key := os.Getenv("VITE_AES_KEY")
	// 未配置有效密钥时拒绝启动。
	if n := len(key); n != 16 && n != 24 && n != 32 {
		return errors.New("缺少平台口令传输配置")
	}
	defer startPersonnelCleanup(db.Client)()
	mode, err := serveMode()
	if err != nil {
		return err
	}
	// 独立目录的权限点只在专用环境补齐，绝不清理企业现有记录。
	if err := seedServePermissions(db.Client, mode); err != nil {
		return err
	}
	bundle := wireServer(db.Client, key, mode)
	// 本地识别只使用启动装配的配置，停用或未就绪时停止函数为空操作。
	stopRecognition, _ := startPersonnelRecognition(db.Client, bundle.Platform)
	defer stopRecognition()
	return kratos.New(kratos.Name("hcm.admin"), kratos.Server(bundle.Server)).Run()
}

// serveMode 按启动环境选择唯一装配模式，冲突组合拒绝启动。
func serveMode() (directory.Mode, error) {
	mode := directory.LegacyMode
	if os.Getenv("PLAT_DIRECTORY_ONLY") == "1" {
		mode = directory.DirectoryMode
	}
	// 通用目录与账套整合只能二选一。
	if os.Getenv("PLAT_WORKSPACE") == "1" {
		if mode != directory.LegacyMode {
			return mode, errors.New("通用目录与整合模式不能同时启用")
		}
		mode = directory.WorkspaceMode
	}
	// 账套隔离只在整合模式内启用。
	if os.Getenv("PLAT_BOOKS") == "1" {
		if mode != directory.WorkspaceMode {
			return mode, errors.New("账套隔离只允许在整合模式中使用")
		}
		mode = directory.BooksMode
	}
	return mode, nil
}

// seedServePermissions 仅在非旧模式下补齐目录权限点，不清理企业记录。
func seedServePermissions(db *ent.Client, mode directory.Mode) error {
	if mode == directory.LegacyMode {
		return nil
	}
	ctx := viewer.NewSystemViewerContext(context.Background())
	return directory.SeedPermissions(ctx, db)
}
