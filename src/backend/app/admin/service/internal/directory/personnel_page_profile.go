// 修改资料按受影响的全部工作复核，不能在两个门店之间拼接授权。
package directory

import (
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"

	"go-wind-admin/app/admin/service/internal/roles"
)

// profileActions 只为有对应权限来源的人装载资料办理团队。
func (d pageDetail) profileActions() error {
	if d.span.From != d.basis.Today || d.row.Work.Root == d.row.Request.Actor {
		return nil
	}
	for _, action := range []string{"phone_edit", "identity_edit", "card_edit", "resolve"} {
		if len(d.filePermits(action)) > 0 {
			return d.loadProfileActions()
		}
	}
	return nil
}

// loadProfileActions 只使用本事务的真实绑定和当前在职范围。
func (d pageDetail) loadProfileActions() error {
	if err := d.loadProfileTeam(d.self); err != nil {
		return err
	}
	p := &ProfileSession{x: d.workSession}
	id := d.job.PersonID
	if owner := d.basis.phoneOwners[dailyIdentity(d.row.Work)]; owner.person > 0 {
		id = owner.person
	}
	// 归并到本人时仍须回避，不能以原工作另开申请。
	person, err := p.Person(id)
	if err != nil {
		return err
	}
	if person.PersonKey == d.me.Person {
		return nil
	}
	return d.personActions(p, person)
}

// personActions 只给至少有一项办理权的调用者返回人员编号。
func (d pageDetail) personActions(p *ProfileSession, person *ent.HcmPerPerson) error {
	id, subject := person.ID, person.PersonKey
	var err error
	before := len(d.item.Actions)
	if d.isCurrent() {
		err = d.editActions(p, id, subject)
	}
	if err == nil && len(d.filePermits("resolve")) > 0 {
		err = d.recordActions(person)
	}
	if len(d.item.Actions) > before {
		d.item.PersonId = fmt.Sprint(id)
	}
	return err
}

// editActions 在办资料冲突和在途入职按原命令控制。
func (d pageDetail) editActions(p *ProfileSession, id int64, subject string) error {
	if err := p.ProfileInFlight(id, subject); err != nil {
		if errors.Is(err, ErrConflict) {
			return nil
		}
		return err
	}
	sent, err := p.EntrySubmitted(id, subject)
	if err != nil || sent {
		return err
	}
	// 共用资料要覆盖所有在职工作，并同时核对同人别名。
	works, err := p.Works(id, p.Now())
	if err != nil || len(works) == 0 {
		return err
	}
	aliases, err := p.Aliases()
	if err != nil {
		return err
	}
	return d.editGrants(p, profileReadScope5{subject, works, aliases})
}

// profileReadScope5 同一人员当前全部工作和回避依据。
type profileReadScope5 struct {
	subject string            // 本人
	works   []ProfileWork     // 受影响工作
	aliases map[string]string // 归并前后关联
}

// editGrants 逐动作复用实际办理授权和全部工作覆盖判定。
func (d pageDetail) editGrants(p *ProfileSession, scope profileReadScope5) error {
	for _, action := range []string{"changePhone", "requestName", "requestIdentity", "requestCard"} {
		fields := editPageFields(action)
		grants, err := p.Grants(action, scope.subject, scope.works, fields)
		if err != nil && !errors.Is(err, roles.ErrForbidden) {
			return err
		}
		for _, g := range grants {
			if g.Covers(action, profileWorkIDList(scope.works)) && g.Independent(scope.aliases, []string{scope.subject}) {
				d.item.Actions = append(d.item.Actions, action)
				break
			}
		}
	}
	return nil
}

// editPageFields 原件使用目的和提交接口一致。
func editPageFields(action string) map[string]string {
	switch action {
	case "changePhone":
		return map[string]string{"phone": "read"}
	case "requestName":
		return profileReadFields("NAME")
	case "requestIdentity":
		return profileReadFields("ID")
	}
	return map[string]string{"bank.name": "write", "bank.number": "write", "bank.holder": "write", "bank.photo": "write"}
}
