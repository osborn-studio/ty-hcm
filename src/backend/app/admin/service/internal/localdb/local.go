// Package localdb 为本机开发提供受限的 Ent 连接和显式初始化。
package localdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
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

// Open 仅打开已配置的开发库，不自动迁移数据。
func Open(ctx context.Context, raw string) (*Database, error) {
	if !validTarget(raw) {
		return nil, errTarget
	}
	u, _ := url.Parse(raw)
	if u.Path != "/plat_dev" {
		return nil, errTarget
	}
	return connect(ctx, u)
}

// 实际连接后复核数据库，连接异常不输出 DSN。
func connect(ctx context.Context, u *url.URL) (*Database, error) {
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		return nil, errTarget
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(15 * time.Minute)
	// 拒绝连接串与实际数据库不符的目标。
	var name string
	err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name)
	if err != nil || "/"+name != u.Path {
		_ = db.Close()
		return nil, errTarget
	}
	driver := entsql.OpenDB(dialect.Postgres, db)
	return &Database{Client: ent.NewClient(ent.Driver(driver)), db: db}, nil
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
