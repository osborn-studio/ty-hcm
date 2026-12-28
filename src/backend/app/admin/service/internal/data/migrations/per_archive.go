// 冻结窗口的迁出账簿。原签发数据保持不可变，密文与映射先隔离提交。
package migrations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// PERPiece 是单一来源、单人、单用途的核准清单项，不含原文。
type PERPiece struct {
	Tenant  int64     // 企业
	Book    int64     // 来源账套
	Person  int64     // 已核人员
	Subject string    // 核准人员键
	Company string    // 归属公司
	Kind    string    // 原对象类别
	Row     int64     // 原记录号
	Field   string    // 原用途
	Edition int64     // 已核版本
	Command int64     // 迁出指令
	File    int64     // 原文件
	Version string    // 文件版本
	Digest  string    // 原签发摘要
	Proof   string    // 核准依据
	Due     time.Time // 不延长原保留期限
}

// archiveDigest 仅在隔离区比较，既不记录原件，也不返回原文。
func archiveDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// stage 在同一事务锁定旧记录并验读实际落库的密文，错误统一回滚。
func (p PERPiece) stage(ctx context.Context, db *sql.DB, v *envelope.Envelope, data []byte) (int64, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return 0, errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 首次迁出与恢复均须核对来源和归属。
	if !p.proven(ctx, tx) {
		return 0, errPERGate
	}
	id, err := p.record(ctx, tx, v, data)
	// 先认证密文再结束本次数据库事务。
	if err != nil || !p.verified(ctx, tx, v, id) || tx.Commit() != nil {
		return 0, errPERGate
	}
	return id, nil
}

// Validate 只读核对来源、期限和已有映射，不写任何记录。
func (p PERPiece) Validate(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errPERGate
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 预检失败即整件拒绝，不留下部分写入。
	if !p.proven(ctx, tx) {
		return errPERGate
	}
	return nil
}

// proven 原签发凭据、指令和已核主体必须仍与部署清单相符。
func (p PERPiece) proven(ctx context.Context, tx *sql.Tx) bool {
	if p.Proof == "" || p.Company == "" || p.Edition <= 0 || p.Due.IsZero() {
		return false
	}
	start, ok := p.provenSource(ctx, tx)
	if !ok {
		return false
	}
	// 已有映射按库内依据和到期日核对，续跑和恢复不得改写。
	mapped, match := p.mapped(ctx, tx)
	if mapped {
		return match
	}
	return !p.Due.Before(start)
}

// provenSource 核对来源行、主体和旧指令，返回库内能查到的业务起算时刻。
func (p PERPiece) provenSource(ctx context.Context, tx *sql.Tx) (time.Time, bool) {
	var start time.Time
	var ok bool
	var err error
	switch p.Kind {
	case "FILE":
		err = tx.QueryRowContext(ctx, sourceFile8, p.Tenant, p.Book, p.Row, p.File, p.Version,
			p.Digest, p.Person, p.Subject, p.Command).Scan(&ok, &start)
	case "ARTIFACT":
		err = tx.QueryRowContext(ctx, artifactProven8, p.Tenant, p.Book, p.Row, p.File, p.Version,
			p.Digest, p.Person, p.Subject, p.Command, p.Proof).Scan(&ok, &start)
	default:
		return start, false
	}
	return start, err == nil && ok
}

// mapped 已有映射的依据和到期日必须与库内完全一致，续跑与恢复不得改写。
func (p PERPiece) mapped(ctx context.Context, tx *sql.Tx) (bool, bool) {
	const q = `SELECT m.proof_ref=$6 AND r.due_at=$7 FROM hcm_per_archive_map m
 LEFT JOIN hcm_per_retention r ON (r.tenant_id,r.secret_id)=(m.tenant_id,m.secret_id)
 WHERE m.tenant_id=$1 AND m.object_kind=$2 AND m.row_id=$3 AND m.field_code=$4 AND m.edition=$5 FOR UPDATE OF m`
	var match bool
	err := tx.QueryRowContext(ctx, q, p.Tenant, p.Kind, p.Row, p.Field, p.Edition, p.Proof, p.Due).Scan(&match)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false
	}
	return true, err == nil && match
}

// record 已有记录无论处于哪个清除阶段都不得重新建档。
func (p PERPiece) record(ctx context.Context, tx *sql.Tx, v *envelope.Envelope, data []byte) (int64, error) {
	const q = `SELECT coalesce(secret_id,0) FROM hcm_per_archive_map WHERE tenant_id=$1 AND object_kind=$2
 AND row_id=$3 AND field_code=$4 AND edition=$5 FOR UPDATE`
	var id int64
	err := tx.QueryRowContext(ctx, q, p.Tenant, p.Kind, p.Row, p.Field, p.Edition).Scan(&id)
	// 仅确实不存在映射才允许生成密文。
	if err != sql.ErrNoRows {
		return id, err
	}
	if len(data) == 0 || archiveDigest(data) != p.Digest {
		return 0, errPERGate
	}
	ref := envelope.SecretRef{Tenant: p.Tenant, UID: rand.Text(), Item: p.Field, Version: v.Version()}
	cipher, err := v.Seal(ref, data)
	if err != nil {
		return 0, errPERGate
	}
	return p.insert(ctx, tx, ref, cipher)
}

// insert 密封、封闭用途和原件映射一起提交。
func (p PERPiece) insert(ctx context.Context, tx *sql.Tx, ref envelope.SecretRef, cipher []byte) (int64, error) {
	const q = `WITH saved AS (
 INSERT INTO hcm_per_secret (tenant_id,uid,item,person_id,command_id,cipher,key_version,digest,erase_state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'SEALED') RETURNING id
 ), scope AS (
 INSERT INTO hcm_per_retention(tenant_id,company_key,book_id,secret_id,subject_key,scope_key,from_at,due_at,state,closed_at)
 SELECT $1,$9,$10,id,$11,$3,now(),$12,'CLOSED',now() FROM saved RETURNING secret_id)
 INSERT INTO hcm_per_archive_map(tenant_id,object_kind,row_id,field_code,edition,original_digest,proof_ref,secret_id,state,command_id)
 SELECT $1,$13,$14,$3,$15,$8,$16,secret_id,'ISOLATED',$5 FROM scope RETURNING secret_id`
	var id int64
	// 原件版本、期限和核准凭据明确绑定到这一份使用事项。
	err := tx.QueryRowContext(ctx, q, p.Tenant, ref.UID, p.Field, p.Person, p.Command, cipher, ref.Version, p.Digest,
		p.Company, p.Book, p.Subject, p.Due, p.Kind, p.Row, p.Edition, p.Proof).Scan(&id)
	return id, err
}

// readPiece 只读取本次封闭映射，不给已清除或正在清除的资料重新开口。
const readPiece = `SELECT s.uid,s.key_version,s.cipher FROM hcm_per_archive_map m
 JOIN hcm_per_secret s ON (s.tenant_id,s.id)=(m.tenant_id,m.secret_id)
 JOIN hcm_per_retention r ON (r.tenant_id,r.secret_id)=(s.tenant_id,s.id)
 WHERE m.tenant_id=$1 AND m.secret_id=$2 AND m.field_code=$3 AND m.object_kind=$4 AND m.row_id=$5
 AND m.edition=$6 AND m.command_id=$7 AND m.original_digest=$8 AND m.proof_ref=$9
 AND m.state IN ('ISOLATED','MOVED') AND s.person_id=$10 AND s.command_id=m.command_id
 AND s.item=m.field_code AND s.digest=m.original_digest AND s.erase_state='SEALED'
 AND s.purged_at IS NULL AND s.object_key IS NULL
 -- 只在已迁出、原期限已过且尚未销毁时，允许验读本次清除代次。
 AND (s.erase_epoch=0 OR (s.erase_epoch=1 AND m.state='MOVED' AND r.due_at<=now() AND s.version=2))
 AND r.company_key=$11 AND r.book_id=$12 AND r.subject_key=$13 AND r.due_at=$14
 AND r.scope_key=m.field_code AND r.state='CLOSED' AND r.closed_at IS NOT NULL
 FOR UPDATE OF m,s,r`

// verified 原件摘要须等于从数据库取回、认证解密后的实际字节摘要。
func (p PERPiece) verified(ctx context.Context, tx *sql.Tx, v *envelope.Envelope, id int64) bool {
	ref := envelope.SecretRef{Tenant: p.Tenant, Item: p.Field}
	var cipher []byte
	err := tx.QueryRowContext(ctx, readPiece, p.Tenant, id, p.Field, p.Kind, p.Row, p.Edition, p.Command, p.Digest,
		p.Proof, p.Person, p.Company, p.Book, p.Subject, p.Due).Scan(&ref.UID, &ref.Version, &cipher)
	if err != nil {
		return false
	}
	plain, err := v.Open(ref, cipher)
	// 不向外部暴露中间缓存。
	defer clear(plain)
	return err == nil && archiveDigest(plain) == p.Digest
}

// sourceFile8 文件归属、版本及摘要必须来自旧修订，已移除的资料不能复活；原指令须已完成。
const sourceFile8 = `SELECT true, f.created_at FROM hcm_file_ref f
 JOIN hcm_per_person u ON u.tenant_id=f.tenant_id AND u.id=$7 AND u.person_key=$8
 JOIN hcm_command c ON c.tenant_id=f.tenant_id AND c.book_id=f.book_id AND c.id=$9 AND c.outcome='COMPLETED'
 WHERE f.tenant_id=$1 AND f.book_id=$2 AND f.id=$3 AND f.file_id=$4 AND f.file_version=$5
 AND f.content_digest=$6 AND left(f.slot_key,4)='PER_' AND f.removed_at IS NULL
 FOR UPDATE OF f`

// artifactProven8 签发件首次迁出以库内归档凭证核对清单依据，不以取件截止作保存期限。
// 导入导出的受理指令只记 ACCEPTED，签发完成以件本身的 ISSUED 状态和归档凭证为准，不按指令结果核对。
const artifactProven8 = `SELECT true, a.created_at FROM hcm_per_artifact a
 JOIN hcm_per_person u ON u.tenant_id=a.tenant_id AND u.id=$7 AND u.person_key=$8
 JOIN hcm_command c ON c.tenant_id=a.tenant_id AND c.book_id=a.book_id AND c.id=$9
 WHERE a.tenant_id=$1 AND a.book_id=$2 AND a.id=$3 AND a.file_id=$4 AND a.file_version=$5
 AND a.digest=$6 AND a.state='ISSUED' AND a.archive_ref IS NOT NULL AND a.archive_ref=$10
 FOR UPDATE OF a`
