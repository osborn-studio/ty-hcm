// 签发建库许可之前的只读清点和隔离演练。这里不签名，也不读取许可。
package localdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"

	// 建表参数与正式安装相同。
	"entgo.io/ent/dialect/sql/schema"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// 报错只用固定文案，不带库名、账号和驱动原文。
var (
	errScope    = errors.New("读不到目标库的库名、模式或安装账号")
	errRehearse = errors.New("演练没有通过，只能在测试库里新建的空模式上演练")
)

// PERScope 是许可要绑定的实际位置和身份，都由数据库回答，不取自配置。
type PERScope struct {
	Database  string // 库名
	Schema    string // 安装模式，没有可用模式时为空
	Installer string // 当前登录账号，也就是安装账号
	Mark      string // 库内环境标记，没有设置时为空
	Server    int    // 数据库版本号，例如 170012
}

// PERRehearsal 是隔离演练各阶段实测的结构。
type PERRehearsal struct {
	Server    int                     // 演练库的版本号
	Empty     migrations.PERInventory // 开始前的空模式
	Created   migrations.PERInventory // 建表后、补充约束前
	Installed migrations.PERInventory // 第一步完成
	Guarded   migrations.PERInventory // 第二步完成
}

// perScopeQuery 一次读出全部位置信息，不访问业务表。
const perScopeQuery = `SELECT current_database(), coalesce(current_schema(), ''), session_user,
 coalesce(current_setting('plat.mark', true), ''), current_setting('server_version_num')::int`

// PERScope 在只读事务里读取实际的库、模式和安装账号。
func (d *Database) PERScope(ctx context.Context) (PERScope, error) {
	var s PERScope
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, errScope
	}
	defer cleanup.Finish(tx.Rollback)
	if tx.QueryRowContext(ctx, perScopeQuery).Scan(&s.Database, &s.Schema, &s.Installer, &s.Mark, &s.Server) != nil {
		return PERScope{}, errScope
	}
	return s, nil
}

// PERFenceReady 用安装时的同一条规则核对停用账号和其他可写账号，只读不改。
func (d *Database) PERFenceReady(ctx context.Context, installer string, retired []string) error {
	fence := migrations.PERFence{Installer: installer, Retired: retired, Version: "0010", Frozen: true}
	return migrations.VerifyPERFence(ctx, d.db, fence)
}

// RehearsePER 在本进程新建的随机模式里真装两步，持久库一律拒绝。
func (d *Database) RehearsePER(ctx context.Context) (PERRehearsal, error) {
	var r PERRehearsal
	if d.cleanup == nil {
		return r, errRehearse
	}
	scope, err := d.PERScope(ctx)
	if err != nil {
		return r, err
	}
	r.Server = scope.Server
	// 两步之间的结构都要实测，不能用登记值代替。
	if err = d.rehearseTables(ctx, &r); err != nil {
		return PERRehearsal{}, err
	}
	if r.Guarded, err = d.rehearseGuard(ctx, scope, r.Installed); err != nil {
		return PERRehearsal{}, err
	}
	return r, nil
}

// rehearseTables 演练第一步，建表参数与正式安装相同，分别记下三个时刻的结构。
func (d *Database) rehearseTables(ctx context.Context, r *PERRehearsal) error {
	var err error
	if r.Empty, err = d.PERInventory(ctx); err != nil || r.Empty.Stage != "EMPTY" {
		return errRehearse
	}
	keep := schema.WithSkipChanges(schema.DropColumn | schema.DropIndex | schema.DropCheck | schema.DropForeignKey)
	if err = migrations.CreatePERCompatible(ctx, d.Client.Schema, keep); err != nil {
		return errRehearse
	}
	if r.Created, err = d.PERInventory(ctx); err != nil {
		return errRehearse
	}
	// 补充约束后必须是已登记的版本，否则正式安装也会停在一半。
	if err = migrations.Apply(ctx, d.db); err != nil {
		return errRehearse
	}
	if r.Installed, err = d.PERInventory(ctx); err != nil || r.Installed.Stage != "0010" {
		return errRehearse
	}
	return nil
}

// rehearseGuard 用正式的切换入口演练第二步，所需的停用账号临时建立，用完删除。
func (d *Database) rehearseGuard(ctx context.Context, s PERScope, before migrations.PERInventory) (migrations.PERInventory, error) {
	role := "rehearse_" + strings.ToLower(rand.Text())
	if _, err := d.db.ExecContext(ctx, "CREATE ROLE "+pq.QuoteIdentifier(role)+" NOLOGIN"); err != nil {
		return before, errRehearse
	}
	// 演练被取消时也要删掉临时账号。
	defer cleanup.Finish(func() error {
		_, err := d.db.ExecContext(context.WithoutCancel(ctx), "DROP ROLE "+pq.QuoteIdentifier(role))
		return err
	})
	p := rehearsalPermit(s, before, role)
	// 第二步不建表，走到建表就说明用错了入口。
	if err := migrations.PreparePER(ctx, d.db, p, func() error { return errRehearse }); err != nil {
		return before, errRehearse
	}
	after, err := d.PERInventory(ctx)
	if err != nil || after.Stage != "0011" || after.Fingerprint != p.Installed {
		return before, errRehearse
	}
	return after, nil
}

// rehearsalPermit 只在本进程内使用，没有签名，不能拿去安装别的库。
func rehearsalPermit(s PERScope, before migrations.PERInventory, role string) migrations.PERPermit {
	return migrations.PERPermit{Database: s.Database, Schema: s.Schema, Expires: time.Now().Add(time.Hour).Unix(),
		Before: before, Restored: before, Created: before.Fingerprint, Installed: migrations.PERGuardFingerprint(),
		Fence: migrations.PERFence{Installer: s.Installer, Retired: []string{role}, Version: "0011", Frozen: true}}
}
