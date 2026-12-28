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
	db, err := openRunDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return runWithDB(ctx, db, args, init)
}

// openRunDB 仅连接本机受控开发库，不执行迁移。
func openRunDB(ctx context.Context) (*localdb.Database, error) {
	db, err := localdb.Open(ctx, os.Getenv("PLAT_DSN"))
	if err != nil {
		return nil, err
	}
	return db, nil
}

// runWithDB 按已识别入口分发到引导、恢复、维护或 HTTP 服务。
func runWithDB(ctx context.Context, db *localdb.Database, args []string, init bool) error {
	// 引导与运维命令执行后立即退出，不开放 HTTP。
	if init {
		return bootstrap(ctx, db)
	}
	if len(args) == 1 && args[0] == "recover-admin" {
		return recoverAdmin(ctx, db)
	}
	if len(args) == 1 && args[0] == "recover-personnel-purge" {
		return recoverPersonnelPurge(ctx, db)
	}
	if handled, err := dispatchMaintCommand(ctx, db, args); handled {
		return err
	}
	// 配置命令读取受控文件并核验平台账号，执行后立即退出。
	if len(args) == 1 && args[0] == "personnel-config" {
		return configurePersonnel(ctx, db)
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
	mode, err := directoryMode()
	if err != nil {
		return err
	}
	if err = seedDirectory(db, mode); err != nil {
		return err
	}
	return serveHTTP(db, key, mode)
}

// serveKey 校验平台口令传输配置，缺失时拒绝启动。
func serveKey() (string, error) {
	key := os.Getenv("VITE_AES_KEY")
	// 未配置有效密钥时拒绝启动。
	if n := len(key); n != 16 && n != 24 && n != 32 {
		return "", errors.New("缺少平台口令传输配置")
	}
	return key, nil
}

// startServeJobs 启动人事后台任务和专号到期停用，返回逆序停止函数。
func startServeJobs(client *ent.Client) func() {
	stopBackground := startPersonnelBackground(client)
	stopEntryExpiry, _ := startPersonnelEntryExpiry(client)
	// 先结束专号到期，再等待其他人事任务停止。
	return func() {
		stopEntryExpiry()
		stopBackground()
	}
}

// directoryMode 读取独立目录、整合和账套隔离的互斥开关。
func directoryMode() (directory.Mode, error) {
	mode := directory.LegacyMode
	// 纯目录模式只能与未启用整合/账套同时出现。
	if os.Getenv("PLAT_DIRECTORY_ONLY") == "1" {
		mode = directory.DirectoryMode
	}
	// 整合模式不能叠加纯目录模式。
	if os.Getenv("PLAT_WORKSPACE") == "1" {
		if mode != directory.LegacyMode {
			return mode, errors.New("通用目录与整合模式不能同时启用")
		}
		mode = directory.WorkspaceMode
	}
	// 隔离启动仍要求整合工作台。
	if os.Getenv("PLAT_BOOKS") == "1" {
		if mode != directory.WorkspaceMode {
			return mode, errors.New("账套隔离只允许在整合模式中使用")
		}
		mode = directory.BooksMode
	}
	return mode, nil
}

// seedDirectory 为独立目录补齐权限点，绝不清理企业现有记录。
func seedDirectory(db *localdb.Database, mode directory.Mode) error {
	if mode == directory.LegacyMode {
		return nil
	}
	ctx := viewer.NewSystemViewerContext(context.Background())
	return directory.SeedPermissions(ctx, db.Client)
}

// serveHTTP 启动唯一管理服务端口和随服务运行的后台识别。
func serveHTTP(db *localdb.Database, key string, mode directory.Mode) error {
	bundle, err := wireServer(db.Client, key, mode)
	if err != nil {
		return err
	}
	// 本地识别只使用启动装配的配置，停用或未就绪时停止函数为空操作。
	stopRecognition, _ := startPersonnelRecognition(db.Client, bundle.Platform)
	defer stopRecognition()
	return kratos.New(kratos.Name("hcm.admin"), kratos.Server(bundle.Server)).Run()
}
