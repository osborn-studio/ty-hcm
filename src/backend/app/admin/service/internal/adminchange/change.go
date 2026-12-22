// 管理交接命令和事件共用外层账号事务，不记录票据明文。
package adminchange

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Change 已受理申请按事件回查，未受理的必须重新核对原票据。
func (s *Store) Change(ctx context.Context, a roles.Actor, c *api.AdminConfirm) (*api.AdminReceipt, error) {
	if c == nil || c.Ticket == "" || len(c.Ticket) > 128 || !shape(c.UserId, c.Action, c.RequestKey) {
		return nil, roles.ErrInvalid
	}
	key := sha256.Sum256([]byte(c.Ticket))
	p := s.lookup(key)
	var receipt *api.AdminReceipt
	op := roles.AccountOperation{Write: true, TargetID: c.UserId}
	err := s.within(ctx, a, op, func(v *state) error {
		var err error
		receipt, err = v.accept(c, p)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	delete(s.drafts, key)
	s.mu.Unlock()
	return receipt, nil
}

// lookup 读取缓存后即释放锁，不在数据库等待期间持有。
func (s *Store) lookup(key [32]byte) draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drafts[key]
}

// valid 过期、换身份、换动作或换目标均不可办理。
func (d draft) valid(v *state, c *api.AdminConfirm) bool {
	i := d.input
	return i != nil && d.actor == v.Actor && d.expires.After(v.Now) && i.UserId == c.UserId && i.RequestKey == c.RequestKey && i.Action == c.Action
}

// accept 所有检查都在锁后执行。
func (v *state) accept(c *api.AdminConfirm, d draft) (*api.AdminReceipt, error) {
	old, err := v.prior(c)
	if old != nil || err != nil {
		return old, err
	}
	if !d.valid(v, c) {
		return nil, roles.ErrConflict
	}
	if err = v.check(d.input); err != nil {
		return nil, err
	}
	if v.signature() != d.digest {
		return nil, roles.ErrConflict
	}
	return v.commit(c, d.input)
}

// commit 变更、审计和企业版本一起生效。
func (v *state) commit(c *api.AdminConfirm, in *api.AdminInput) (*api.AdminReceipt, error) {
	next, err := v.apply()
	if err != nil {
		return nil, err
	}
	r := &api.AdminReceipt{GuardVersion: v.view.GuardVersion + 1, Action: c.Action, Released: c.Action == "HANDOVER" && v.From.Equal(v.Now)}
	if err = v.record(c, in, next, r); err != nil {
		return nil, err
	}
	return r, v.tx.HcmTenantGuard.UpdateOneID(int64(v.Actor.TenantID)).AddVersion(1).Exec(v.ctx)
}

// principal 操作者包括账号代次和成员，换绑后不允许回查。
func (v *state) principal() string {
	return fmt.Sprintf("%d/%d/%d", v.Actor.UserID, v.Actor.MembershipID, v.Actor.Epoch)
}

// object 明确被办理人或接替人。
func object(c *api.AdminConfirm) string { return fmt.Sprintf("administrator:%d", c.UserId) }

// digest 请求摘要绑定高熵随机票据。
func digest(c *api.AdminConfirm) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Ticket))) }

// prior 原键换票不能替换已经受理的结果。
func (v *state) prior(c *api.AdminConfirm) (*api.AdminReceipt, error) {
	cmd, err := v.tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(v.Actor.TenantID)), hcmcommand.BookID(v.Actor.BookID),
		hcmcommand.ActorKey(v.principal()), hcmcommand.ActionCode("ADMIN_"+c.Action), hcmcommand.ObjectKey(object(c)), hcmcommand.RequestKey(c.RequestKey)).Only(v.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if cmd.RequestDigest != digest(c) || cmd.Outcome != "COMPLETED" {
		return nil, roles.ErrConflict
	}
	return v.receipt(cmd, c.Action)
}

// receipt 回查已完成的命令，缺失同一操作的事件时拒绝重做。
func (v *state) receipt(cmd *ent.HcmCommand, action string) (*api.AdminReceipt, error) {
	e, err := v.tx.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID), hcmevent.TenantID(cmd.TenantID), hcmevent.BookID(v.Actor.BookID),
		hcmevent.EventCode(cmd.ActionCode), hcmevent.ActorKey(cmd.ActorKey), hcmevent.ObjectKey(cmd.ObjectKey)).Only(v.ctx)
	if err != nil {
		return nil, err
	}
	var h history
	if json.Unmarshal(e.Details, &h) != nil || h.Result == nil || h.Result.Action != action {
		return nil, roles.ErrConflict
	}
	return h.Result, nil
}

// history 留存原时段、操作原因、接替对象和确认结果。
type history struct {
	Before   *api.AdminStatus  `json:"before"`
	Input    *api.AdminInput   `json:"input"`
	At       time.Time         `json:"effectiveAt"`
	Gap      string            `json:"gapAfter"`
	Evidence string            `json:"evidenceRef"`
	Result   *api.AdminReceipt `json:"result"`
}

// record 与管理范围变更原子提交。
func (v *state) record(c *api.AdminConfirm, in *api.AdminInput, next string, r *api.AdminReceipt) error {
	raw, err := json.Marshal(history{v.view, in, v.From, next, v.evidence, r})
	if err != nil {
		return err
	}
	cmd, err := v.tx.HcmCommand.Create().SetTenantID(int64(v.Actor.TenantID)).SetBookID(v.Actor.BookID).
		SetActorKey(v.principal()).SetTraceID(rand.Text()).SetActionCode("ADMIN_" + c.Action).
		SetObjectKey(object(c)).SetRequestKey(c.RequestKey).SetRequestDigest(digest(c)).
		SetOutcome("COMPLETED").SetResultRef(fmt.Sprintf("%s:%d", object(c), r.GuardVersion)).Save(v.ctx)
	if err != nil {
		return err
	}
	return v.tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(v.Actor.BookID).SetCommandID(cmd.ID).
		SetTraceID(cmd.TraceID).SetActorKey(cmd.ActorKey).SetEventCode(cmd.ActionCode).SetDetails(raw).
		SetOutcome(cmd.Outcome).SetObjectKey(cmd.ObjectKey).SetNewVersion(r.GuardVersion).SetPreviousVersion(v.view.GuardVersion).Exec(v.ctx)
}
