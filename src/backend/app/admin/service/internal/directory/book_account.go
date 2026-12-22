// 选账模式下，目录开户和业务目录的账套归属证据必须同时落库。
package directory

import (
	"context"
	"crypto/rand"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// recordCreatedAccount 复用账号事件的对象键和身份代次，仅证明开户归属，不创建分配。
func recordCreatedAccount(ctx context.Context, tx *ent.Tx, op *Operation, id uint32) error {
	// 企业、账套、办理人均来自本次事务核准的身份，拒绝不完整的归属。
	if op.BookID <= 0 || op.TenantID == 0 || op.ActorID == 0 || op.ActorMemberID == 0 || op.ActorEpoch <= 0 || id == 0 {
		return ErrForbidden
	}
	// 取得开户事务刚写入的失效版本，读取失败则回滚开户。
	epoch, err := tx.HcmAccountEpoch.Get(ctx, int64(id))
	if err != nil {
		return err
	}
	// 仅记录稳定标识和办理入口，不复制登录名、人员资料或口令。
	actor := fmt.Sprintf("%d/%d/%d", op.ActorID, op.ActorMemberID, op.ActorEpoch)
	return tx.HcmEvent.Create().SetTenantID(int64(op.TenantID)).SetBookID(op.BookID).
		SetActorKey(actor).SetTraceID(rand.Text()).SetEventCode("ACCOUNT_CREATE").
		SetObjectKey(fmt.Sprintf("account:%d", id)).SetNewVersion(epoch.Version).
		SetOutcome("COMPLETED").SetDetails([]byte(`{"source":"directory"}`)).Exec(ctx)
}
