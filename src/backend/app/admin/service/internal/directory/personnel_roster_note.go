// 独立备注权限、原版本和明确字段掩码共同约束更新，命令与审计同生同灭。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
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
		line := x.rows[in.Target.Key]
		if line == nil || !line.primary || line.person == nil || !x.writable(line) {
			return nil, roles.ErrForbidden
		}
		return x.saveNote(in, line)
	})
}

// writable 独立动作须覆盖相同门店、工资组和观察日。
func (x *rosterSession) writable(line *rosterLine) bool {
	for _, p := range x.permits {
		if p.Action == "note" && p.matches(line.item.Store, line.group) && p.Period.From <= line.day && line.day < p.Period.Until {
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
	req := x.request("PER_NOTE", in.RequestId, fmt.Sprintf("PERSON:%d", line.person.ID), in)
	req.ActionCode, req.ActorKey = "PER_NOTE", x.personnelActor(x.binding)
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
	if err = x.recordNote(req, line.person, row); err != nil {
		return nil, err
	}
	return line.noteReply(row), nil
}

// noteReply 只能返回原名册授权允许的字段。
func (line *rosterLine) noteReply(row *ent.HcmPerPerson) *api.PersonnelRosterItem {
	out := line.output
	out.Version, out.Note = fmt.Sprint(row.Version), ""
	if row.Note != nil {
		out.Note = perstore.RosterField(*row.Note, line.permit.mode("note"))
	}
	return out
}

// recordNote 只留版本引用，不复制备注原文至受理结果和平台日志。
func (x *rosterSession) recordNote(req flow.Request, old, row *ent.HcmPerPerson) error {
	after := fmt.Sprintf("%s:%d", req.ObjectKey, row.Version)
	cmd, err := x.record(req, after, "COMPLETED")
	if err != nil {
		return err
	}
	event, err := x.log(cmd, req.ObjectKey, workLog{Before: old.Version, After: row.Version, Receipt: after})
	if err != nil || row.Version == old.Version {
		return err
	}
	// 未改动不推进人员版本和企业事实水位。
	return x.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(x.Actor.BookID).SetCommandID(cmd.ID).SetEventID(event).
		SetObjectKind("PERSON").SetObjectID(row.ID).SetObjectVersion(row.Version).SetBeforeRef(fmt.Sprintf("%s:%d", req.ObjectKey, old.Version)).SetAfterRef(after).Exec(x.ctx)
}
