// 操作重放和审计。摘要不包含任何认证信息。
package roles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// audit 存放本次被核准的角色版本，用于按原请求重放。
type audit struct {
	Prior  Row    `json:"prior"`  // 原版本
	Result Row    `json:"result"` // 受理版本
	Reason string `json:"reason"` // 变更原因
}

// fingerprint 仅编码本包已知的结构字段，保留输入间边界。
func fingerprint(value any) string {
	b, err := json.Marshal(value)
	// 编码失败不签发可复用摘要。
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// previewed 绑定账号关联、完整请求及预览影响。授权或依赖变化后拒绝提交。
func (op *operation) previewed(write bool) error {
	c := op.input
	c.GuardVersion = op.impact.GuardVersion
	// 未提交的预览绑定当前账套，已受理的企业级请求仍按原账号、成员和身份代次回读。
	var revision uint64
	if op.actor.SelectionEnabled && op.actor.Choice != nil {
		revision = op.actor.Choice.Revision()
	}
	token := fingerprint([]any{op.principal, op.actor.TenantID, op.actor.BookID, revision, op.actor.RequireShared, c, op.impact})
	// 摘要编码异常时拒绝确认。
	if token == "" {
		return ErrInvalid
	}
	return op.store.previewToken(token, write)
}

// previewToken 确认只读，无须向数据库写入待提交意图。
func (s *Store) previewToken(token string, write bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	// 提交前核对本进程已核准的预览。
	if write {
		// 预览已过期或请求被修改时要求重新确认。
		if !s.previews[token].After(now) {
			return ErrConflict
		}
		return nil
	}
	return s.savePreview(token, now)
}

// savePreview 淘汰过期摘要，增长有界，签发时须持有锁。
func (s *Store) savePreview(token string, now time.Time) error {
	// 剔除过期预览。
	for k, v := range s.previews {
		// 保留其他调用者的有效预览。
		if !v.After(now) {
			delete(s.previews, k)
		}
	}
	// 缓存已满则不再签发新预览。
	if len(s.previews) >= 4096 {
		return ErrConflict
	}
	s.previews[token] = now.Add(10 * time.Minute)
	return nil
}

// objectKey 新增角色在受理前没有持久标识，按动作区分。
func (op *operation) objectKey() string { return fmt.Sprintf("role:%d", op.input.ID) }

// replay 只有当前身份仍具权限才可读取同一请求当时的结果。
func (op *operation) replay(ctx context.Context, tx *ent.Tx) (bool, error) {
	c := op.input
	cmd, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(op.actor.TenantID)),
		hcmcommand.BookIDIsNil(), hcmcommand.ActorKey(op.principal), hcmcommand.ActionCode("ROLE_"+c.Action),
		hcmcommand.ObjectKey(op.objectKey()), hcmcommand.RequestKey(c.RequestKey)).Only(ctx)
	// 尚未受理时继续执行业务校验。
	if ent.IsNotFound(err) {
		return false, nil
	}
	// 回查异常时不能继续重复办理。
	if err != nil {
		return false, err
	}
	// 同一请求键不允许替换操作参数。
	if cmd.RequestDigest != fingerprint(c) {
		return false, ErrConflict
	}
	return op.readEvent(ctx, tx, cmd)
}

// readEvent 按原版本回放，忽略后续发生的业务版本变化。
func (op *operation) readEvent(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) (bool, error) {
	event, err := tx.HcmEvent.Query().Where(hcmevent.TenantID(cmd.TenantID), hcmevent.CommandID(cmd.ID),
		hcmevent.EventCode(cmd.ActionCode)).Only(ctx)
	// 缺少对应审计事件时不伪造受理结果。
	if err != nil {
		return false, err
	}
	var details audit
	// 历史载荷不可读时不能假定写入未发生。
	if err = json.Unmarshal(event.Details, &details); err != nil {
		return false, err
	}
	op.impact.Row = details.Result
	return true, nil
}

// record 原子保存写请求与审计历史，任何一步失败均回滚。
func (op *operation) record(ctx context.Context, tx *ent.Tx) error {
	c, r := op.input, op.impact.Row
	payload, err := json.Marshal(audit{Prior: op.before, Result: r, Reason: c.Reason})
	// 载荷未生成时不写入命令。
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Create().SetTenantID(int64(op.actor.TenantID)).SetActorKey(op.principal).
		SetActionCode("ROLE_" + c.Action).SetObjectKey(op.objectKey()).SetRequestKey(c.RequestKey).
		SetRequestDigest(fingerprint(c)).SetTraceID(rand.Text()).SetOutcome("COMPLETED").
		SetResultRef(fmt.Sprintf("role:%d:%d", r.ID, r.Version)).Save(ctx)
	// 以实际写入成功的命令关联审计事件。
	if err != nil {
		return err
	}
	return op.recordEvent(ctx, tx, cmd, payload)
}

// recordEvent 变更前后状态与审批原因入库以供本次重放。
func (op *operation) recordEvent(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, payload []byte) error {
	r := op.impact.Row
	event := tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetObjectKey(fmt.Sprintf("role:%d", r.ID)).SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).
		SetNewVersion(r.Version).SetOutcome(cmd.Outcome).SetDetails(payload)
	// 创建时没有前序版本。
	if op.before.Version > 0 {
		event.SetPreviousVersion(op.before.Version)
	}
	return event.Exec(ctx)
}
