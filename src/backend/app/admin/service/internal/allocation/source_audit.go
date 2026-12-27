// 补证与委托共用平台受理账。只登记受控摘要，不记录人员原文或工作清单。
package allocation

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sourceCommand 只对同一操作者、账套、目标与完整申请回放。
type sourceCommand struct {
	*operation                 // 锁内操作
	action, object, key string // 用途、原件键和重试号
	digest              string // 批准事实摘要
}

// sourceHash 对受控值序列化，结果可供核对而不能还原内部材料。
func sourceHash(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// prior 重试先验身份与内容，后续不因原件已撤换重复执行。
func (q sourceCommand) prior() (*ent.HcmCommand, error) {
	if q.digest == "" || strings.TrimSpace(q.key) == "" || len(q.key) > 64 {
		return nil, roles.ErrInvalid
	}
	a := q.actor
	// 查询故障不能当作首次受理，同键也必须核对已办摘要。
	row, err := q.tx.HcmCommand.Query().Where(c.TenantID(int64(a.TenantID)), c.BookID(a.BookID), c.ActorKey(q.principal()),
		c.ActionCode(q.action), c.RequestKey(q.key), c.ObjectKey(q.object)).Only(q.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestDigest != q.digest || row.Outcome != "COMPLETED" {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// accept 在原有授权事务内登记命令和最小审计，任何后续失败一并回滚。
func (q sourceCommand) accept(result string) (*ent.HcmCommand, error) {
	cmd, err := q.tx.HcmCommand.Create().SetTenantID(int64(q.actor.TenantID)).SetBookID(q.actor.BookID).SetActorKey(q.principal()).
		SetActionCode(q.action).SetObjectKey(q.object).SetRequestKey(q.key).SetRequestDigest(q.digest).
		SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef(result).Save(q.ctx)
	if err != nil {
		return nil, err
	}
	// 审计只引用原件、受理号和摘要。平台版本仅在真正写入时推进。
	raw, err := json.Marshal(map[string]string{"proofDigest": q.digest, "result": result})
	if err != nil {
		return nil, err
	}
	if err = q.event(cmd, raw, q.guard+1).Exec(q.ctx); err != nil {
		return nil, err
	}
	err = q.tx.HcmTenantGuard.UpdateOneID(cmd.TenantID).AddVersion(1).Exec(q.ctx)
	return cmd, err
}
