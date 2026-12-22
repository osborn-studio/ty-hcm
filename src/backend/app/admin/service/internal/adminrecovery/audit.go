// 核准恢复的命令回读、版本推进与受限事件。
package adminrecovery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os/user"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
)

// recovered 独立受控操作，按账套隔离请求。
const recovered = "ADMIN_RECOVERED"

// audit 不保存凭据、姓名、人员原始键和目录内容。
type audit struct {
	Approval       string    `json:"approval"`                 // 恢复批准引用
	UserID         uint32    `json:"userId"`                   // 核准接管人
	Member         uint32    `json:"membershipId"`             // 受核成员
	Binding        int64     `json:"bindingId,omitempty"`      // 已有人员关联
	IdentitySource string    `json:"identitySource,omitempty"` // 独立登记来源
	ApprovalDigest string    `json:"approvalDigest,omitempty"` // 独立核准摘要
	Epoch          int64     `json:"epoch"`                    // 恢复后账号代次
	Role           uint32    `json:"roleId"`                   // 受保护预设
	Catalog        string    `json:"catalogVersion"`           // 转授目录版本
	Grant          int64     `json:"grantId"`                  // 授权引用
	Revision       int32     `json:"revisionNo"`               // 规则修订
	Assignment     int64     `json:"assignmentId"`             // 管理分配
	Scope          int64     `json:"scopeId"`                  // 成员范围
	From           time.Time `json:"from"`                     // 生效时刻
	Until          time.Time `json:"until"`                    // 截止时刻
}

// request 使用本机操作系统身份，恢复对象不能自行指定操作者。
func (op *operation) request() error {
	actor, err := user.Current()
	// 未确认实际执行身份时不得签发写命令。
	if err != nil {
		return err
	}
	if !clean(actor.Uid, 122) {
		return ErrForbidden
	}
	op.actor = "local:" + actor.Uid
	raw, err := json.Marshal(op.Input)
	if err != nil {
		return err
	}
	op.digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return nil
}

// replay 仅同操作者、企业、账套、请求、载荷及原身份代次允许只读回查。
func (op *operation) replay(ctx context.Context) (bool, error) {
	if err := op.request(); err != nil {
		return false, err
	}
	cmd, err := op.tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(op.TenantID)), hcmcommand.BookID(op.BookID),
		hcmcommand.ActorKey(op.actor), hcmcommand.ActionCode(recovered), hcmcommand.ObjectKey("book:"+op.bookKey()),
		hcmcommand.RequestKey(op.RequestID)).Only(ctx)
	// 只有确实未受理的命令可进入新授权流程。
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if cmd.RequestDigest != op.digest || cmd.Outcome != "COMPLETED" {
		return false, ErrConflict
	}
	return true, op.checkEvent(ctx, cmd)
}

// checkEvent 核实原命令、审计和当前实际管理权，失权后不允许借重放恢复。
func (op *operation) checkEvent(ctx context.Context, cmd *ent.HcmCommand) error {
	e, err := op.tx.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID), hcmevent.EventCode(recovered), hcmevent.TenantID(cmd.TenantID),
		hcmevent.BookID(op.BookID), hcmevent.ActorKey(op.actor), hcmevent.TraceID(cmd.TraceID), hcmevent.Outcome("COMPLETED")).Only(ctx)
	if err != nil {
		return err
	}
	var a audit
	// 换绑、失效代次和历史结果均须一致。
	if json.Unmarshal(e.Details, &a) != nil || a.Epoch != op.epoch || a.Binding != op.binding || a.Member != op.member ||
		a.UserID != op.UserID || a.Role != op.role || a.Approval != op.Approval || !a.Until.Equal(op.Until) ||
		a.ApprovalDigest != op.approvalDigest || a.IdentitySource != op.identitySource() ||
		a.Assignment <= 0 || fmt.Sprintf("assignment:%d", a.Assignment) != cmd.ResultRef {
		return ErrConflict
	}
	return op.confirm(ctx)
}

// record 企业配置及账号代次与命令、事件共用同一事务。
func (op *operation) record(ctx context.Context) error {
	if err := op.advance(ctx); err != nil {
		return err
	}
	cmd, err := op.tx.HcmCommand.Create().SetTenantID(int64(op.TenantID)).SetBookID(op.BookID).SetActorKey(op.actor).
		SetActionCode(recovered).SetObjectKey("book:" + op.bookKey()).SetRequestKey(op.RequestID).SetRequestDigest(op.digest).
		SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("assignment:%d", op.assignment.ID)).Save(ctx)
	// 事件必须关联已受理的命令。
	if err != nil {
		return err
	}
	return op.event(ctx, cmd)
}

// advance 既有普通会话不可在恢复后直接获得管理权。
func (op *operation) advance(ctx context.Context) error {
	err := op.tx.HcmAccountEpoch.UpdateOneID(int64(op.UserID)).Where(hcmaccountepoch.Version(op.epoch)).
		AddVersion(1).SetInvalidatedAt(op.at).Exec(ctx)
	if err != nil {
		return err
	}
	// 同次变更只推进一次企业版本。
	return op.tx.HcmTenantGuard.UpdateOneID(int64(op.TenantID)).Where(hcmtenantguard.Version(op.version)).AddVersion(1).Exec(ctx)
}

// event 记录原批准依据、恢复对象、授权期限及前后版本。
func (op *operation) event(ctx context.Context, cmd *ent.HcmCommand) error {
	data, err := json.Marshal(audit{Approval: op.Approval, UserID: op.UserID, Member: op.member, Binding: op.binding, Epoch: op.epoch + 1,
		IdentitySource: op.identitySource(), ApprovalDigest: op.approvalDigest,
		Role: op.role, Catalog: op.catalog, Grant: op.grant.ID, Revision: op.grant.RevisionNo, Assignment: op.assignment.ID,
		Scope: op.scope.ID, From: op.at, Until: op.Until})
	if err != nil {
		return err
	}
	// 保留原初始化和历史事件，只追加本次结果。
	return op.tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(op.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(op.actor).SetEventCode(recovered).SetObjectKey(cmd.ObjectKey).SetPreviousVersion(op.version).
		SetNewVersion(op.version + 1).SetOutcome(cmd.Outcome).SetDetails(data).Exec(ctx)
}

// identitySource 保留已有绑定审计格式；无绑定恢复只记来源类型及独立批准摘要。
func (op *operation) identitySource() string {
	if op.approvalDigest != "" {
		return "REGISTERED_INITIAL"
	}
	return ""
}
