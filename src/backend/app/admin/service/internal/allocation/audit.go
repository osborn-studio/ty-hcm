// 授权命令和审计与业务修改在同一事务中，不记录可重用的确认票据。
package allocation

import (
	"crypto/rand"
	"crypto/sha256"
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

// history 记录原请求和所替换分配，历史记录可按标识回查。
type history struct {
	Input  *api.AllocationInput   `json:"input"`  // 请求依据
	Prior  []int64                `json:"prior"`  // 原分配
	Result *api.AllocationReceipt `json:"result"` // 回执
}

// principal 登录凭据轮换不改变代次，换绑则无法再回读。
func (x *operation) principal() string {
	a := x.actor
	return fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, a.Epoch)
}

// object 角色和账号是同一操作的不可拆分部分。
func object(c *api.AllocationConfirm) string {
	return fmt.Sprintf("scope:%d:%d", c.RoleId, c.UserId)
}

// digest 以高熵票据摘要绑定授权意图，其他请求字段由回查键确定。
func digest(c *api.AllocationConfirm) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Ticket)))
}

// replay 相同请求只能回读原来的结果，不能追加授权。
func (x *operation) replay(c *api.AllocationConfirm) (*api.AllocationReceipt, error) {
	cmd, err := x.tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(x.actor.TenantID)),
		hcmcommand.BookID(x.actor.BookID), hcmcommand.ActorKey(x.principal()), hcmcommand.ObjectKey(object(c)),
		hcmcommand.ActionCode("SCOPE_"+c.Action), hcmcommand.RequestKey(c.RequestKey)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 只回放同一票据已完成的受理结果。
	if cmd.Outcome != "COMPLETED" || cmd.RequestDigest != digest(c) {
		return nil, roles.ErrConflict
	}
	if err = x.targetAccount(c.UserId); err != nil {
		return nil, err
	}
	return x.receipt(cmd)
}

// receipt 回放只返回已受理的版本，页面随后重新查询当前配置。
func (x *operation) receipt(cmd *ent.HcmCommand) (*api.AllocationReceipt, error) {
	e, err := x.tx.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID), hcmevent.BookID(x.actor.BookID),
		hcmevent.TenantID(cmd.TenantID), hcmevent.ObjectKey(cmd.ObjectKey), hcmevent.ActorKey(cmd.ActorKey),
		hcmevent.EventCode(cmd.ActionCode)).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	var h history
	if err = json.Unmarshal(e.Details, &h); err != nil {
		return nil, err
	}
	if h.Result == nil || "SCOPE_"+h.Result.Action != cmd.ActionCode {
		return nil, roles.ErrConflict
	}
	return h.Result, nil
}

// record 任一步失败均交由外层事务回滚。
func (x *operation) record(c *api.AllocationConfirm, in *api.AllocationInput, out *api.AllocationReceipt) error {
	raw, err := json.Marshal(history{Input: in, Prior: x.view.AssignmentIDs, Result: out})
	if err != nil {
		return err
	}
	cmd, err := x.command(c, digest(c), out.GuardVersion).Save(x.ctx)
	if err != nil {
		return err
	}
	// 仅个人分配新增原件，调上限不产生工作来源。
	if in.Action == "ASSIGN" {
		g := x.source(in, cmd.ID, out.RecordId)
		if err = grantbasis.Record(x.ctx, x.tx, []grantbasis.Grant{g}); err != nil {
			return err
		}
		if err = x.openEntry(g, len(x.scopes)); err != nil {
			return err
		}
	}
	return x.event(cmd, raw, out.GuardVersion).Exec(x.ctx)
}

// openEntry 授权已生效时解除受让账号的入职专用。没有选定任何门店等范围的角色分配不算业务授权。
func (x *operation) openEntry(g grantbasis.Grant, scopes int) error {
	if g.Kind == grantbasis.Assignment && scopes == 0 {
		return nil
	}
	return data.OpenEntryAccount(x.ctx, x.tx, g)
}

// command 单角色与整批办理都按角色和目标账号区分操作对象。
func (x *operation) command(c *api.AllocationConfirm, proof string, next int64) *ent.HcmCommandCreate {
	return x.tx.HcmCommand.Create().SetTenantID(int64(x.actor.TenantID)).SetBookID(x.actor.BookID).
		SetActorKey(x.principal()).SetTraceID(rand.Text()).SetActionCode("SCOPE_" + c.Action).
		SetObjectKey(object(c)).SetRequestKey(c.RequestKey).SetRequestDigest(proof).
		SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("%s:%d", object(c), next))
}

// event 使用对应业务命令的追踪号并记录同一企业版本变更。
func (x *operation) event(cmd *ent.HcmCommand, raw []byte, next int64) *ent.HcmEventCreate {
	return x.tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(x.actor.BookID).SetCommandID(cmd.ID).
		SetTraceID(cmd.TraceID).SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetDetails(raw).
		SetOutcome(cmd.Outcome).SetObjectKey(cmd.ObjectKey).SetNewVersion(next).SetPreviousVersion(x.guard)
}

// source 单项和整批均使用本次锁内核准的成员身份。
func (x *operation) source(in *api.AllocationInput, command, row int64) grantbasis.Grant {
	return grantbasis.Grant{Tenant: int64(x.actor.TenantID), Book: x.actor.BookID, Kind: grantbasis.Assignment,
		Binding: x.target.BindingID, Command: command, Row: row, At: x.now, Person: x.target.PersonKey, From: in.From, Intent: grantbasis.Intent(in)}
}
