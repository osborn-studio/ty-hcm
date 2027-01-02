// 待核授权由第二位管理员核准或放弃。核准时按申请内容重新核算，任何一项不同都不能生效。
package allocation

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// HoldDecision 核准只指明申请与依据，范围和期限不能另行提交。
type HoldDecision struct {
	ID       int64               // 申请受理号
	User     uint32              // 受让账号，用于取得账号锁
	Evidence grantbasis.Evidence // 核准件及其工作或独立依据
}

// heldGrant 是锁内读出的一份原申请。
type heldGrant struct {
	*operation                       // 核准人的事务与身份
	cmd        *ent.HcmCommand       // 原受理记录
	detail     grantbasis.HoldDetail // 原申请内容
}

// ApproveGrantHold 第二位管理员核准后立即生效，返回新授权编号。同一核准重复提交返回同一编号。
func (s *Store) ApproveGrantHold(ctx context.Context, a roles.Actor, in HoldDecision) (int64, error) {
	if in.ID <= 0 || in.User == 0 || !in.Evidence.Valid() {
		return 0, roles.ErrInvalid
	}
	var row int64
	// 锁住受让账号，核准期间不能换绑或停用。
	op := roles.AccountOperation{TargetID: in.User, Write: true}
	err := s.within(ctx, a, op, func(x *operation) error {
		h, err := x.openHold(in.ID)
		if err != nil {
			return err
		}
		row, err = h.approve(in)
		return err
	})
	if err != nil {
		return 0, err
	}
	return row, nil
}

// DropGrantHold 放弃申请不产生也不收回任何授权，受让账号已经停用时仍可办理。
func (s *Store) DropGrantHold(ctx context.Context, a roles.Actor, id int64) error {
	return s.within(ctx, a, roles.AccountOperation{Write: true}, func(x *operation) error {
		h, err := x.openHold(id)
		if err != nil {
			return err
		}
		q := h.decision(grantbasis.HoldDrop, sourceHash(id))
		// 已经核准的申请不能改为放弃，重复放弃不再登记。
		if done, err := q.decided(); done != nil || err != nil {
			return err
		}
		if _, err = q.accept("drop"); err != nil {
			return err
		}
		return h.settle()
	})
}

// settle 申请有了处理结果就办结，不再算作企业未决的受理。
func (h heldGrant) settle() error {
	return h.tx.HcmCommand.UpdateOne(h.cmd).Where(c.Outcome("ACCEPTED")).SetOutcome("COMPLETED").Exec(h.ctx)
}

// openHold 只读取本企业本账套的申请，受理记录和内容必须同时存在。
func (x *operation) openHold(id int64) (heldGrant, error) {
	h := heldGrant{operation: x}
	var err error
	h.cmd, err = x.tx.HcmCommand.Query().Where(c.ID(id), c.TenantID(int64(x.actor.TenantID)), c.BookID(x.actor.BookID),
		c.ActionCode(grantbasis.HoldAction)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return h, roles.ErrNotFound
	}
	if err != nil {
		return h, err
	}
	// 申请内容只在事件里，缺失时不能核准。
	row, err := x.tx.HcmEvent.Query().Where(e.CommandID(id), e.TenantID(h.cmd.TenantID), e.EventCode(grantbasis.HoldAction)).Only(x.ctx)
	if err != nil {
		return h, err
	}
	return h, json.Unmarshal(row.Details, &h.detail)
}

// approve 先核对双方身份和是否已处理，再以发起人身份重新核算并写入。
func (h heldGrant) approve(in HoldDecision) (int64, error) {
	first, err := h.initiator(in.User)
	if err != nil {
		return 0, err
	}
	q := h.decision(grantbasis.HoldApprove, sourceHash(in))
	done, err := q.decided()
	if err != nil {
		return 0, err
	}
	if done != nil {
		var row int64
		_, err = fmt.Sscanf(done.ResultRef, "grant:%d", &row)
		return row, err
	}
	return h.install(first, q, in.Evidence)
}

// install 授权、核准记录和来源依据在同一事务内写入，任何一步失败都整体回滚。
func (h heldGrant) install(first *operation, q sourceCommand, proof grantbasis.Evidence) (int64, error) {
	g, err := first.installHold(h.detail)
	if err != nil {
		return 0, err
	}
	cmd, err := q.accept(fmt.Sprintf("grant:%d", g.Row))
	if err != nil {
		return 0, err
	}
	// 来源依据指向核准记录，不指向原申请。
	g.Command = cmd.ID
	if err = grantbasis.Approved(h.ctx, h.tx, g, proof); err != nil {
		return 0, err
	}
	// 提交时不解除，核准使授权生效后才解除。
	if err = h.openEntry(g, len(first.scopes)); err != nil {
		return 0, err
	}
	return g.Row, h.settle()
}

// initiator 核准人不能是发起人、受让人或其中任何一位的其他账号。发起人失去管理资格时申请作废。
func (h heldGrant) initiator(user uint32) (*operation, error) {
	if h.detail.User != user {
		return nil, roles.ErrConflict
	}
	if err := h.targetAccount(user); err != nil {
		return nil, err
	}
	// 申请之后换绑的账号不再是原受让人。
	if h.target.BindingID != h.detail.Binding {
		return nil, roles.ErrConflict
	}
	if err := h.distinct(h.target.PersonKey, h.catalog.ManagerKey(h.actor.UserID)); err != nil {
		return nil, err
	}
	first := *h.operation
	if err := readPrincipal(h.cmd.ActorKey, &first.actor); err != nil {
		return nil, err
	}
	return &first, sourceCommand{operation: h.operation}.reviewOffer(first.actor, h.cmd.ResultRef)
}

// decision 每份申请只有一个处理对象，核准和放弃互斥。
func (h heldGrant) decision(action, digest string) sourceCommand {
	return sourceCommand{h.operation, action, holdObject(h.cmd.ID), "decision", digest}
}

// holdObject 处理记录指回原申请的受理号。
func holdObject(id int64) string { return fmt.Sprintf("hold:%d", id) }

// decided 读取已有的处理结果。同一核准可以重放，其他处理一律冲突。
func (q sourceCommand) decided() (*ent.HcmCommand, error) {
	row, err := q.tx.HcmCommand.Query().Where(c.TenantID(int64(q.actor.TenantID)), c.BookID(q.actor.BookID), c.ObjectKey(q.object),
		c.ActionCodeIn(grantbasis.HoldApprove, grantbasis.HoldDrop)).Only(q.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.ActionCode != q.action || row.RequestDigest != q.digest {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// upcoming 预约时刻已经过去时从核准时生效，不补发过去的授权。
func (x *operation) upcoming(from string) string {
	at, err := time.Parse(time.RFC3339, from)
	if err == nil && !at.After(x.now) {
		return ""
	}
	return from
}
