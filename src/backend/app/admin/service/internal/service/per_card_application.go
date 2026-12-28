// 核卡决定仅在原申请、真实候选、复核凭据和全部用途同版时执行。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardApplication 在原命令事务持有同一份已核授权、核看结论和密封版本。
type CardApplication struct {
	Operator data.EntryOperator // 核对人当前会话
	Source   data.ReviewSource  // 当次有效候选
	Checks   CardChecks         // 锁内重读资料及核看依据
	Command  data.CardCommand   // 本次原单和密封版本
}

// Confirm 先锁平台账号和原单，任何失败要求外层回滚整笔命令。
func (q CardApplication) Confirm(ctx context.Context, tx *ent.Tx) error {
	a, k := q.Command.Adoption, q.Command.Claim
	v, err := q.assess(ctx, tx)
	if err != nil {
		return err
	}
	if k.Proof <= 0 || v.next() != "APPLY" {
		return roles.ErrConflict
	}
	// 核对时重新加载对应实际工作，不得只更新其中一家。
	if err = v.decision.Current.Scope.verifyUses(ctx, tx, a); err != nil {
		return err
	}
	q.Command.Claim.Source = q.Source.Key
	q.Command.Manual = manualRecognition(v.decision.Recognition)
	if err := data.ConfirmCard(ctx, tx, q.Command); err != nil {
		return err
	}
	// 采用、关闭来源与释放原单占用必须一起提交。
	if err := k.CloseReviewPool(ctx, tx, a.Tenant, a.At); err != nil {
		return err
	}
	return data.ReleaseCardDocket(ctx, tx, v.row, a.At)
}
