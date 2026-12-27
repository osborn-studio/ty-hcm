// 密钥维护命令在锁内按企业、用途和旧版统计存量，不返回资料正文或定位。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// PendingCounts 复用退役盘点口径，返回待重封、外置、封闭及其他阻断类别。
func (r SecretRepo) PendingCounts(ctx context.Context, e KeyEdition) (RetirementBlocked, error) {
	// 维护范围必须属于已装载密钥簿的企业，缺项不猜测默认值。
	if r.DB == nil || r.Keys == nil || e.Tenant <= 0 || e.Tenant != r.Keys.tenant || !itemCode.MatchString(e.Item) || e.Version <= 0 {
		return RetirementBlocked{}, errSecret
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return RetirementBlocked{}, errSecret
	}
	defer cleanup.Finish(tx.Rollback)
	return r.pendingInTx(ctx, tx, e)
}

// pendingInTx 与退役共用同一固定分类，另标出缺少后继写入的版本。
func (r SecretRepo) pendingInTx(ctx context.Context, tx *ent.Tx, e KeyEdition) (RetirementBlocked, error) {
	b, err := e.inventory(ctx, tx)
	if err != nil {
		return RetirementBlocked{}, errSecret
	}
	// 临时分块分开核对，正式资料不混入临时件数量。
	if e.Item == "TEMP" {
		if b.Parts, err = r.blockedParts(ctx, tx, e); err != nil {
			return RetirementBlocked{}, errSecret
		}
	}
	ok, err := e.newer(ctx, tx)
	if err != nil {
		return RetirementBlocked{}, errSecret
	}
	if !ok {
		b.NoSuccessor = 1
	}
	return b, nil
}
