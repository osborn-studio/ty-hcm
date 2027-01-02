// 本地公共平台唯一后端服务入口。
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/netip"
	"os"
	"strings"

	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/startstage"
	"go-wind-admin/app/admin/service/internal/throttle"
	"go-wind-admin/pkg/entgo/viewer"
)

// main 不向控制台打印凭据、数据库串或第三方异常内容。
func main() {
	// 只写失败步骤的固定代号，含义见 BASELINE.md 的「部署配置」。
	if err := run(context.Background(), os.Args[1:]); err != nil {
		log.Fatalf("PLAT_START_FAILED stage=%s", startstage.Of(err))
	}
}

// run 不在启动和重启时重置数据。
func run(ctx context.Context, args []string) error {
	init, err := options(args)
	// 未识别的入口不连接数据库。
	if err != nil {
		return startstage.Mark(startstage.Command, err)
	}
	// 登记了部署库时不做本机引导，连接前就拒绝。
	if init && os.Getenv("PLAT_DB_TARGET") != "" {
		return startstage.Mark(startstage.Command, errInitDeployed)
	}
	// 签名在离线机器上执行，不连接数据库。
	if len(args) == 1 && args[0] == purgeSignCommand {
		return startstage.Mark(startstage.Command, signReclean(os.Getenv))
	}
	db, err := openRunDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return runWithDB(ctx, db, args, init)
}

// openRunDB 仅连接本机受控开发库或已登记的部署库，不执行迁移。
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
		return startstage.Mark(startstage.Command, bootstrap(ctx, db))
	}
	if len(args) == 1 && args[0] == "recover-admin" {
		return startstage.Mark(startstage.Command, recoverAdmin(ctx, db))
	}
	if len(args) == 1 && args[0] == "recover-personnel-purge" {
		return startstage.Mark(startstage.Command, recoverPersonnelPurge(ctx, db))
	}
	if handled, err := dispatchMaintCommand(ctx, db, args); handled {
		return startstage.Mark(startstage.Command, err)
	}
	// 配置命令读取受控文件并核验平台账号，执行后立即退出。
	if len(args) == 1 && args[0] == "personnel-config" {
		return startstage.Mark(startstage.Command, configurePersonnel(ctx, db))
	}
	return serve(db)
}

// serve 仅普通启动需要配置传输密钥。
func serve(db *localdb.Database) error {
	key, err := serveKey()
	if err != nil {
		return startstage.Mark(startstage.Config, err)
	}
	warnPersonnelKeys()
	warnBusinessFiles()
	// 旧备份没有再次清除前不开放服务。
	if err = guardPurgeLedger(context.Background(), db.Client); err != nil {
		return startstage.Mark(startstage.DBStale, err)
	}
	stop := startServeJobs(db.Client)
	// 与启动相反的顺序停止后台任务，避免退出时仍在办理。
	defer stop()
	mode, err := directoryMode()
	if err != nil {
		return startstage.Mark(startstage.Mode, err)
	}
	if err = seedDirectory(db, mode); err != nil {
		return startstage.Mark(startstage.DBSeed, err)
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

// trustedProxies 读取 PLAT_TRUSTED_PROXY，即同一部署中各层代理自己的网段，逗号分隔。
func trustedProxies() ([]netip.Prefix, error) {
	out, err := throttle.ParseProxies(os.Getenv("PLAT_TRUSTED_PROXY"))
	// 经本机网关转发又没有配置时，按来源的限制不生效，启动时提示一次。
	if err == nil && len(out) == 0 {
		log.Print("PLAT_TRUSTED_PROXY_UNSET 未配置代理网段，不读取转发头")
	}
	return out, err
}

// feishuLogin 开关打开并且配置齐全才装配飞书登录，否则返回空，只影响飞书入口，不阻止启动。
func feishuLogin(client *ent.Client, env func(string) string) *feishu.Login {
	cfg, bad := feishu.LoadConfig(env)
	// 日志只写变量名，不写内容。
	if len(bad) > 0 {
		log.Printf("FEISHU_LOGIN_OFF 飞书登录没有开启，请检查 %s", strings.Join(bad, "、"))
		return nil
	}
	return feishu.New(client, cfg, nil)
}

// agentAccess 读取 AI 接入的总开关并确认令牌表在不在。只影响这一项，不阻止启动。
func agentAccess(ctx context.Context, db *sql.DB, env func(string) string) agenttoken.Setup {
	out := agenttoken.Setup{Open: env("PLAT_AGENT_ACCESS") == "1"}
	ok, err := agenttoken.Installed(ctx, db)
	out.Installed = ok && err == nil
	if !out.Open || out.Installed {
		return out
	}
	// 固定写法，不带数据库地址和错误原文。
	reason := "SCHEMA"
	if err != nil {
		reason = "CHECK"
	}
	log.Printf("PLAT_AGENT_ACCESS_OFF reason=%s", reason)
	return out
}

// serveHTTP 启动唯一管理服务端口和随服务运行的后台识别。
func serveHTTP(db *localdb.Database, key string, mode directory.Mode) error {
	// 网段写错时拒绝启动，不能退回为不限来源。
	proxies, err := trustedProxies()
	if err != nil {
		return startstage.Mark(startstage.Proxy, err)
	}
	bundle, err := wireServer(db.Client, key, mode)
	if err != nil {
		return err
	}
	bundle.Platform.TrustedProxies = proxies
	bundle.Platform.Feishu = feishuLogin(db.Client, os.Getenv)
	bundle.Platform.OpenAgentAccess(agentAccess(context.Background(), db.MaintenanceSQL(), os.Getenv))
	bundle.Platform.AgentReads = service.NewAgentReads(bundle.Platform, bundle.Platform.Agent)
	// 本地识别只使用启动装配的配置，停用或未就绪时停止函数为空操作。
	stopRecognition, _ := startPersonnelRecognition(db.Client, bundle.Platform)
	defer stopRecognition()
	// 中断的到岗和合并要用同一份资料仓储接着办，装配完成后才能启动。
	stopResume, _ := startPersonnelEntryResume(db.Client, bundle.Platform)
	defer stopResume()
	// 两个检查路径只供部署内部探测。
	registerHealth(bundle, db)
	return runServer(bundle, directory.WaitPersonnelJobs)
}
