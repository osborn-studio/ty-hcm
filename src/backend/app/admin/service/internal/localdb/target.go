// 部署库必须同时登记连接目标和环境标记，没有登记时只认本机开发库。
package localdb

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/startstage"
)

// 报错只用固定文案，不带连接串、口令、主机和库名。
var (
	errDeployed = errors.New("PLAT_DB_TARGET 与 PLAT_DB_MARK 须同时登记，并与 PLAT_DSN 的主机、端口和库名逐字相同")
	errMark     = errors.New("数据库的环境标记与 PLAT_DB_MARK 不同")
)

// target 是通过核对的连接目标。
type target struct {
	url  *url.URL // 连接地址
	mark string   // 库内必须存在的环境标记，本机开发库为空
}

// openTarget 没有登记部署库时沿用本机规则，登记后必须完全相同并带环境标记。
func openTarget(raw string, env func(string) string) (target, error) {
	allow, mark := env("PLAT_DB_TARGET"), env("PLAT_DB_MARK")
	if allow == "" && mark == "" {
		return localTarget(raw)
	}
	u, err := url.Parse(raw)
	// 只登记一项、地址不同或驱动环境会改写目标时都拒绝，解析错误含原文，不能外传。
	if allow == "" || mark == "" || err != nil || !deployedTarget(u, allow) || driverOverride(env) {
		return target{}, errDeployed
	}
	return target{url: u, mark: mark}, nil
}

// localTarget 本机正式入口只认开发库，不连接测试库。
func localTarget(raw string) (target, error) {
	u, err := url.Parse(raw)
	if err != nil || !validTarget(raw) || u.Path != "/plat_dev" {
		return target{}, errTarget
	}
	return target{url: u}, nil
}

// deployedTarget 核对主机、端口和库名与登记值逐字相同，本机两个库名不能登记为部署库。
func deployedTarget(u *url.URL, allow string) bool {
	if u.Scheme != "postgres" || u.Fragment != "" || u.RawQuery != "" && u.RawQuery != "sslmode=disable" {
		return false
	}
	name := strings.TrimPrefix(u.EscapedPath(), "/")
	// 每次只登记一台主机上的一个库，名称不含转义和层级。
	if u.Hostname() == "" || strings.Contains(u.Host, ",") || name == "" || strings.ContainsAny(name, "/%") || name == "plat_test" || name == "plat_dev" {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port > 0 && u.Host+"/"+name == allow
}

// driverOverride 驱动会用这些变量改写主机、服务或会话参数，能绕过登记和标记核对。
func driverOverride(env func(string) string) bool {
	return env("PGHOSTADDR") != "" || env("PGSERVICE") != "" || env("PGOPTIONS") != ""
}

// checkDatabase 连接后复核实际库名和环境标记，返回实例的总连接数。
func checkDatabase(ctx context.Context, db *sql.DB, path, mark string) (int, error) {
	var name, stored string
	var total int
	const q = "SELECT current_database(), current_setting('max_connections')::int, coalesce(current_setting('plat.mark', true), '')"
	// 驱动错误含主机、账号和库名，只换成固定文案。
	if err := db.QueryRowContext(ctx, q).Scan(&name, &total, &stored); err != nil {
		return 0, startstage.Mark(startstage.DBConnect, errTarget)
	}
	if "/"+name != path {
		return 0, startstage.Mark(startstage.DBTarget, errTarget)
	}
	// 本机开发库和测试库没有登记标记，不做这项核对。
	if mark != "" && stored != mark {
		return 0, startstage.Mark(startstage.DBMark, errMark)
	}
	return total, nil
}
