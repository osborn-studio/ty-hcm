// 模板版本沿用 HCM 的受理记录和不可覆盖的变更事件，包括原始权限与核准依据。
package roletemplate

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

const eventCode = "ROLE_TEMPLATE"

// record 只有受控审批程序能变更核准文件。每次受理固定本次使用过的版本。
type record struct {
	Action         string              `json:"action"`                   // 业务操作
	Reason         string              `json:"reason"`                   // 提交原因
	SourceID       uint32              `json:"sourceId,omitempty"`       // 被复制的角色
	SourceRevision string              `json:"sourceRevision,omitempty"` // 复制时的核准依据
	Basis          approval            `json:"basis"`                    // 适用批次、版本和核准凭据
	Before         []rolepolicy.Rule   `json:"before"`                   // 原允许范围
	Result         *api.TemplateImpact `json:"result"`                   // 提交时用户确认的差异和影响
}

// object 用旧角色事件的稳定主键串联企业模板和生命周期。
func object(id uint32) string { return fmt.Sprintf("role:%d", id) }

// principal 保留真实操作者与身份代次。
func (op *operation) principal() string {
	a := op.actor
	return fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, a.Epoch)
}

// replay 重放只回读完整请求交易的原始结果。相同键替换内容时必须拒绝。
func (op *operation) replay(ctx context.Context, tx *ent.Tx) (bool, error) {
	in := op.input
	command, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(op.actor.TenantID)), hcmcommand.BookIDIsNil(),
		hcmcommand.ActorKey(op.principal()), hcmcommand.ObjectKey(object(in.RoleId)), hcmcommand.ActionCode(eventCode), hcmcommand.RequestKey(in.RequestKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if command.RequestDigest != digest(in) {
		return false, roles.ErrConflict
	}
	return op.receipt(ctx, tx, command)
}

// receipt 受理与审计必须对应同一企业、动作、角色和操作者。
func (op *operation) receipt(ctx context.Context, tx *ent.Tx, command *ent.HcmCommand) (bool, error) {
	event, err := tx.HcmEvent.Query().Where(hcmevent.TenantID(command.TenantID), hcmevent.CommandID(command.ID),
		hcmevent.ObjectKey(command.ObjectKey), hcmevent.ActorKey(command.ActorKey), hcmevent.EventCode(eventCode)).Only(ctx)
	if err != nil {
		return false, err
	}
	var saved record
	if json.Unmarshal(event.Details, &saved) != nil || saved.Result == nil {
		return false, roles.ErrConflict
	}
	op.result = saved.Result
	return true, nil
}

// persist 同一事务中同步角色版本、请求、审计和企业版本。
func (op *operation) persist(ctx context.Context, tx *ent.Tx) error {
	in := op.input
	tenant := int64(op.actor.TenantID)
	err := tx.HcmRoleProfile.UpdateOneID(int64(in.RoleId)).Where(hcmroleprofile.TenantID(tenant), hcmroleprofile.Version(in.ExpectedVersion),
		hcmroleprofile.StateIn("ENABLED", "DRAFT"), hcmroleprofile.ArchivedAtIsNil()).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Create().SetTenantID(tenant).SetActorKey(op.principal()).SetActionCode(eventCode).
		SetObjectKey(object(in.RoleId)).SetRequestKey(in.RequestKey).SetRequestDigest(digest(in)).SetTraceID(rand.Text()).
		SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("role:%d:%d", in.RoleId, in.ExpectedVersion+1)).Save(ctx)
	if err != nil {
		return err
	}
	if err = op.audit(ctx, tx, cmd); err != nil {
		return err
	}
	return tx.HcmTenantGuard.UpdateOneID(tenant).Where(hcmtenantguard.Version(op.now.Guard)).AddVersion(1).Exec(ctx)
}

// audit 受理与事件关联，历史可还原修改前后的原始版本。
func (op *operation) audit(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	in := op.input
	payload, err := json.Marshal(record{Action: in.Action, Reason: in.Reason, SourceID: in.SourceId, SourceRevision: in.SourceRevision,
		Basis: op.target.basis, Before: op.target.view.Current, Result: op.result})
	if err != nil {
		return err
	}
	return tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).SetActorKey(cmd.ActorKey).
		SetEventCode(eventCode).SetObjectKey(cmd.ObjectKey).SetPreviousVersion(in.ExpectedVersion).SetNewVersion(in.ExpectedVersion + 1).
		SetDetails(payload).SetOutcome(cmd.Outcome).Exec(ctx)
}

// history 读取已受理的版本并限制对外字段，不返回受控文件和账号关联。
func history(ctx context.Context, tx *ent.Tx, q rolepolicy.Query) ([]*api.TemplateHistory, error) {
	events, err := tx.HcmEvent.Query().Where(hcmevent.TenantID(int64(q.TenantID)), hcmevent.BookIDIsNil(),
		hcmevent.EventCode(eventCode), hcmevent.ObjectKey(object(q.RoleID)), hcmevent.Outcome("COMPLETED")).Order(ent.Desc(hcmevent.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	var out []*api.TemplateHistory
	for _, e := range events {
		var saved record
		if json.Unmarshal(e.Details, &saved) != nil || e.NewVersion == nil || saved.Result == nil {
			return nil, roles.ErrConflict
		}
		out = append(out, &api.TemplateHistory{Version: *e.NewVersion, Action: saved.Action, Reason: saved.Reason, At: e.CreatedAt.UTC().Format(time.RFC3339Nano), Rules: saved.Result.After})
	}
	return out, nil
}
