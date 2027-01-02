// 在账号、企业和账套锁后重新授权，并原子受理。
package allocation

import (
	"context"
	"crypto/sha256"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// Change 同键确认先核对已提交命令，失败保留票据以便安全重试。
func (s *Store) Change(ctx context.Context, a roles.Actor, c *api.AllocationConfirm) (*api.AllocationReceipt, error) {
	if c == nil || c.Ticket == "" || len(c.Ticket) > 128 || !shape(c.Action, c.UserId, c.RoleId, c.RequestKey) {
		return nil, roles.ErrInvalid
	}
	key := sha256.Sum256([]byte(c.Ticket))
	p := s.lookup(key)
	// 先根据授权快照确定事务的账号范围。
	var out *api.AllocationReceipt
	op := roles.AccountOperation{Write: true, TargetID: c.UserId}
	err := s.within(ctx, a, op, func(x *operation) error {
		var e error
		out, e = x.accept(c, p)
		return e
	})
	if err != nil {
		return nil, err
	}
	s.discard(key)
	return granted(out)
}

// granted 申请已经提交但没有授权时，不能返回授予成功的回执。
func granted(out *api.AllocationReceipt) (*api.AllocationReceipt, error) {
	if out == nil {
		return nil, grantbasis.ErrHeld
	}
	return out, nil
}

// lookup 取出预览快照，数据库操作不占用预览缓存锁。
func (s *Store) lookup(key [32]byte) draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drafts[key]
}

// discard 只在事务成功提交之后销毁预览。
func (s *Store) discard(key [32]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.drafts, key)
}

// accept 票据内容、企业版本、授权上限和核准依据全部核对后才能写业务表。回执为空表示只存了待核申请。
func (x *operation) accept(c *api.AllocationConfirm, p draft) (*api.AllocationReceipt, error) {
	prior, err := x.replay(c)
	if prior != nil || err != nil {
		return prior, err
	}
	// 同一请求已存为待核时只回原结果，不重复登记。
	if done, err := x.holdRequest(c).Prior(x.ctx, x.tx.Client()); done || err != nil {
		return nil, err
	}
	if err = x.recheck(c, p); err != nil {
		return nil, err
	}
	held, err := x.held(p.input)
	if err != nil {
		return nil, err
	}
	if held {
		return nil, x.saveHold(c, p.input)
	}
	return x.commit(c, p)
}

// commit 把授权、事件和版本作为整体提交。
func (x *operation) commit(c *api.AllocationConfirm, p draft) (*api.AllocationReceipt, error) {
	id, err := x.persist(p.input)
	if err != nil {
		return nil, err
	}
	receipt := &api.AllocationReceipt{RecordId: id, GuardVersion: x.guard + 1, Action: c.Action}
	if err = x.record(c, p.input, receipt); err != nil {
		return nil, err
	}
	return receipt, x.tx.HcmTenantGuard.UpdateOneID(int64(x.actor.TenantID)).AddVersion(1).Exec(x.ctx)
}

// recheck 按锁后的管理资格、实际人员和事项范围重新核验票据。
func (x *operation) recheck(c *api.AllocationConfirm, p draft) error {
	if !p.match(x, c) {
		return roles.ErrConflict
	}
	if err := x.inspect(p.input); err != nil {
		return err
	}
	// 预览后发生的变化不能被确认静默覆盖。
	sum, err := x.signature()
	if err != nil {
		return err
	}
	if sum != p.snapshot {
		return roles.ErrConflict
	}
	return nil
}

// persist 撤销只关闭该成员和该角色，调店不修改角色上限。
func (x *operation) persist(i *api.AllocationInput) (int64, error) {
	if i.Action == "LIMIT" {
		return x.revise(i)
	}
	return memberwrite.Apply(x.ctx, x.tx, x.memberInput(i))
}

// memberInput 仅把当前已核验的人员绑定和个人选择交给分配写入层。
func (x *operation) memberInput(i *api.AllocationInput) memberwrite.Input {
	return memberwrite.Input{TenantID: int64(x.actor.TenantID), BookID: x.actor.BookID, RoleID: int64(i.RoleId),
		MembershipID: int64(x.target.MembershipID), BindingID: x.target.BindingID, ActorID: int64(x.actor.UserID),
		At: x.now, From: x.from, Until: x.until, Reason: i.Reason, Revoke: i.Action == "REVOKE", Scopes: x.scopes}
}

// revise 业务事项使用独立平台目录，不复用管理菜单。
func (x *operation) revise(i *api.AllocationInput) (int64, error) {
	it := scopeitem.Item{Resource: x.item.Resource, Action: x.item.Action, Name: x.item.Name}
	link, err := scopeitem.Ensure(x.ctx, x.tx, it)
	if err != nil {
		return 0, err
	}
	in := scopelimit.Input{TenantID: int64(x.actor.TenantID), BookID: x.actor.BookID, RoleID: int64(i.RoleId),
		PermissionID: link.PermissionID, MenuID: link.MenuID, Resource: it.Resource, Action: it.Action, Reason: i.Reason,
		At: x.now, Until: x.until, Objects: x.limit, Profile: x.item.Profile}
	return scopelimit.Apply(x.ctx, x.tx, in)
}
