// 审计保留办理依据和历史版本，预览票据只计算不可逆摘要。
package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// eventDetails 避免在审计中复制登录名、人员资料、口令或可重用票据。
type eventDetails struct {
	Result          Receipt `json:"result"`                   // 当时的受理版本
	Reason          string  `json:"reason"`                   // 操作原因
	PreviousBinding int64   `json:"previousBinding"`          // 原身份关联，供历史追溯
	Assignments     int64   `json:"assignments"`              // 终止分配数
	Delegations     int64   `json:"delegations"`              // 终止委托数
	PreservesAdmin  bool    `json:"preservesAdmin,omitempty"` // 首次核准本人后保留既有管理分配
	Review          *Review `json:"review,omitempty"`         // 提交人、核对人和申请号，单人办理时没有
}

// principal 身份代次改变后不再拥有旧请求。
func (x session) principal() string {
	a := x.actor
	return fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, a.Epoch)
}

// digest 仅编码固定的四个标量确认字段，参数边界由 JSON 保留。
func digest(c Confirm) string {
	raw, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// replay 同账套、操作者、动作和对象的同一请求不能更换含义。
func (x session) replay(c Confirm) (Receipt, bool, error) {
	cmd, err := x.tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(x.actor.TenantID)),
		hcmcommand.BookID(x.actor.BookID), hcmcommand.ActorKey(x.principal()), hcmcommand.ActionCode("ACCOUNT_"+c.Action),
		hcmcommand.ObjectKey(fmt.Sprintf("account:%d", c.ID)),
		hcmcommand.RequestKey(c.RequestKey)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	if cmd.RequestDigest != digest(c) || cmd.Outcome != "COMPLETED" {
		return Receipt{}, false, ErrConflict
	}
	r, err := x.receipt(cmd)
	return r, true, err
}

// receipt 回查时仍需能管理当前目标，不能借历史请求越过账套边界。
func (x session) receipt(cmd *ent.HcmCommand) (Receipt, error) {
	e, err := x.tx.HcmEvent.Query().Where(hcmevent.TenantID(cmd.TenantID), hcmevent.BookID(x.actor.BookID),
		hcmevent.CommandID(cmd.ID), hcmevent.EventCode(cmd.ActionCode), hcmevent.ActorKey(cmd.ActorKey)).Only(x.ctx)
	if err != nil {
		return Receipt{}, err
	}
	var d eventDetails
	if err = json.Unmarshal(e.Details, &d); err != nil {
		return Receipt{}, err
	}
	if e.ObjectKey != fmt.Sprintf("account:%d", d.Result.ID) || "ACCOUNT_"+d.Result.Action != cmd.ActionCode {
		return Receipt{}, ErrConflict
	}
	if _, err = x.one(d.Result.ID); err != nil {
		return Receipt{}, err
	}
	return d.Result, nil
}

// command 固定受理时的账号、账套和请求摘要。
func (x session) command(c Confirm, r Receipt) (*ent.HcmCommand, error) {
	return x.tx.HcmCommand.Create().SetTenantID(int64(x.actor.TenantID)).SetBookID(x.actor.BookID).
		SetActorKey(x.principal()).SetTraceID(rand.Text()).SetActionCode("ACCOUNT_" + c.Action).
		SetObjectKey(fmt.Sprintf("account:%d", c.ID)).SetRequestKey(c.RequestKey).SetRequestDigest(digest(c)).
		SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("account:%d:%d", r.ID, r.Version)).Save(x.ctx)
}

// auditDetails 只记录办理结果和已核验影响，不写入核准人员资料。
func (p pending) auditDetails(r Receipt) ([]byte, error) {
	return json.Marshal(eventDetails{Result: r, Reason: p.Input.Reason, PreviousBinding: p.Binding,
		Assignments: p.View.Assignments, Delegations: p.View.Delegations, PreservesAdmin: p.View.PreservesAdmin, Review: p.Review})
}

// record 事件使用实际账号主键，供多账套目录追溯无分配的新建账号。
func (x session) record(c Confirm, p pending, r Receipt) error {
	raw, err := p.auditDetails(r)
	// 审计信息无法编码时不得留下受理记录。
	if err != nil {
		return err
	}
	cmd, err := x.command(c, r)
	// 事件必须关联已落库的唯一受理单。
	if err != nil {
		return err
	}
	event := x.tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(x.actor.BookID).SetCommandID(cmd.ID).
		SetTraceID(cmd.TraceID).SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetDetails(raw).
		SetOutcome(cmd.Outcome).SetObjectKey(fmt.Sprintf("account:%d", r.ID)).SetNewVersion(r.Version)
	// 新建账号没有原版本。
	if p.Input.ExpectedVersion > 0 {
		event.SetPreviousVersion(p.Input.ExpectedVersion)
	}
	return event.Exec(x.ctx)
}
