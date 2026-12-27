// 旧钥核对只暴露阻塞类别和数量；维护锁与受控写入共享企业边界。
package data

import (
	"context"
	"encoding/binary"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// RetirementBlocked 只供维护任务查看，不含资料编号、主体、密钥、路径或摘要。
type RetirementBlocked struct {
	Inline      int // 待重封的库内密文
	Objects     int // 尚未迁移的外置对象
	Sealed      int // 仍需恢复复清的封闭件
	Deleting    int // 清除尚未提交
	Other       int // 载体或状态不完整
	Parts       int // 依赖旧版或无法核定的临时块
	NoSuccessor int // 本用途尚无后继写入记录
}

// Error 对外不提示可用于推断企业用量的信息。
func (*RetirementBlocked) Error() string { return "旧密钥仍有未清责任" }

// keyFence 用独立的事务锁等待同企业已进入写入的事务，不占用组织事实行锁。
func keyFence(ctx context.Context, tx *ent.Tx, tenant int64, exclusive bool) error {
	var held []struct{ Held, Isolation string } // 锁结果和本事务可见性
	err := tx.HcmPerSecret.Query().Modify(func(q *sql.Selector) {
		// 空库也必须取得同一锁，模式和企业隔离，业务写共享、退役独占。
		q.Select().From(sql.Select().AppendSelectExpr(sql.Raw("1")).As("scope"))
		q.AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) {
			lock := "pg_advisory_xact_lock_shared("
			if exclusive {
				lock = "pg_advisory_xact_lock("
			}
			b.WriteString(lock).WriteString("hashtextextended(current_schema() || '/per_secret/' || ").Arg(tenant).WriteString("::text, 756044))::text")
		}), "held")
		q.AppendSelectExprAs(sql.Raw("current_setting('transaction_isolation')"), "isolation")
	}).Scan(ctx, &held)
	// 锁等待结束后必须能在下一条语句重取快照。
	if err != nil || len(held) != 1 || held[0].Isolation != "read committed" {
		return errSecretFault
	}
	return nil
}

// registered 退役前先验证登记，拒绝重复触发外部操作。
func (k *SecretKeys) registered(e KeyEdition) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return e.Version > 0 && e.Version < k.active[e.Item] && k.versions[e.Item][e.Version] != nil
}

// unload 同一密钥簿串行执行外部核对和卸载；外部须先停止旧进程并禁止重新签发。
func (r SecretRepo) unload(ctx context.Context, e KeyEdition, reconcile func(context.Context, KeyEdition) error) error {
	k := r.Keys
	k.retirement.Lock()
	defer k.retirement.Unlock()
	if ctx.Err() != nil || !k.registered(e) {
		return errSecret
	}
	// 临时块盘点要与清理使用同一个事务外互斥。
	if e.Item == "TEMP" {
		return r.Jobs.withParts(ctx, e.Tenant, func(c context.Context) error { return r.drain(c, e, reconcile) })
	}
	return r.drain(ctx, e, reconcile)
}

// drain 先排空同企业已进入事务的写入，再用新的查询快照核对存量。
func (r SecretRepo) drain(ctx context.Context, e KeyEdition, reconcile func(context.Context, KeyEdition) error) error {
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockScheduled(ctx, tx, e.Tenant, jobSource[KeyEdition]{e, r.Jobs.Retire}); err != nil {
		return err
	}
	// 无真实任务不得触发外部核对，未核实旧写及备份不得卸载。
	if err = reconcile(ctx, e); err != nil {
		return secretDenied(err)
	}
	if err = keyFence(ctx, tx, e.Tenant, true); err != nil {
		return err
	}
	return r.checkedUnload(ctx, tx, e)
}

// checkedUnload 持有数据库独占锁至存量核对完毕，本机卸载另与所有验读互斥。
func (r SecretRepo) checkedUnload(ctx context.Context, tx *ent.Tx, e KeyEdition) error {
	b, err := e.inventory(ctx, tx)
	if err != nil {
		return errSecretFault
	}
	// 暂存件分开核对，不能只看正式资料表。
	if e.Item == "TEMP" {
		b.Parts, err = r.blockedParts(ctx, tx, e)
		if err != nil {
			return errSecretFault
		}
	}
	return r.Keys.checkSuccessor(ctx, tx, e, b)
}

// remove 只在同企业写入排空、存量为零且事务已确认后卸载。
func (k *SecretKeys) remove(ctx context.Context, tx *ent.Tx, e KeyEdition) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if ctx.Err() != nil || tx.Commit() != nil {
		return errSecretFault
	}
	delete(k.versions[e.Item], e.Version)
	return nil
}

// inventory 单次按固定类别统计，不加载密文、原文、对象键或任意状态字符串。
func (e KeyEdition) inventory(ctx context.Context, tx *ent.Tx) (RetirementBlocked, error) {
	var rows []RetirementBlocked
	err := tx.HcmPerSecret.Query().Where(s.TenantID(e.Tenant), s.Item(e.Item), s.KeyVersion(e.Version)).
		Modify(func(q *sql.Selector) {
			// 清除中、封闭、未知状态及载体不完整全部保留；仅已清除且无载体的行允许退役。
			q.SelectExpr(sql.Raw(`COUNT(*) FILTER (WHERE erase_state='OPEN' AND cipher IS NOT NULL AND object_key IS NULL) AS inline,
    COUNT(*) FILTER (WHERE erase_state='OPEN' AND object_key IS NOT NULL AND cipher IS NULL) AS objects,
    COUNT(*) FILTER (WHERE erase_state='SEALED') AS sealed,
    COUNT(*) FILTER (WHERE erase_state='DELETING') AS deleting,
    COUNT(*) FILTER (WHERE erase_state NOT IN ('OPEN','SEALED','DELETING','PURGED')
     OR (erase_state='PURGED' AND (purged_at IS NULL OR cipher IS NOT NULL OR object_key IS NOT NULL))
     OR (erase_state='OPEN' AND num_nonnulls(cipher,object_key)<>1)) AS other`))
		}).Scan(ctx, &rows)
	if err != nil || len(rows) != 1 {
		return RetirementBlocked{}, errSecret
	}
	return rows[0], nil
}

// blockedParts 临时件独立于 secret，必须验明持有其他有效版本，无法核定的也保留旧钥。
func (r SecretRepo) blockedParts(ctx context.Context, tx *ent.Tx, e KeyEdition) (int, error) {
	rows, err := tx.HcmPerPart.Query().Where(p.TenantID(e.Tenant), p.StateNEQ("PURGED")).
		Select(p.FieldTenantID, p.FieldUploadID, p.FieldObjectKey, p.FieldSizeBytes, p.FieldDigest).All(ctx)
	if err != nil {
		return 0, errSecret
	}
	var count int
	// 单次取齐定位，不逐块查库。
	for _, row := range rows {
		if ctx.Err() != nil {
			return 0, errSecret
		}
		if r.needsEdition(row, e) {
			count++
		}
	}
	return count, nil
}

// needsEdition 已有块头必须通过认证，不能只凭可被替换的版本字节退钥。
func (r SecretRepo) needsEdition(row *ent.HcmPerPart, e KeyEdition) bool {
	area := perstore.PartArea{Tenant: e.Tenant, Upload: row.UploadID}
	raw, err := area.Sealed(row.ObjectKey)
	if err != nil || len(raw) <= 32 || int64(len(raw)) != row.SizeBytes+32 {
		return true
	}
	ref := partRef(row)
	ref.Version = int32(binary.BigEndian.Uint32(raw))
	if ref.Version == e.Version {
		return true
	}
	// 只核实版本确实来自另一把登记钥，用后立即擦除合成或业务明文。
	plain, err := r.Keys.open(sealedValue{ref, raw[4:]})
	defer clear(plain)
	return err != nil || sumText(plain) != row.Digest
}
