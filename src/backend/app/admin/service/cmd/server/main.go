// 本地公共平台唯一后端服务入口。
package main

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/go-kratos/kratos/v2"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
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
	key, err := serveKey()
	if err != nil {
		return err
	}
	stop := startServeJobs(db.Client)
	// 与启动相反的顺序停止后台任务，避免退出时仍在办理。
	defer stop()
	mode, err := serveMode()
	if err != nil {
		return err
	}
	if err := seedServePermissions(db.Client, mode); err != nil {
		return err
	}
	bundle := wireServer(db.Client, key, mode)
	// 本地识别只使用启动装配的配置，停用或未就绪时停止函数为空操作。
	stopRecognition, _ := startPersonnelRecognition(db.Client, bundle.Platform)
	defer stopRecognition()
	return kratos.New(kratos.Name("hcm.admin"), kratos.Server(bundle.Server)).Run()
}

// serveKey 仅接受平台口令传输的有效密钥长度。
func serveKey() (string, error) {
	key := os.Getenv("VITE_AES_KEY")
	// 未配置有效密钥时拒绝启动。
	if n := len(key); n != 16 && n != 24 && n != 32 {
		return "", errors.New("缺少平台口令传输配置")
	}
	return key, nil
}

// startServeJobs 先启动导出清理和专号到期停用，返回逆序停止函数。
func startServeJobs(client *ent.Client) func() {
	stopCleanup := startPersonnelCleanup(client)
	stopEntryExpiry, _ := startPersonnelEntryExpiry(client)
	// 先结束专号到期，再结束导出清理。
	return func() {
		stopEntryExpiry()
		stopCleanup()
	}
}

// serveMode 读取互斥的运行模式开关，组合冲突时拒绝启动。
func serveMode() (directory.Mode, error) {
	// 默认按原平台兼容模式启动。
	mode := directory.LegacyMode
	// 纯目录模式只能与未启用整合/账套同时出现。
	if os.Getenv("PLAT_DIRECTORY_ONLY") == "1" {
		mode = directory.DirectoryMode
	}
	// 整合模式不能叠加纯目录模式。
	if os.Getenv("PLAT_WORKSPACE") == "1" {
		if mode != directory.LegacyMode {
			return directory.LegacyMode, errors.New("通用目录与整合模式不能同时启用")
		}
		mode = directory.WorkspaceMode
	}
	// 账套隔离只允许在整合模式中启用。
	if os.Getenv("PLAT_BOOKS") == "1" {
		if mode != directory.WorkspaceMode {
			return directory.LegacyMode, errors.New("账套隔离只允许在整合模式中使用")
		}
		mode = directory.BooksMode
	}
	return mode, nil
}

// seedServePermissions 只给目录和整合模式补齐独立权限点，不清理旧记录。
func seedServePermissions(client *ent.Client, mode directory.Mode) error {
	if mode == directory.LegacyMode {
		return nil
	}
	ctx := viewer.NewSystemViewerContext(context.Background())
	return directory.SeedPermissions(ctx, client)
}
