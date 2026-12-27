// 受理事务内保存逐人副本，原批、原件、子命令和单据引用有一项不符就整组回滚。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportCopy 只由本次发单或名单送核的受理回调构造。
type ImportCopy struct {
	Attempt  perstore.ImportAttempt // 受理前冻结的实际组
	Receipt  perstore.ImportReceipt // 同笔真实命令及各账套镜像
	Adoption data.Adoption          // 归属用途、独立计期及撤销暂用的挂接动作
}

// Adopt 持有上传锁与业务锁的调用者须将任何失败传回原事务。
func (s ImportSession) Adopt(ctx context.Context, c ImportCopy) (data.UploadedAsset, error) {
	k, u := c.Attempt.Ref, c.Adoption.Use
	if k.Tenant != s.Intake.Upload.Tenant || !c.destination(s.Intake.Upload.Command) || c.Adoption.Bind == nil || c.Attempt.Unit.Hire != (s.Intake.Layout == perfile.HireLayout) {
		return data.UploadedAsset{}, roles.ErrConflict
	}
	rows, err := s.Source.OriginalRows(s.Tx, s.Intake.Upload, s.Intake.Layout)
	if err != nil {
		return data.UploadedAsset{}, err
	}
	// 必须先有同次尝试、同一主单和全部真实子命令，不能只靠上层传入的回执分件。
	ledger, err := perstore.LoadImportLedger(ctx, s.Tx.Client(), []perstore.ImportRef{k})
	if err != nil {
		return data.UploadedAsset{}, err
	}
	lines, err := ledger.AdoptionRows(c.Attempt, c.Receipt, rows, u.Subject)
	if err != nil {
		return data.UploadedAsset{}, err
	}
	return s.Source.Adopt(ctx, lines, c.Adoption)
}

// destination 限定接收实际副本的本账套镜像，台账还须独立验证所有其他镜像。
func (c ImportCopy) destination(upload int64) bool {
	k, u := c.Attempt.Ref, c.Adoption.Use
	if k.Tenant != u.Tenant || k.Book != u.Book || u.Case <= 0 || u.Case != c.Receipt.Case || u.Command == upload {
		return false
	}
	for _, link := range c.Receipt.Lines {
		m := link.Mirror
		if link.Route.Book == u.Book && m.Command == u.Command && m.Revision == c.Receipt.Revision && m.CommandCase == u.Case {
			return true
		}
	}
	return false
}
