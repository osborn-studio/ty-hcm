// 企业管理人恢复，所有读取与写入共用一笔受控事务。
package adminrecovery

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// ErrForbidden 没有完整的受控身份或管理授权。
var ErrForbidden = errors.New("未能核实管理人或恢复范围")

// ErrConflict 既有管理人仍有效或有冲突的授权。
var ErrConflict = errors.New("管理范围或请求冲突")

// operation 只持有锁内读取的身份、目录和授权证据。
type operation struct {
	Input                              // 经格式检查的恢复输入
	tx             *ent.Tx             // 受控事务
	at             time.Time           // 锁后数据库时间
	epoch          int64               // 账号失效代次
	version        int64               // 企业配置版本
	zone           *time.Location      // 账套日历
	member         uint32              // 当前主成员
	binding        int64               // 人员关联
	role           uint32              // 本企业受保护预设
	catalog        string              // 核准转授目录版本
	approvalDigest string              // 无绑定首管的独立核准摘要
	approvalEpoch  int64               // 独立批准时的账号代次
	grant          *ent.HcmGrant       // 此次管理规则修订
	assignment     *ent.HcmAssignment  // 新分配
	actor          string              // 本机实际执行身份
	digest         string              // 恢复参数的固定摘要
	scope          *ent.HcmMemberScope // 新管理范围
}

// Recover 仅由本机命令调用，按指定企业、账套和账号核实后恢复管理权限。
func Recover(ctx context.Context, db *ent.Client, in Input) error {
	// 不接收无效参数或缺失的数据源。
	if ctx == nil || db == nil || in.Validate() != nil {
		return ErrInvalid
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := db.Tx(ctx)
	// 不允许降级为分步提交。
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	op := &operation{Input: in, tx: tx}
	// 任一步失败都不保留部分授权。
	if err = op.apply(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

// apply 按顺序锁定、核验、写入，再通过真实授权读取确认完整结果。
func (op *operation) apply(ctx context.Context) error {
	if err := op.lock(ctx); err != nil {
		return err
	}
	if err := op.verify(ctx); err != nil {
		return err
	}
	// 先核实历史命令，同请求不得再次写入或延长授权。
	if done, err := op.replay(ctx); err != nil || done {
		return err
	}
	return op.restore(ctx)
}

// restore 对首次受理的请求逐项重验资格，只恢复本账套的管理权。
func (op *operation) restore(ctx context.Context) error {
	// 受理后账号代次已推进，只有上面的同一命令回读可以使用原批准。
	if op.approvalDigest != "" && op.approvalEpoch != op.epoch {
		return ErrForbidden
	}
	steps := []func(context.Context) error{op.vacant, op.freshApproval, op.rule, op.assign, op.isolated, op.project, op.confirm, op.record}
	// 每一步只执行固定次数的批量查询。
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// vacant 只允许确实无人可管的目标账套恢复，未来接替人不代表此刻有人可管。
func (op *operation) vacant(ctx context.Context) error {
	windows, err := adminscope.Timeline(ctx, op.tx.Client(), op.TenantID, op.at)
	// 读取异常不可视为无人可管。
	if err != nil {
		return err
	}
	for _, w := range windows {
		// 时段左闭右开。
		if w.Scope == op.bookKey() && !w.Start.After(op.at) && w.End.After(op.at) {
			return ErrConflict
		}
	}
	return nil
}

// confirm 用完整管理人判定核实账号、企业、凭据、预设、菜单、绑定与范围覆盖了获批期限。
func (op *operation) confirm(ctx context.Context) error {
	windows, err := adminscope.Timeline(ctx, op.tx.Client(), op.TenantID, op.at)
	// 无法确认管理结果时必须回滚。
	if err != nil {
		return err
	}
	for _, w := range windows {
		// 恢复后的管理人须自核验时刻一直具备管理资格。
		if w.UserID == op.UserID && w.Scope == op.bookKey() && w.Start.Equal(op.at) && !w.End.Before(op.Until) {
			return nil
		}
	}
	return ErrForbidden
}
