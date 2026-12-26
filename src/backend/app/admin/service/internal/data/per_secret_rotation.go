// 受控轮换针对明确的企业和密钥版本，不把原文带出维护事务。
package data

import (
	"bytes"
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// KeyEdition 是库外设施必须完整核对的范围。
type KeyEdition struct {
	Tenant  int64  // 所属企业
	Item    string // 资料用途
	Version int32  // 旧密钥版本
}

// Reseal 只供停旧写后的受控轮换任务调用，保持原编号、标记和期限。
func (r SecretRepo) Reseal(ctx context.Context, ref SecretRef, old int32) (SecretRef, error) {
	if r.DB == nil || r.Keys == nil || old <= 0 || old >= r.Keys.active[ref.Item] {
		return SecretRef{}, errSecret
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return SecretRef{}, errSecret
	}
	defer cleanup.Finish(tx.Rollback)
	// 在同一事务核原版并验读新版。
	next, err := r.Keys.rotate(ctx, tx, ref, old)
	// 提交不明由调用方据原编号查证，不自动重投。
	if err != nil || tx.Commit() != nil {
		return SecretRef{}, errSecret
	}
	return next, nil
}

// rotate 任何已封闭、换版或归属不明的记录均停办。
func (k *SecretKeys) rotate(ctx context.Context, tx *ent.Tx, ref SecretRef, old int32) (SecretRef, error) {
	row, err := ref.lock(ctx, tx)
	// 拒绝过期的轮换清单。
	if err != nil || row.KeyVersion != old {
		return SecretRef{}, errSecret
	}
	plain, err := k.verify(row)
	// 旧件必须可验读。
	if err != nil {
		return SecretRef{}, errSecret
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
		return SecretRef{}, errSecret
	}
	// 加锁后仍核对原写入版本。
	n, err := tx.HcmPerSecret.Update().Where(s.ID(row.ID), s.TenantID(row.TenantID), s.Version(row.Version),
		s.EraseState("OPEN"), s.KeyVersion(row.KeyVersion)).AddVersion(1).SetCipher(v.body).
		SetKeyVersion(v.ref.Version).SetDigest(sumText(v.body)).Save(ctx)
	if err != nil || n != 1 {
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
		return SecretRef{}, errSecret
	}
	// 逐字节验读，失败必须回滚。
	got, err := k.verify(saved)
	defer clear(got)
	if err != nil || !bytes.Equal(plain, got) {
		return SecretRef{}, errSecret
	}
	return want, nil
}

// Retire 仅卸载本进程旧解密能力。外部核对须覆盖可恢复备份、外置副本及旧写者停用。
func (r SecretRepo) Retire(ctx context.Context, item string, version int32, reconcile func(context.Context, KeyEdition) error) error {
	k := r.Keys
	if k == nil || r.DB == nil || reconcile == nil || version >= k.active[item] {
		return errSecret
	}
	// 库外核对未确认时保留旧版。
	if reconcile(ctx, KeyEdition{k.tenant, item, version}) != nil {
		return errSecret
	}
	// 封闭及删除中仍计存量，不能借清除任务未完成而跳过。
	used, err := r.DB.HcmPerSecret.Query().Where(s.TenantID(k.tenant), s.Item(item), s.KeyVersion(version), s.EraseStateNEQ("PURGED")).Exist(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	// 库内核对成功才能卸载。
	if err != nil || used || k.versions[item][version] == nil {
		return errSecret
	}
	delete(k.versions[item], version)
	return nil
}
