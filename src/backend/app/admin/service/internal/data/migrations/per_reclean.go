// 保护库只复清从旧备份恢复的单份物理副本，不签发开放许可或重新建立密文。
package migrations

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"os"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// PERReclean 由隔离恢复方按连续核验至最新水位的迁出或清除回执单独签发。
type PERReclean struct {
	Conversion PERConversion // 原签发凭据、部署范围及短期停写许可
	Isolated   bool          // 恢复区已隔离
	Through    int64         // 本次连续核清水位
	Receipt    string        // 迁出证明或快照外已核清除回执
	Location   string        // 原登记文件键的摘要，不传路径
	Secret     int64         // 迁出密文的原编号
	UID        string        // 原不可变身份
	Epoch      int32         // 当前清除代次
	Version    int64         // 回执对应的行版本
	State      string        // 只允许已迁出或已清除
}

// Reclean 持安装互斥直至目录刷盘和回读完成，开放仍由 PreparePER 独立盘点。
func (p PERReclean) Reclean(ctx context.Context, db *sql.DB, a PERApproval, latest func(context.Context, PERReclean) (int64, error)) error {
	if db == nil || latest == nil || !p.signed(a) {
		return errPERGate
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 在隔离和安装互斥确认前，不读取文件或密文。
	if !p.frozen(ctx, tx) {
		return errPERGate
	}
	f, err := p.registered(ctx, tx)
	if err != nil || !p.evidence(ctx, tx, a) {
		return errPERGate
	}
	// 复核库外水位，旧清单即使签名仍有效也不能用于更新后的原件。
	if !p.current(ctx, latest) || !p.Conversion.Piece.closed(ctx, f) {
		return errPERGate
	}
	return tx.Commit()
}

// current 由独立凭据保管方核实本件回执和最新企业水位，不信任恢复库自行声明。
func (p PERReclean) current(ctx context.Context, latest func(context.Context, PERReclean) (int64, error)) bool {
	now, err := latest(ctx, p)
	return err == nil && now == p.Through && time.Now().Unix() < p.Conversion.Expires
}

// signed 复清许可覆盖原定位和实际回执，不能借用兼容期迁出签章。
func (p PERReclean) signed(a PERApproval) bool {
	if !p.Isolated || p.Through <= 0 || p.Secret <= 0 || p.UID == "" || p.Receipt == "" || p.Conversion.Expires <= time.Now().Unix() {
		return false
	}
	body, err := json.Marshal(p)
	return err == nil && len(a.Public) == ed25519.PublicKeySize && ed25519.Verify(a.Public, body, a.Signature)
}

// frozen 仅处理已完成切换的完整保护库，锁定文件与全部可能新增引用的来源。
func (p PERReclean) frozen(ctx context.Context, tx *sql.Tx) bool {
	c := p.Conversion
	permit := PERPermit{Database: c.Database, Schema: c.Schema, Fence: c.Fence}
	if !permit.acquire(ctx, tx) {
		return false
	}
	if _, err := tx.ExecContext(ctx, lockGuardDDL); err != nil || checkPERFence(ctx, tx, c.Fence, "0011") != nil {
		return false
	}
	inv, err := inspectPER(ctx, tx)
	return err == nil && inv.Stage == "0011" && inv.Fingerprint == PERGuardFingerprint() && c.noLease(ctx, tx, inv.Fingerprint)
}

// registered 只用登记在本企业的原文件位置，拒绝混用旧签章、共享文件或替换后的定位。
func (p PERReclean) registered(ctx context.Context, tx *sql.Tx) (archiveFile8, error) {
	src := archiveFile8{root: os.Getenv("PLAT_PER_MATERIAL_DIR")}
	v := p.Conversion.Piece
	const q = `SELECT file_guid FROM files WHERE tenant_id=$1 AND id=$2 AND content_hash=$3 AND provider='LOCAL'`
	if tx.QueryRowContext(ctx, q, v.Tenant, v.File, v.Digest).Scan(&src.key) != nil || archiveDigest([]byte(src.key)) != p.Location || !v.exclusive(ctx, tx, src) {
		return archiveFile8{}, errPERGate
	}
	return src, nil
}

// evidence 已迁出件仍须验读现存密文。已销毁件只核销毁凭据及空载体，绝不重建。
func (p PERReclean) evidence(ctx context.Context, tx *sql.Tx, a PERApproval) bool {
	v := p.Conversion.Piece
	if !p.matches(ctx, tx) {
		return false
	}
	switch p.State {
	case "MOVED":
		return p.Receipt == v.Proof && a.Vault != nil && v.proven(ctx, tx) && v.verified(ctx, tx, a.Vault, p.Secret)
	case "CLEARED":
		return p.Epoch == 1 && !v.Due.After(time.Now()) && v.approvedSource(ctx, tx)
	}
	return false
}

// restoredReceipt 同人、同一原件、原期限、库外回执和数据库状态必须逐一相符。
const restoredReceipt = `SELECT count(*)=1 FROM hcm_per_archive_map m
 JOIN hcm_per_secret s ON (s.tenant_id,s.id,s.item,s.command_id,s.digest)
    =(m.tenant_id,m.secret_id,m.field_code,m.command_id,m.original_digest)
 JOIN hcm_per_retention r ON (r.tenant_id,r.secret_id,r.scope_key)=(s.tenant_id,s.id,s.item)
 WHERE (m.tenant_id,m.secret_id,m.field_code,m.object_kind,m.row_id,m.edition,m.command_id,m.original_digest,m.proof_ref)
    =($1,$2,$3,$4,$5,$6,$7,$8,$9)
 AND s.person_id=$10 AND (r.company_key,r.book_id,r.subject_key,r.due_at)=($11,$12,$13,$14)
 AND r.state='CLOSED' AND r.closed_at IS NOT NULL AND s.object_key IS NULL
 AND (s.uid,s.erase_epoch,s.version,m.state)=($15,$16,$17,$18)
 AND ((m.state='MOVED' AND s.erase_state='SEALED' AND s.purged_at IS NULL AND s.cipher IS NOT NULL)
 OR (m.state='CLEARED' AND s.erase_state='PURGED' AND s.purged_at IS NOT NULL AND s.cipher IS NULL))`

// matches 受控清单中的行号不能替代旧签发件的真实业务身份。
func (p PERReclean) matches(ctx context.Context, tx *sql.Tx) bool {
	v := p.Conversion.Piece
	var ok bool
	err := tx.QueryRowContext(ctx, restoredReceipt, v.Tenant, p.Secret, v.Field, v.Kind, v.Row, v.Edition, v.Command, v.Digest,
		v.Proof, v.Person, v.Company, v.Book, v.Subject, v.Due, p.UID, p.Epoch, p.Version, p.State).Scan(&ok)
	return err == nil && ok
}
