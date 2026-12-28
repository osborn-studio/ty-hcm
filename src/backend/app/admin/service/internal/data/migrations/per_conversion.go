// 仅部署端在已冻结窗口内触发受控迁出，正常启动不会自动迁移或放开访问。
package migrations

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"os"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// PERConversion 由受控清单签发端逐件核准，不传递任何原文或路径。
type PERConversion struct {
	Database string   // 目标专库
	Schema   string   // 目标模式
	Fence    PERFence // 旧写者与租约隔离
	Piece    PERPiece // 审计清单中唯一归属的原件
	Expires  int64    // 截止秒
}

// PERApproval 公钥和密钥设施仅由独立部署配置注入，不能从清单加载。
type PERApproval struct {
	Public    ed25519.PublicKey  // 登记签发公钥
	Signature []byte             // 受控签章
	Vault     *envelope.Envelope // 已验证的加密设施
}

// CheckWindow 在整单预检时复用执行围栏，结束即释放锁，迁出时仍须锁内重核。
func (c PERConversion) CheckWindow(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errPERGate
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 同时校验有效期、目标库和模式、旧写者停用、目录版本与未清租约。
	if !c.frozen(ctx, db, tx) {
		return errPERGate
	}
	return nil
}

// Transfer 先核签章、冻结和版本锁。重启始终从旧引用核实，不重写原件。
func (c PERConversion) Transfer(ctx context.Context, db *sql.DB, a PERApproval) error {
	body, err := json.Marshal(c)
	// 明确身份之后才允许使用库连接。
	if err != nil || db == nil || a.Vault == nil || len(a.Public) != ed25519.PublicKeySize || !ed25519.Verify(a.Public, body, a.Signature) {
		return errPERGate
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 持有安装互斥直到原件与提交后的密文复核完成。
	if !c.frozen(ctx, db, tx) {
		return errPERGate
	}
	if c.moveRegistered(ctx, db, tx, a) != nil {
		return errPERGate
	}
	return tx.Commit()
}

// moveRegistered 只在部署配置的私有目录内解析库中已登记的文件键。
func (c PERConversion) moveRegistered(ctx context.Context, db *sql.DB, tx *sql.Tx, a PERApproval) error {
	src := archiveFile8{root: os.Getenv("PLAT_PER_MATERIAL_DIR")}
	const q = `SELECT file_guid FROM files WHERE tenant_id=$1 AND id=$2 AND content_hash=$3 AND provider='LOCAL'`
	if tx.QueryRowContext(ctx, q, c.Piece.Tenant, c.Piece.File, c.Piece.Digest).Scan(&src.key) != nil {
		return errPERGate
	}
	return c.Piece.move(ctx, db, a.Vault, src)
}

// frozen 三份核实必须同时成立，旧租约含过期未确认项。
func (c PERConversion) frozen(ctx context.Context, db *sql.DB, tx *sql.Tx) bool {
	permit := PERPermit{Database: c.Database, Schema: c.Schema, Fence: c.Fence}
	if c.Expires <= time.Now().Unix() || !permit.acquire(ctx, tx) || VerifyPERFence(ctx, db, c.Fence) != nil {
		return false
	}
	inv, err := inspectPER(ctx, tx)
	// 只允许结构已批准的兼容阶段。
	if err != nil || inv.Fingerprint != per0007TrustedFingerprint || inv.Stage != "0010" {
		return false
	}
	return c.noLease(ctx, tx, inv.Fingerprint)
}

// noLease 企业必须存在，不明租约阻止清除旧件。
func (c PERConversion) noLease(ctx context.Context, tx *sql.Tx, fp string) bool {
	rows, err := readPERTenants(ctx, tx, fp)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if row.Tenant == c.Piece.Tenant {
			return row.Leases == 0 && c.Expires > time.Now().Unix()
		}
	}
	return false
}
