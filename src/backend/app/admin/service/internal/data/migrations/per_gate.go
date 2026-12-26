// 受控安装仅接收部署方签发、限库限模式的短期清单和恢复核验记录。
package migrations

import (
	"bytes"
	"context"
	// 安装进程只需要部署方公钥。
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
	"strings"
	"time"
)

// PERPermit 由隔离部署入口签发，在线安装进程不持有签名私钥。
type PERPermit struct {
	Database  string       // 目标数据库
	Schema    string       // 唯一安装模式
	Expires   int64        // 许可截止秒
	Fence     PERFence     // 安装身份及旧版本停写证明
	Before    PERInventory // 冻结时的版本及企业账面
	Restored  PERInventory // 恢复演练的实测结果
	Created   string       // 演练建表后、应用约束前的结构摘要
	Installed string       // 目标安装结构摘要
}

var errPERGate = errors.New("安装条件未通过，保持隔离")

// ReadPERPermit 先验原文签名再解码，不向日志输出清单、密钥或错误原文。
func ReadPERPermit(raw, key string) (PERPermit, error) {
	body, sig, ok := strings.Cut(raw, ".")
	if !ok {
		return PERPermit{}, errPERGate
	}
	decode := base64.StdEncoding.Strict().DecodeString
	pub, e1 := decode(key)
	data, e2 := decode(body)
	signature, e3 := decode(sig)
	if e1 != nil || e2 != nil || e3 != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, data, signature) { // 签名覆盖原始字节，验签成功才解析清单。
		return PERPermit{}, errPERGate
	}
	var p PERPermit
	parser := json.NewDecoder(bytes.NewReader(data))
	parser.DisallowUnknownFields()
	if parser.Decode(&p) != nil || parser.Decode(new(any)) != io.EOF || !p.valid() {
		return PERPermit{}, errPERGate
	}
	return p, nil
}

// valid 仅接受已知阶段、同一结构和逐企业恢复无差异的凭据。
func (p PERPermit) valid() bool {
	if p.Expires <= time.Now().Unix() || p.Database == "" || p.Schema == "" {
		return false
	}
	if p.Fence.Version == "0011" {
		if !p.guardTarget() {
			return false
		}
	} else if p.Before.Stage != "EMPTY" && p.Before.Stage != "0010" {
		return false
	}
	// 每一个阶段均须列明规范结构摘要。
	for _, digest := range []string{p.Created, p.Installed, p.Before.Fingerprint} {
		if _, err := hex.DecodeString(digest); len(digest) != 64 || err != nil {
			return false
		}
	}
	return p.matches(p.Restored)
}

// matches 账实一致仍需排除全部未核租约，过期本身不构成已结证据。
func (p PERPermit) matches(got PERInventory) bool {
	if got.Stage != p.Before.Stage || got.Fingerprint != p.Before.Fingerprint || len(PERDrift(p.Before, got)) != 0 {
		return false
	}
	for _, row := range got.Tenants {
		if row.Leases != 0 {
			return false
		}
	}
	return true
}

// PreparePER 扩展期维持既有提交边界，保护切换在单独一次加锁事务内完成。
func PreparePER(ctx context.Context, db *sql.DB, p PERPermit, create func() error) error {
	if db == nil || create == nil || !p.valid() {
		return errPERGate
	}
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(lock.Rollback)
	if p.Fence.Version == "0011" {
		return p.activateGuard(ctx, lock)
	}
	// 旧许可仍然走兼容扩展，不能进入目标切换。
	if err = p.expand(ctx, lock, db, create); err != nil {
		return err
	}
	return lock.Commit()
}

// expand 保留旧版先建表、再补保护的许可边界。
func (p PERPermit) expand(ctx context.Context, lock *sql.Tx, db *sql.DB, create func() error) error {
	if !p.acquire(ctx, lock) || !p.ready(ctx, db) { // 安装锁覆盖两个提交阶段，任一检查失败即停止。
		return errPERGate
	}
	if err := create(); err != nil {
		return errPERGate
	}
	return p.finish(ctx, db)
}

// acquire 固定实际库、模式与安装者，锁由事务结束自动释放。
func (p PERPermit) acquire(ctx context.Context, tx *sql.Tx) bool {
	const query = `SELECT current_database()=$1 AND current_schema()=$2 AND session_user=$3
 AND pg_try_advisory_xact_lock(hashtextextended('PER-install:'||current_schema(),0))`
	var ok bool
	return tx.QueryRowContext(ctx, query, p.Database, p.Schema, p.Fence.Installer).Scan(&ok) == nil && ok
}

// ready 执行前回读实际数据，不信任单独的部署声明。
func (p PERPermit) ready(ctx context.Context, db *sql.DB) bool {
	if VerifyPERFence(ctx, db, p.Fence) != nil {
		return false
	}
	now, err := CapturePER(ctx, db)
	return err == nil && p.matches(now) && p.valid()
}

// finish 即使建表返回成功也须在第二次提交前重新核验目录和停写条件。
func (p PERPermit) finish(ctx context.Context, db *sql.DB) error {
	got, err := InspectPER(ctx, db)
	if err != nil || got.Fingerprint != p.Created || !p.valid() || VerifyPERFence(ctx, db, p.Fence) != nil {
		return errPERGate
	}
	if err = Apply(ctx, db); err != nil {
		return errPERGate
	}
	return p.checkInstalled(ctx, db)
}

// checkInstalled 对照恢复清单与实装账面，结束前再验冻结。
func (p PERPermit) checkInstalled(ctx context.Context, db *sql.DB) error {
	after, err := CapturePER(ctx, db)
	if err != nil || after.Stage != "0010" || after.Fingerprint != p.Installed {
		return errPERGate
	}
	// 安装阶段不允许任何企业事实变化，结构指纹按对应阶段核验。
	for i := range after.Tenants {
		after.Tenants[i].Fingerprint = p.Before.Fingerprint
	}
	if len(PERDrift(p.Before, after)) != 0 || !p.valid() || VerifyPERFence(ctx, db, p.Fence) != nil {
		return errPERGate
	}
	return nil
}
