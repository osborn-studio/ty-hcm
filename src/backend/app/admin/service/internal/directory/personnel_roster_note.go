// 独立备注权限、原版本和明确字段掩码共同约束更新，命令与审计同生同灭。
package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// RosterNote 选择、写权限和查询依赖都在排他锁中重验。
func (s SelfAccess) RosterNote(ctx context.Context, in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	if in.GetDaily() != nil {
		return s.saveDailyNote(ctx, in)
	}
	if in.GetTarget() == nil || !validKey(in.RequestId) {
		return nil, roles.ErrInvalid
	}
	return s.saveRosterNote(ctx, in)
}

// saveRosterNote 旧名册仍按原查询、行键及版本重验。
func (s SelfAccess) saveRosterNote(ctx context.Context, in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	return rosterTransaction(ctx, s, personnelCommand, func(x *rosterSession) (*api.PersonnelRosterItem, error) {
		if err := x.load(s, in.Target.Query); err != nil {
			return nil, err
		}
		// 行键不代替门店写权限。
		line, err := x.noteTarget(in.Target.Key)
		if errors.Is(err, roles.ErrNotFound) && x.rows[in.Target.Key] == nil {
			return x.replayNote(in)
		}
		if err != nil {
			return nil, err
		}
		edition, e := x.appendWorkNote(in, line.employment, s.WorkNoteSeal(x.noteRepo()))
		if e != nil {
			return nil, e
		}
		return x.noteReply(line, edition)
	})
}

// noteTarget 先判功能，旧行键不能探测范围外人员，历史、未来和汇总视图均禁止写入。
func (x *rosterSession) noteTarget(key string) (*rosterLine, error) {
	line, err := x.authorizedNote(key)
	if err != nil {
		return nil, err
	}
	if x.query.Day == "" || x.query.Day != x.access.q.Date {
		return nil, roles.ErrForbidden
	}
	// 工作版独立于人员版本，但写入期间仍需锁定同一保留人及其归并关系。
	return line, checkPersonnelLock(data.LockPERPerson(x.ctx, x.Tx, line.person))
}

// authorizedNote 无论新写还是已受理命令回读，都须有当前主职、主核算和独立权限。
func (x *rosterSession) authorizedNote(key string) (*rosterLine, error) {
	if !slices.ContainsFunc(x.permits, func(p rosterPermit) bool { return p.Action == "note" }) {
		return nil, roles.ErrForbidden
	}
	line, err := x.target(key)
	if err != nil {
		return nil, err
	}
	if !x.writable(line) {
		return nil, roles.ErrNotFound
	}
	if !line.primary || line.person == nil || line.currentOrg == 0 || rosterState(x.query.View) != "ACTIVE" {
		return nil, roles.ErrForbidden
	}
	// 备注由上方独立写授权核准，实际观察日与当前主核算仍需复查。
	if x.query.Day == "" || x.query.Day > x.access.q.Date {
		return nil, roles.ErrForbidden
	}
	return line, x.noteBook(line.currentOrg)
}

// writable 普通查看不许可自办。原雇佣与登录者在装配名册时已分别还原到保留人。
func (x *rosterSession) writable(line *rosterLine) bool {
	if line.person == nil || line.person.PersonKey == "" || line.person.PersonKey == x.access.q.Actor {
		return false
	}
	// 独立动作须覆盖相同门店、工资组和观察日。
	for _, p := range x.permits {
		if p.Action == "note" && p.Company != "" && p.Company == line.company && p.matches(line.item.Store, line.group) && p.Period.From <= line.day && line.day < p.Period.Until {
			return true
		}
	}
	return false
}

// activeStore 使用实际雇佣和主职段的未裁剪期间。旧段、兼岗、支援均不产生当前主店资格。
func (f rosterFact) activeStore(day string, job orgfacts.Period) uint32 {
	if f.assignment.Kind != "PRIMARY" {
		return 0
	}
	for _, period := range []orgfacts.Period{job, f.assignment.Period} {
		if period.From == "" || period.From > day || period.Until != "" && period.Until <= day {
			return 0
		}
	}
	return f.org
}

// noteBook 原观察日与今日可能分属不同账套，必须用今天的组织树再次核定主核算。
func (x *rosterSession) noteBook(store uint32) error {
	day := x.access.q.Date
	span, err := per.BusinessPeriod(day, day)
	if err != nil {
		return err
	}
	// 复查当前这一天门店对应的完整账套范围。
	links, err := x.visibleBooks(orgfacts.Assignment{TenantID: x.Actor.TenantID, OrgID: store, Period: span})
	if err != nil {
		return err
	}
	// 集团汇总可见不能替代主核算账套的写入资格。
	for _, l := range links {
		if !l.GroupOnly && l.BookID == x.Actor.BookID && l.Period == span {
			return nil
		}
	}
	return roles.ErrForbidden
}
