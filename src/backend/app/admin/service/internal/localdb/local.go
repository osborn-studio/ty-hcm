// Package localdb 为本机开发提供受限的 Ent 连接和显式初始化。
package localdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	// 建表和补充迁移共用同一连接池。
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/startstage"
)

// Database 生命周期仅覆盖当前进程，测试使用独立模式。
type Database struct {
	Client  *ent.Client // 唯一的 Ent 客户端
	db      *sql.DB     // 补充迁移使用的同一个连接池
	cleanup func()      // 清理本次创建的测试模式
}

var errTarget = errors.New("仅支持本机 PLAT 专用开发或测试库")

// 拒绝额外的连接参数，避免主机与数据库被覆盖。
func validTarget(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Fragment != "" {
		return false
	}
	if u.RawQuery != "" && u.RawQuery != "sslmode=disable" {
		return false
	}
	return u.Path == "/plat_test" || u.Path == "/plat_dev"
}

// Open 仅打开本机开发库或已登记的部署库，不自动迁移数据。
func Open(ctx context.Context, raw string) (*Database, error) {
	t, err := openTarget(raw, os.Getenv)
	if err != nil {
		return nil, startstage.Mark(startstage.DBTarget, err)
	}
	return connectMarked(ctx, t.url, t.mark)
}

// connect 连接本机测试库，不核对环境标记。
func connect(ctx context.Context, u *url.URL) (*Database, error) {
	return connectMarked(ctx, u, "")
}

// connectMarked 实际连接后复核数据库和环境标记，连接异常不输出 DSN。
func connectMarked(ctx context.Context, u *url.URL, mark string) (*Database, error) {
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		return nil, startstage.Mark(startstage.DBConnect, errTarget)
	}
	db.SetConnMaxLifetime(15 * time.Minute)
	if err = configurePool(ctx, db, u.Path, mark); err != nil {
		_ = db.Close()
		return nil, err
	}
	driver := entsql.OpenDB(dialect.Postgres, db)
	return &Database{Client: ent.NewClient(ent.Driver(driver)), db: db}, nil
}

// configurePool 复核实际数据库、环境标记及总连接数，给维护和其他进程保留至少三分之二的容量。
func configurePool(ctx context.Context, db *sql.DB, path, mark string) error {
	total, err := checkDatabase(ctx, db, path, mark)
	if err != nil {
		return err
	}
	// 未显式指定时也按实例实际总量限制。
	raw := os.Getenv("PLAT_DB_MAX_OPEN_CONNS")
	if raw == "" {
		raw = strconv.Itoa(min(30, total/3))
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > total/3 {
		return startstage.Mark(startstage.DBPool, errors.New("PLAT_DB_MAX_OPEN_CONNS 必须是正整数且不超过数据库总连接数的三分之一"))
	}
	db.SetMaxOpenConns(limit)
	return nil
}

// OpenTest 每次新建独立模式，测试结束仅移除本次创建的模式。
func OpenTest(ctx context.Context, raw string) (*Database, error) {
	if !validTarget(raw) {
		return nil, errTarget
	}
	u, _ := url.Parse(raw)
	if u.Path != "/plat_test" {
		return nil, errTarget
	}
	base, err := connect(ctx, u)
	if err != nil {
		return nil, err
	}
	// 每例创建独占模式，避免共用测试记录。
	name := "plat_" + strings.ToLower(rand.Text())
	if _, err = base.db.ExecContext(ctx, "CREATE SCHEMA "+pq.QuoteIdentifier(name)); err != nil {
		base.Close()
		return nil, err
	}
	// 建模式的连接不能作为第二个空闲客户端驻留，回收模式时再连接。
	base.db.SetMaxIdleConns(0)
	return isolated(ctx, u, base, name)
}

// 每个连接固定相同的模式名，防止并行测试相互影响。
func isolated(ctx context.Context, u *url.URL, base *Database, name string) (*Database, error) {
	cleanup := func() {
		defer base.Close()
		_, _ = base.db.Exec("DROP SCHEMA " + pq.QuoteIdentifier(name) + " CASCADE")
	}
	// 连接池中每一个会话都必须使用本次随机模式。
	q := u.Query()
	q.Set("search_path", name+",public")
	u.RawQuery = q.Encode()
	db, err := connect(ctx, u)
	if err != nil {
		cleanup()
		return nil, err
	}
	db.cleanup = cleanup
	return db, nil
}

// PERInventory 在只读事务中获得冻结或恢复后账面，不创建安装对象。
func (d *Database) PERInventory(ctx context.Context) (migrations.PERInventory, error) {
	return migrations.CapturePER(ctx, d.db)
}

// Prepare 仅本进程 OpenTest 创建且负责销毁的随机模式沿用独立测试安装流程。
func (d *Database) Prepare(ctx context.Context) error {
	create := func() error { return migrations.CreatePERCompatible(ctx, d.Client.Schema) }
	if d.cleanup != nil {
		if err := create(); err != nil {
			return err
		}
		return migrations.Apply(ctx, d.db)
	}
	// 持久库每次执行前都要从专用环境读取本次授权。
	p, err := migrations.ReadPERPermit(os.Getenv("PLAT_PER_PERMIT"), os.Getenv("PLAT_PER_VERIFY_KEY"))
	if err != nil {
		return err
	}
	// 原增量已安装的手写约束不能被建表步骤提前移除。保留 Ent 默认的列和索引保护。
	return d.prepareRecorded(ctx, p, func() error {
		return migrations.CreatePERCompatible(ctx, d.Client.Schema, schema.WithSkipChanges(schema.DropColumn|schema.DropIndex|schema.DropCheck|schema.DropForeignKey))
	})
}

// Close 先释放连接再回收测试模式。
func (d *Database) Close() {
	_ = d.Client.Close()
	if d.cleanup != nil {
		d.cleanup()
	}
}
