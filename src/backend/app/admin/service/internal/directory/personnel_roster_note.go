// 独立备注权限、原版本和明确字段掩码共同约束更新，命令与审计同生同灭。
package directory

import (
	"context"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// RosterNote 选择、写权限和查询依赖都在排他锁中重验。
func (s SelfAccess) RosterNote(ctx context.Context, in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	if in.GetTarget() == nil || !validKey(in.RequestId) {
		return nil, roles.ErrInvalid
	}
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
		return x.saveNote(in, line)
	})
}

// noteTarget 先判功能，旧行键不能探测范围外人员，历史、未来和汇总视图均禁止写入。
func (x *rosterSession) noteTarget(key string) (*rosterLine, error) {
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

// saveNote 相同请求可在当前权限下回读，旧快照不能发起新命令。
func (x *rosterSession) saveNote(in *api.PersonnelNoteRequest, line *rosterLine) (*api.PersonnelRosterItem, error) {
	id, err := per.RecordID(in.ExpectedVersion)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	// 本人、原内容和原目标须一致。
	req := x.noteRequest(in, fmt.Sprintf("PERSON:%d", line.person.ID))
	prior, err := x.prior(req)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		return line.output, nil
	}
	if err = x.current(true); err != nil {
		return nil, err
	}
	return x.applyNote(req, in, line, id)
}

// applyNote 由领域补丁判断明确清空、保留和非法占位值。
func (x *rosterSession) applyNote(req flow.Request, in *api.PersonnelNoteRequest, line *rosterLine, id int64) (*api.PersonnelRosterItem, error) {
	// 原查询只能用于取键，锁内重核人员版本与归并状态。
	if err := checkPersonnelLock(data.LockPERPerson(x.ctx, x.Tx, line.person)); err != nil {
		return nil, err
	}
	write := perstore.RosterNote{Tenant: x.access.q.Tenant, PersonID: line.person.ID, Version: id, Mask: in.UpdateMask, Now: x.Now, Writable: true,
		Patch: per.NotePatch{Value: in.Note, Clear: in.Clear, Confirm: in.Confirm}}
	row, err := write.Save(x.ctx, x.Tx, line.person)
	if err != nil {
		return nil, err
	}
	if err = x.recordNote(req, line, row); err != nil {
		return nil, err
	}
	return line.noteReply(row), nil
}

// noteReply 只能返回原名册授权允许的字段。
func (line *rosterLine) noteReply(row *ent.HcmPerPerson) *api.PersonnelRosterItem {
	out := line.output
	out.Version, out.Note = fmt.Sprint(row.Version), ""
	if row.Note != nil {
		out.Note = perstore.RosterField(*row.Note, line.view.mode("note"))
	}
	return out
}

// recordNote 留存人员版本和工作定位摘要，不复制备注原文或页面凭据。
func (x *rosterSession) recordNote(req flow.Request, line *rosterLine, row *ent.HcmPerPerson) error {
	after := fmt.Sprintf("%s:%d", req.ObjectKey, row.Version)
	cmd, err := x.record(req, after, "COMPLETED")
	if err != nil {
		return err
	}
	old := line.person
	receipt := noteReceipt{Result: after, Work: line.noteWork()}
	event, err := x.log(cmd, req.ObjectKey, workLog{Before: old.Version, After: row.Version, Receipt: receipt})
	if err != nil || row.Version == old.Version {
		return err
	}
	// 未改动不推进人员版本和企业事实水位。
	return x.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(x.Actor.BookID).SetCommandID(cmd.ID).SetEventID(event).
		SetObjectKind("PERSON").SetObjectID(row.ID).SetObjectVersion(row.Version).SetBeforeRef(fmt.Sprintf("%s:%d", req.ObjectKey, old.Version)).SetAfterRef(after).Exec(x.ctx)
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
