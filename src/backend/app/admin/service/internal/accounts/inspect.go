// 变更影响由服务端重算，确认时重新检查版本、核准来源和管理覆盖。
package accounts

import (
	"context"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Preview 不持数据库锁执行口令处理和外部目录读取。
func (s *Store) Preview(ctx context.Context, a roles.Actor, c Change, secret string) (Impact, string, error) {
	p, err := s.prepare(a, c, secret)
	if err != nil {
		return Impact{}, "", err
	}
	err = s.within(ctx, a, roles.AccountOperation{}, func(x session) error { return x.inspect(&p) })
	if err != nil {
		return Impact{}, "", err
	}
	token, err := s.remember(p)
	return p.View, token.Ticket, err
}

// prepare 非新增账号不接收密码。实际凭据仅在确认时写入。
func (s *Store) prepare(a roles.Actor, c Change, secret string) (pending, error) {
	if !c.valid(secret != "") {
		return pending{}, ErrInvalid
	}
	p := pending{Actor: a, Input: c}
	if c.Action == "CREATE" {
		hash, err := s.auth.OnboardPassword(secret)
		if err != nil {
			return pending{}, ErrInvalid
		}
		p.Hash = hash
	}
	person, err := resolvePerson(a, c.PersonKey)
	p.Person = person
	return p, err
}

// resolvePerson 不按姓名匹配，不借用同一企业其他账套的证据。
func resolvePerson(a roles.Actor, key string) (Person, error) {
	if key == "" {
		return Person{}, nil
	}
	people, err := approved(a)
	if err != nil {
		return Person{}, err
	}
	for _, person := range people {
		if person.PersonKey == key {
			return person, nil
		}
	}
	return Person{}, ErrInvalid
}

// inspect 现有账号必须仍在本次管理范围内，且不能使任一管理时段出现空缺。
func (x session) inspect(p *pending) error {
	c := p.Input
	p.View = Impact{GuardVersion: x.snapshot.Guard, Action: c.Action, Status: "NORMAL", Username: c.Username, Realname: c.Realname}
	if c.Action == "CREATE" {
		return x.uniqueLogin(c.Username)
	}
	r, err := x.one(c.ID)
	if err != nil {
		return err
	}
	if c.ExpectedVersion != r.Epoch || !permitted(c, r) {
		return ErrConflict
	}
	p.Member, p.Binding = r.MembershipID, r.BindingID
	p.impact(r)
	if c.Action == "ENABLE" {
		return nil
	}
	return x.protect(p)
}

// protect 先核对首次关联能否保留本人原管理分配，其余变更再检查移除后的管理时段，最后核对是否须由另一人核对。
func (x session) protect(p *pending) error {
	windows, err := adminscope.Timeline(x.ctx, x.tx.Client(), x.actor.TenantID, x.snapshot.Now)
	// 管理时段不可用时不允许跳过最后管理人检查。
	if err != nil {
		return err
	}
	// 管理员并存不等于本人已经交出管理权。
	if err = x.firstLink(p, windows); err != nil || p.View.PreservesAdmin {
		return err
	}
	if err = coverage(windows, x.actor.TenantID, p.Input.ID, x.snapshot.Now); err != nil {
		return err
	}
	return x.reviewLink(p, windows)
}

// uniqueLogin 身份入口按全局用户名查找，不能允许跨企业登录名歧义。
func (x session) uniqueLogin(name string) error {
	exists, err := x.tx.User.Query().Where(user.Username(name)).Exist(x.ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrConflict
	}
	return nil
}

// permitted 校验当前状态及关联，不能借换绑重复绑定本人。
func permitted(c Change, r Row) bool {
	if r.Status == "DISABLED" {
		return c.Action == "ENABLE"
	}
	if r.Status != "NORMAL" {
		return false
	}
	switch c.Action {
	case "DISABLE":
		return true
	case "BIND":
		return r.BindingID == 0
	case "UNBIND":
		return r.BindingID > 0
	case "REBIND":
		return r.BindingID > 0 && r.PersonKey != c.PersonKey
	default:
		return false
	}
}

// impact 启用不会恢复原授权，启停均不改动人员关系。
func (p *pending) impact(r Row) {
	v := &p.View
	v.Username, v.Realname = r.Username, r.Realname
	v.PreviousPerson, v.NextPerson = r.PersonKey, p.Person.PersonKey
	v.NextName = p.Person.Name
	if v.Action == "ENABLE" || v.Action == "DISABLE" {
		v.NextPerson = r.PersonKey
	}
	if v.Action == "DISABLE" {
		v.Status = "DISABLED"
	}
	v.InvalidateSessions = true
	if v.Action != "ENABLE" {
		v.Assignments, v.Delegations = r.Assignments, r.Delegations
	}
}
