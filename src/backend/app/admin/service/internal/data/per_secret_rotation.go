// 受控轮换针对明确的企业和密钥版本，不把原文带出维护事务。
package data

import (
	"bytes"
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// KeyEdition 是库外设施必须完整核对的范围。
type KeyEdition struct {
	Tenant  int64  // 所属企业
	Item    string // 资料用途
	Version int32  // 旧密钥版本
}

// Reseal 只供停旧写后的受控轮换任务调用，保持原编号、标记和期限。
// 维护事务不交出原文、不改变用途，不按业务准读资格跳过待核或混件，否则旧钥无法退役。
// SEALED、DELETING 已封闭件不重封。未清完前 Retire 拦截退役，必须保留旧密钥。
func (r SecretRepo) Reseal(ctx context.Context, ref SecretRef, old int32) (SecretRef, error) {
	return r.ResealWithProgress(ctx, ref, old, nil)
}

// ResealWithProgress 在新版密文验读成功后用同一事务登记进度，任一写入失败均回滚。
func (r SecretRepo) ResealWithProgress(ctx context.Context, ref SecretRef, old int32, record func(*ent.Client) error) (SecretRef, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return SecretRef{}, errSecret
	}
	next, err := r.reseal(ctx, ref, old, record)
	if err != nil {
		return SecretRef{}, secretFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return SecretRef{}, errSecret
	}
	return next, nil
}

// reseal 原行和原密钥版本同时参与条件更新。
func (r SecretRepo) reseal(ctx context.Context, ref SecretRef, old int32, record func(*ent.Client) error) (SecretRef, error) {
	if r.DB == nil || r.Keys == nil {
		return SecretRef{}, errSecretFault
	}
	if ref.Tenant != r.Keys.tenant || old <= 0 || old >= r.Keys.active[ref.Item] {
		return SecretRef{}, errSecret
	}
	return r.rotateInTx(ctx, ref, old, record)
}

// rotateInTx 共享退役屏障，不持有解密锁等待数据库事务。
func (r SecretRepo) rotateInTx(ctx context.Context, ref SecretRef, old int32, record func(*ent.Client) error) (SecretRef, error) {
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return SecretRef{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	next, err := r.rotateLocked(ctx, tx, ref, old)
	// 只在本件已验读时推进请求进度。
	if err == nil && record != nil {
		err = record(tx.Client())
	}
	// 提交不明由调用方据原编号查证，不自动重投。
	if err != nil {
		return SecretRef{}, err
	}
	if err = tx.Commit(); err != nil {
		return SecretRef{}, err
	}
	return next, nil
}

// rotateLocked 在退役屏障内检查写入版并轮换单件。
func (r SecretRepo) rotateLocked(ctx context.Context, tx *ent.Tx, ref SecretRef, old int32) (SecretRef, error) {
	if err := r.lockRotation(ctx, tx, ref, old); err != nil {
		return SecretRef{}, err
	}
	// 轮换不得用过期的写入版。
	if err := r.Keys.writer(ctx, tx, ref.Tenant, ref.Item); err != nil {
		return SecretRef{}, err
	}
	return r.Keys.rotate(ctx, tx, ref, old)
}

// rotate 任何已封闭、换版或归属不明的记录均停办。
func (k *SecretKeys) rotate(ctx context.Context, tx *ent.Tx, ref SecretRef, old int32) (SecretRef, error) {
	row, err := ref.lock(ctx, tx)
	// 拒绝过期的轮换清单。
	if err != nil {
		return SecretRef{}, err
	}
	if row.KeyVersion != old {
		return SecretRef{}, errSecret
	}
	plain, err := k.verify(row)
	// 旧件必须可验读。
	if err != nil {
		return SecretRef{}, errSecretFault
	}
	defer clear(plain)
	return k.replace(ctx, tx, row, plain)
}

// replace 同时核资料版本和密钥版本，更新恰一行后从库中重新读取验证。
func (k *SecretKeys) replace(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, plain []byte) (SecretRef, error) {
	ref := envelope.SecretRef{Tenant: row.TenantID, UID: row.UID, Item: row.Item}
	// 使用当前版，不能写回旧版本。
	v, err := k.seal(ref, plain)
	if err != nil {
		return SecretRef{}, errSecretFault
	}
	// 加锁后仍核对原写入版本。
	n, err := tx.HcmPerSecret.Update().Where(s.ID(row.ID), s.TenantID(row.TenantID), s.Version(row.Version),
		s.EraseState("OPEN"), s.KeyVersion(row.KeyVersion)).AddVersion(1).SetCipher(v.body).
		SetKeyVersion(v.ref.Version).SetDigest(sumText(v.body)).Save(ctx)
	if err != nil {
		return SecretRef{}, err
	}
	if n != 1 {
		return SecretRef{}, errSecret
	}
	return k.confirm(ctx, tx, row, plain)
}

// confirm 按原定位复查实际密文，不以待写缓冲区充当回读。
func (k *SecretKeys) confirm(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, plain []byte) (SecretRef, error) {
	want := reference(row)
	want.Version++
	saved, err := want.lock(ctx, tx)
	if err != nil || saved.KeyVersion != k.active[row.Item] {
		return SecretRef{}, errSecretFault
	}
	// 逐字节验读，失败必须回滚。
	got, err := k.verify(saved)
	defer clear(got)
	if err != nil || !bytes.Equal(plain, got) {
		return SecretRef{}, errSecretFault
	}
	return want, nil
}

// Retire 仅卸载本进程旧解密能力。外部核对须覆盖可恢复备份、外置副本及旧写者停用。
func (r SecretRepo) Retire(ctx context.Context, item string, version int32, reconcile func(context.Context, KeyEdition) error) error {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return errSecret
	}
	k := r.Keys
	if k == nil || r.DB == nil || reconcile == nil {
		return secretFailure(ctx, errSecretFault)
	}
	// 不在密钥簿中的版本不会触发外部对账。
	if err = r.unload(ctx, KeyEdition{k.tenant, item, version}, reconcile); err != nil {
		return secretFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return errSecret
	}
	return nil
}
