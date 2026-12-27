// 导出按任务记录一次查阅。逐件核看表要求真实密文外键，不能借用某一人的资料代表整批。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// audit 只保存受控元数据，原号码、行键、文件内容和授权回调结果不进入事件。
func (f *phoneRead) audit(ctx context.Context) error {
	granted := 0
	for _, v := range f.out {
		if len(v.body) > 0 {
			granted++
		}
	}
	b := f.batch
	detail, err := json.Marshal(map[string]any{"purpose": "EXPORT", "field": "PHONE", "batch": b.ID, "version": b.Version, "rows": len(f.rows), "granted": granted})
	if err != nil {
		return err
	}
	// 关联真实原批，不伪造审批任务、逐件核看凭据或其他写入命令。
	return f.tx.HcmEvent.Create().SetTenantID(b.TenantID).SetBookID(b.BookID).SetCommandID(b.CommandID).
		SetTraceID(perlog.Trace(ctx)).SetActorKey(fmt.Sprintf("user:%d:binding:%d", b.OwnerID, b.BindingID)).
		SetObjectKey(fmt.Sprintf("export:%d", b.ID)).SetEventCode("PER_EXPORT_READ").SetOutcome("COMPLETED").SetDetails(detail).Exec(ctx)
}

// limit 所有成功行按最早截止约束整份文件提交。
func (f *phoneRead) limit(end *time.Time) {
	if end != nil && end.Before(f.deadline) {
		f.deadline = *end
	}
}

// clear 清除交付前发生错误或异常时留存的临时缓冲。
func (f *phoneRead) clear() {
	for i := range f.out {
		clear(f.out[i].body)
		f.out[i].body = nil
	}
}

// deliver 仅在原事务内部借出，不能带出已过期的文件或在回滚后继续使用。
func (f *phoneRead) deliver() ([]ExportPhoneValue, error) {
	if !time.Now().Before(f.deadline) {
		return nil, errSecret
	}
	values := phoneRead{out: f.out, deadline: f.deadline}
	f.tx.OnCommit(func(next ent.Committer) ent.Committer {
		// 即使其他提交前置检查中断，也先清除本批临时副本。
		values.clear()
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if ctx.Err() != nil || !time.Now().Before(values.deadline) {
				return errSecret
			}
			return next.Commit(ctx, tx)
		})
	})
	// 回滚时同样清空临时副本，成功交付后由两条事务退出路径接管清除。
	f.tx.OnRollback(func(next ent.Rollbacker) ent.Rollbacker {
		values.clear()
		return next
	})
	f.out = nil
	return values.out, nil
}
