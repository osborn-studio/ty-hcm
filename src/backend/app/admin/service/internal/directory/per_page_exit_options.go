// 离职准备只随本人有权办理的具体工作交付，变动和锁定期按服务端业务日判断。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"slices"
	"strings"
	"time"
)

// exitOptions 限定已通过办理动作核权的当日工作。
func (d pageDetail) exitOptions() error {
	if !slices.Contains(d.item.Actions, "exit") || d.job == nil {
		return nil
	}
	if err := d.loadProfileTeam(d.self); err != nil {
		return err
	}
	// 从当前工作取得已生效的变动及双签锁期。
	aliases, err := d.approvalAliases()
	if err != nil {
		return err
	}
	return d.exitPeriod(aliases)
}

// exitPeriod 在当次有效授权下加载原工作完整期间。
func (d pageDetail) exitPeriod(aliases map[string]string) error {
	j := d.job
	p := &perstore.ExecutionPeriods{Business: "EXIT", Companies: []string{j.EmployerKey}, From: j.ValidFrom, Until: j.ValidUntil, Aliases: aliases}
	r := perstore.ExecutionRecord{Docket: &ent.HcmPerDocket{TenantID: j.TenantID, BookID: d.Actor.BookID}, At: d.Now}
	if err := r.Periods(d.ctx, d.Tx, p); err != nil {
		return err
	}
	// 最近变动和允许补办日期分别返回，锁定期不会伪装成变动。
	basis, err := perstore.ExitPageDates(d.ctx, d.Tx, j, p)
	if err != nil {
		return err
	}
	d.item.ExitOptions, err = d.exitDates(basis)
	return err
}

// exitDates 最后可见的锁定日按半开期间换算。
func (d pageDetail) exitDates(b per.ExitDateBasis) (*api.ExitOptions, error) {
	o := &api.ExitOptions{BusinessDay: d.basis.Today, Owners: d.exitOwners()}
	if err := exitLockDates(o, b); err != nil {
		return nil, err
	}
	// 最后变动不能被锁定期间替代。
	b.Locked = nil
	o.LatestChange, _ = b.Check(b.First)
	if o.LatestChange == "" {
		return nil, ErrConflict
	}
	return o, nil
}

// exitLockDates 无止日锁期与有限锁期分别提示。
func exitLockDates(o *api.ExitOptions, b per.ExitDateBasis) error {
	for _, p := range b.Locked {
		if p.Until == "" {
			o.PermanentlyLocked = true
			break
		}
		end, err := time.Parse(time.DateOnly, p.Until)
		if err != nil {
			return err
		}
		// 锁的止日是首个可用日，页面文案需要最后一个锁定日。
		day := end.AddDate(0, 0, -1).Format(time.DateOnly)
		if day > o.GetLockedThrough() {
			o.LockedThrough = &day
		}
	}
	return nil
}

// exitOwners 与初次建稿使用同一账套同一有效成员集。
func (d pageDetail) exitOwners() []*api.ExitOwner {
	t := approvalTicket{ticket: &ticket{workSession: d.workSession}}
	var rows []*api.ExitOwner
	for _, m := range d.team.Members {
		if m.Name != "" && t.handoverMember(m.Person) > 0 {
			rows = append(rows, &api.ExitOwner{Owner: m.Person, Name: m.Name})
		}
	}
	slices.SortFunc(rows, func(a, b *api.ExitOwner) int { return strings.Compare(a.Owner, b.Owner) })
	return rows
}
