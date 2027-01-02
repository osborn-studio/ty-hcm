package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// accessPrincipal 只用已核准操作者和会话代次，不记录令牌。
func accessPrincipal(a roles.Actor) string {
	return fmt.Sprintf("user:%d:member:%d:epoch:%d", a.UserID, a.MembershipID, a.Epoch)
}

// targetRef 幂等结果只允许回放到原企业的同一绑定。
func (x *directRequest) targetRef() string {
	return fmt.Sprintf("user:%d:binding:%d", x.id, x.target.BindingID)
}

// replayDirect 原件和事件同时存在才能返回最初受理结果。
func (x *directRequest) replayDirect(ctx context.Context) error {
	a := x.Actor
	cmd, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(a.TenantID)), hcmcommand.BookID(a.BookID),
		hcmcommand.ActorKey(accessPrincipal(a)), hcmcommand.ActionCode("DIRECT_CHANGE"), hcmcommand.RequestKey(x.in.RequestKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return x.priorHold(ctx)
	}
	if err != nil {
		return err
	}
	if !x.write || cmd.ObjectKey != x.targetRef() || cmd.RequestDigest != orgDigest(x.in) {
		return ErrConflict
	}
	return x.readDirect(ctx, cmd)
}

// readDirect 要求原事件的受理号和版本均有效。
func (x *directRequest) readDirect(ctx context.Context, cmd *ent.HcmCommand) error {
	a := x.Actor
	e, err := x.Tx.HcmEvent.Query().Where(hcmevent.TenantID(cmd.TenantID), hcmevent.BookID(a.BookID), hcmevent.CommandID(cmd.ID), hcmevent.EventCode(cmd.ActionCode)).Only(ctx)
	if err != nil {
		return err
	}
	var v directEvent
	if json.Unmarshal(e.Details, &v) != nil || v.Receipt.GetId() < 1 || v.Receipt.GetVersion() < 1 {
		return ErrConflict
	}
	x.receipt = v.Receipt
	return nil
}

// directEvent 附带原因、目标和受理结果，禁止写入个人业务内容。
type directEvent struct {
	Action  string             // 授予、拒绝或撤回
	Reason  string             // 经办理由
	Receipt *api.DirectReceipt // 可回放的受理结果
	Impact  *api.DirectImpact  // 确认时的影响
}

// recordDirect 没有编号的回执表示授权待核，只登记申请。
func (x *directRequest) recordDirect(ctx context.Context) error {
	if x.receipt.Id == 0 {
		return x.holdDirect(ctx)
	}
	return x.recordGrant(ctx)
}

// recordGrant 使用独立事件与命令，不推进其他目录版本。
func (x *directRequest) recordGrant(ctx context.Context) error {
	a, r := x.Actor, x.receipt
	payload, err := json.Marshal(directEvent{x.in.Action, x.in.Reason, r, x.impact})
	if err != nil {
		return err
	}
	cmd, err := x.Tx.HcmCommand.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetActorKey(accessPrincipal(a)).
		SetActionCode("DIRECT_CHANGE").SetObjectKey(x.targetRef()).SetRequestKey(x.in.RequestKey).SetRequestDigest(orgDigest(x.in)).
		SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("direct:%d:%d", r.Id, r.Version)).Save(ctx)
	if err != nil {
		return err
	}
	// 撤回在更新原件时就已同步关闭来源。
	if x.in.Action != "REVOKE" {
		if err = x.recordBasis(ctx, cmd); err != nil {
			return err
		}
	}
	return x.directHistory(ctx, cmd, payload)
}

// recordBasis 登记来源依据，并在授权已生效时解除受让账号的入职专用。明确拒绝不会解除。
func (x *directRequest) recordBasis(ctx context.Context, cmd *ent.HcmCommand) error {
	g := grantbasis.Grant{Tenant: cmd.TenantID, Book: x.Actor.BookID, Kind: grantbasis.Direct, Row: x.receipt.Id, Deny: x.in.Action == "DENY",
		Binding: x.target.BindingID, Command: cmd.ID, At: x.Now, Person: x.target.PersonKey, From: x.in.From, Intent: grantbasis.Intent(x.in)}
	if err := grantbasis.Record(ctx, x.Tx, []grantbasis.Grant{g}); err != nil {
		return err
	}
	return data.OpenEntryAccount(ctx, x.Tx, g)
}

// directHistory 受理和授权依据落在同一事务，失败不留下半份授权。
func (x *directRequest) directHistory(ctx context.Context, cmd *ent.HcmCommand, payload []byte) error {
	a, r := x.Actor, x.receipt
	event := x.Tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(a.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetObjectKey(cmd.ObjectKey).SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetNewVersion(r.Version).SetOutcome(cmd.Outcome).SetDetails(payload)
	if r.Version > 1 {
		event.SetPreviousVersion(r.Version - 1)
	}
	return event.Exec(ctx)
}
