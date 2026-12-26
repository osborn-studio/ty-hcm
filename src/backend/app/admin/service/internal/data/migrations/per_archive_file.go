// 冻结后的本地受控文件迁出。只有验读已经提交的密文后才允许清旧。
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// archiveLimit8 对齐原始材料上传的 20 MiB 单件上限。
const archiveLimit8 = 20 << 20

// archiveFile8 根来自受控设置，键只从已核文件行取得。
type archiveFile8 struct {
	root string // 私有绝对目录
	key  string // 不含文件名的随机存储键
}

// oldObject8 只对当前已核原件执行迁出，不向上层提供任意路径。
type oldObject8 interface {
	location() archiveFile8
	retire(context.Context) error
}

// archiveKey8 与旧材料存储使用同一种随机键。
var archiveKey8 = regexp.MustCompile("^[A-Z2-7]{26}$")

// location 保留同一文件的定位信息。
func (f archiveFile8) location() archiveFile8 { return f }

// open 只接受受控根内的单级随机键。
func (f archiveFile8) open() (*os.Root, error) {
	if !filepath.IsAbs(f.root) || !archiveKey8.MatchString(f.key) {
		return nil, errPERGate
	}
	return os.OpenRoot(f.root)
}

// read 区分物理缺失和读取故障，缺失只能由已提交映射恢复。
func (f archiveFile8) read() ([]byte, error) {
	root, err := f.open()
	if err != nil {
		return nil, errPERGate
	}
	defer cleanup.Finish(root.Close)
	info, err := root.Lstat(f.key)
	// 缺失不等同于已迁出，调用方仍要核实映射。
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > archiveLimit8 {
		return nil, errPERGate
	}
	return f.readRegular(root, info)
}

// readRegular 从已核根限长读取，防止核验后大小变化。
func (f archiveFile8) readRegular(root *os.Root, info os.FileInfo) ([]byte, error) {
	file, err := root.Open(f.key)
	if err != nil {
		return nil, errPERGate
	}
	defer cleanup.Finish(file.Close)
	data, err := io.ReadAll(io.LimitReader(file, archiveLimit8+1))
	if err != nil || int64(len(data)) != info.Size() {
		clear(data)
		return nil, errPERGate
	}
	return data, nil
}

// retire 只删除当前已经核实的原对象，目录变更必须刷盘。
func (f archiveFile8) retire(ctx context.Context) error {
	root, err := f.open()
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(root.Close)
	dir, err := root.Open(".")
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(dir.Close)
	// 冻结窗口内没有其他写者。
	if ctx.Err() != nil || root.Remove(f.key) != nil || dir.Sync() != nil {
		return errPERGate
	}
	return nil
}

// move 先将密文和隔离记录持久化，再处理可能被中断的受控删除。
func (p PERPiece) move(ctx context.Context, db *sql.DB, v *envelope.Envelope, src oldObject8) error {
	raw, err := src.location().read()
	if err != nil {
		return errPERGate
	}
	defer clear(raw)
	// 先验证登记及摘要，拒绝串件。
	if !p.exclusive(ctx, db, src.location()) || raw != nil && archiveDigest(raw) != p.Digest {
		return errPERGate
	}
	id, err := p.stage(ctx, db, v, raw)
	if err != nil {
		return errPERGate
	}
	return p.finishMove(ctx, db, v, moveRequest8{src, id})
}

// moveRequest8 绑定本次密封映射与旧对象。
type moveRequest8 struct {
	src oldObject8 // 已核旧件
	id  int64      // 落库密文编号
}

// archiveQuery8 允许首次只读核对及最后的事务内锁定核对共享同一查询。
type archiveQuery8 interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// exclusive 同一文件被其他原件或账号使用时禁止整件清除。
func (p PERPiece) exclusive(ctx context.Context, db archiveQuery8, f archiveFile8) bool {
	const q = `SELECT f.provider='LOCAL' AND f.content_hash=$4 AND f.size>0 AND f.size<=$5
 AND (SELECT count(*) FROM files WHERE file_guid=$3)=1
 AND (SELECT count(*) FROM hcm_per_artifact WHERE file_id=$2)
    +(SELECT count(*) FROM hcm_file_ref WHERE file_id=$2)=1
 FROM files f WHERE tenant_id=$1 AND id=$2 AND file_guid=$3`
	var ok bool
	return db.QueryRowContext(ctx, q, p.Tenant, p.File, f.key, p.Digest, archiveLimit8).Scan(&ok) == nil && ok
}

// finishMove 在事务里再读密文。清旧后若回滚，下次按同一映射完成。
func (p PERPiece) finishMove(ctx context.Context, db *sql.DB, v *envelope.Envelope, r moveRequest8) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(tx.Rollback)
	// 锁住新增引用的三个来源，直到密文验读和物理清除一起完成。
	if _, err = tx.ExecContext(ctx, "LOCK TABLE files,hcm_file_ref,hcm_per_artifact IN SHARE MODE"); err != nil || !p.exclusive(ctx, tx, r.src.location()) {
		return errPERGate
	}
	// 加锁复核最新封存与清除状态，阻断已撤权对象。
	if !p.proven(ctx, tx) || !p.verified(ctx, tx, v, r.id) || !p.closed(ctx, r.src) {
		return errPERGate
	}
	return p.markMoved(ctx, tx, r.id)
}

// markMoved 复清不重复登记，首次迁出保留原映射身份。
func (p PERPiece) markMoved(ctx context.Context, tx *sql.Tx, id int64) error {
	const q = `UPDATE hcm_per_archive_map SET state='MOVED'
 WHERE tenant_id=$1 AND secret_id=$2 AND original_digest=$3 AND state='ISOLATED'`
	if _, err := tx.ExecContext(ctx, q, p.Tenant, id, p.Digest); err != nil {
		return errPERGate
	}
	return tx.Commit()
}

// closed 原件必须确实不能再从旧入口读取，恢复备份后同样复清。
func (p PERPiece) closed(ctx context.Context, src oldObject8) bool {
	raw, err := src.location().read()
	if err != nil {
		return false
	}
	defer clear(raw)
	// 原件存在时再验摘要，实际清除后回读不存在。
	if raw != nil && (archiveDigest(raw) != p.Digest || src.retire(ctx) != nil) {
		return false
	}
	left, err := src.location().read()
	defer clear(left)
	return left == nil && err == nil
}
