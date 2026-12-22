// 账号确认与回查均先复验当前管理权限。业务写入、审计及版本变化同事务。
package accounts

import (
	"context"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Receipt 仅返回提交当时的受理结果，不回传旧人员信息。
type Receipt struct {
	ID      uint32 `json:"id"`      // 实际账号
	Action  string `json:"action"`  // 操作
	Status  string `json:"status"`  // 受理状态
	Version int64  `json:"version"` // 新失效版本
	Bound   bool   `json:"bound"`   // 受理后是否有关联
}

// operation 仅在本人预览有效时使用开户登录名参与锁定。
func (p pending) operation(id uint32, ok bool) roles.AccountOperation {
	op := roles.AccountOperation{TargetID: id, Write: true}
	// 无有效预览的请求只允许尝试回读自己的受理记录。
	if ok {
		op.Username = p.Input.Username
	}
	return op
}

// Change 同一身份和请求的结果可回放，已提交请求不依赖内存预览。
func (s *Store) Change(ctx context.Context, a roles.Actor, c Confirm) (Receipt, error) {
	// 仅接受完整的请求标识和不透明票据。
	if !requestOK(c.RequestKey) || !textOK(c.Ticket, 128) || !textOK(c.Action, 16) {
		return Receipt{}, ErrInvalid
	}
	p, ok := s.lookup(a, c)
	var out Receipt
	err := s.within(ctx, a, p.operation(c.ID, ok), func(x session) error {
		var e error
		out, e = x.accept(c, p, ok)
		return e
	})
	// 整个事务成功后方可清除预览。
	if err != nil {
		return Receipt{}, err
	}
	s.forget(c)
	return out, nil
}

// apply 预览影响、目录依据及关联均须一致，过期结果不能直接落盘。
func (x session) apply(p pending, c Confirm) (Receipt, error) {
	r, err := x.writeChange(p, c)
	if err != nil {
		return Receipt{}, err
	}
	return r, x.tx.HcmTenantGuard.UpdateOneID(int64(x.actor.TenantID)).AddVersion(1).Exec(x.ctx)
}

// writeChange 写入账号与受理证明，由外层按整次办理推进控制版本。
func (x session) writeChange(p pending, c Confirm) (Receipt, error) {
	id, err := accountwrite.Apply(x.ctx, x.tx, p.writeInput(x.snapshot))
	// 失败时不记录受理结果。
	if err != nil {
		return Receipt{}, err
	}
	// 保留管理分配时必须确认写后完整时段未变。
	if err = x.checkPreserved(p); err != nil {
		return Receipt{}, err
	}
	r := Receipt{ID: id, Action: c.Action, Status: p.View.Status, Version: p.Input.ExpectedVersion + 1, Bound: p.View.NextPerson != ""}
	// 记录受理依据后再推进企业控制版本。
	if err = x.record(c, p, r); err != nil {
		return Receipt{}, err
	}
	return r, nil
}

// recheck 只核验本机受控目录，不等待人工确认或远程回执。
func (x session) recheck(p pending) error {
	person, err := resolvePerson(p.Actor, p.Input.PersonKey)
	// 目录损坏与核准对象变化采用不同业务错误。
	if err == ErrDirectory {
		return err
	}
	if err != nil || person != p.Person {
		return ErrConflict
	}
	fresh := pending{Actor: p.Actor, Input: p.Input, Person: person}
	// 以锁后时刻及当前数据库重新计算影响。
	if err = x.inspect(&fresh); err != nil {
		return err
	}
	// 不允许目录换版、分配替换或从保留变成清退。
	if !p.sameImpact(fresh) {
		return ErrConflict
	}
	return nil
}

// sameImpact 核对预览展示项及服务端保留的身份、分配、核准版本和管理时段。
func (p pending) sameImpact(fresh pending) bool {
	return fresh.View == p.View && fresh.Member == p.Member && fresh.Binding == p.Binding &&
		fresh.Admin == p.Admin && fresh.ManagerVersion == p.ManagerVersion && fresh.Coverage == p.Coverage
}

// writeInput 仅使用锁内复核的身份、人员核验依据和时间。
func (p pending) writeInput(v roles.AccountSnapshot) accountwrite.Input {
	c := p.Input
	return accountwrite.Input{TenantID: p.Actor.TenantID, UserID: c.ID, MembershipID: p.Member, ExpectedVersion: c.ExpectedVersion,
		Action: c.Action, Username: c.Username, Realname: c.Realname, PasswordHash: p.Hash, PersonKey: p.Person.PersonKey,
		EvidenceRef: p.Person.EvidenceRef, At: v.Now, Admin: p.Admin}
}

// accept 只对首次受理要求当前存在有效的本人预览。
func (x session) accept(c Confirm, p pending, ok bool) (Receipt, error) {
	prior, exists, err := x.replay(c)
	// 已受理请求通过原有权限与摘要核对后直接回读。
	if err != nil || exists {
		return prior, err
	}
	// 首次受理必须持有本人有效且同版本的票据。
	if !ok || !p.Until.After(x.snapshot.Now) || p.View.GuardVersion != x.snapshot.Guard {
		return Receipt{}, ErrConflict
	}
	// 复验目录、关联、原分配及全部管理时段，任何变化都不得落盘。
	if err = x.recheck(p); err != nil {
		return Receipt{}, err
	}
	return x.apply(p, c)
}
