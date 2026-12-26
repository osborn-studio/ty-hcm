// 用真实后继写入作为版本下界。清除只去载体，不能移除资料行和分块登记。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// newer 在取得事务锁之后另取快照。清除过的定位仍保留版本，不能按可读状态筛选。
func (e KeyEdition) newer(ctx context.Context, tx *ent.Tx) (bool, error) {
	found, err := tx.HcmPerSecret.Query().Where(s.TenantID(e.Tenant), s.Item(e.Item), s.KeyVersionGT(e.Version)).Exist(ctx)
	if err != nil || found || e.Item != "TEMP" {
		return found, err
	}
	// 新登记的分块把写入版编码在不可变对象键中，按企业和定宽前缀走对象键索引。
	lo, hi := perstore.NewerPartRange(e.Version)
	return tx.HcmPerPart.Query().Where(p.TenantID(e.Tenant), p.ObjectKeyGTE(lo), p.ObjectKeyLT(hi)).Exist(ctx)
}

// checkSuccessor 不允许在没有后继版本记录时卸载，再次启动仍须从外部登记撤掉旧钥。
func (k *SecretKeys) checkSuccessor(ctx context.Context, tx *ent.Tx, e KeyEdition, b RetirementBlocked) error {
	ok, err := e.newer(ctx, tx)
	if err != nil {
		return errSecretFault
	}
	if !ok {
		b.NoSuccessor = 1
	}
	if b != (RetirementBlocked{}) {
		return &b
	}
	return k.remove(ctx, tx, e)
}

// writer 旧进程在退役锁释放后再次写入，必须依据当前企业、用途的已提交记录拒绝。
func (k *SecretKeys) writer(ctx context.Context, tx *ent.Tx, tenant int64, item string) error {
	if k == nil || k.tenant != tenant || k.active[item] <= 0 {
		return errSecret
	}
	if err := keyFence(ctx, tx, tenant, false); err != nil {
		return err
	}
	old, err := (KeyEdition{tenant, item, k.active[item]}).newer(ctx, tx)
	if err != nil || old {
		return errSecretFault
	}
	return nil
}

// guardWriter 上游事务内只记安全的系统故障，不传原始错误或版本。
func (k *SecretKeys) guardWriter(ctx context.Context, tx *ent.Tx, tenant int64, item string) error {
	err := k.writer(ctx, tx, tenant, item)
	if !errors.Is(err, errSecretFault) {
		return err
	}
	traced, start := perlog.Begin(ctx, "PERSONNEL")
	if start != nil {
		return errSecret
	}
	return secretFailure(traced, err)
}
