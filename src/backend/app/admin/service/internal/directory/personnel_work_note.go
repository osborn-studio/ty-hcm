// 备注切换点复用原名册授权和受理事务。旧备注归属核实前不注册新版写路由。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NoteSeal 由资料保护服务在同一事务中按本命令及工作版密封正文，返回密文引用。
type NoteSeal func(context.Context, *ent.Tx, int64, perstore.WorkNoteVersion) (int64, error)

// WorkNoteSeal 只从原会话确定企业和选账，由 0019 的实际登记簿按本次工作版密封。
func (s SelfAccess) WorkNoteSeal(store data.SecretRepo) NoteSeal {
	store.Session = s.personnelActor()
	return data.WorkNotes{Store: store}.Seal
}

// WorkNote 在当前主岗重验读取、备注写权及主核算账套，回执仅返回新增版本。
func (s SelfAccess) WorkNote(ctx context.Context, in *api.PersonnelNoteRequest, seal NoteSeal) (*api.PersonnelRosterItem, error) {
	if in.GetTarget().GetQuery() == nil || !validKey(in.RequestId) {
		return nil, roles.ErrInvalid
	}
	return rosterTransaction(ctx, s, personnelCommand, func(x *rosterSession) (*api.PersonnelRosterItem, error) {
		if e := x.load(s, in.Target.Query); e != nil {
			return nil, e
		}
		// 重新定位本人可办理的工作，避免借其他公司的行键追加备注。
		line, e := x.noteTarget(in.Target.Key)
		if e != nil {
			return nil, e
		}
		edition, e := x.appendWorkNote(in, line.employment, seal)
		if e != nil {
			return nil, e
		}
		return &api.PersonnelRosterItem{Key: line.output.Key, Version: fmt.Sprint(edition)}, nil
	})
}

// appendWorkNote 独立于人员版和其他公司，旧请求需重新核权后方可回读原版。
func (x *rosterSession) appendWorkNote(in *api.PersonnelNoteRequest, job int64, seal NoteSeal) (int64, error) {
	if job < 1 || x.command == nil || x.binding < 1 || x.query.Day != x.access.q.Date {
		return 0, roles.ErrForbidden
	}
	req := x.request("PER_NOTE", in.RequestId, fmt.Sprintf("EMPLOYMENT:%d", job), in)
	req.ActionCode, req.ActorKey = "PER_NOTE", x.personnelActor(x.binding)
	// 已受理请求只回读原工作版，不能按最新版本再追加。
	prior, e := x.prior(req)
	if e != nil {
		return 0, e
	}
	if prior != nil {
		return x.priorNoteEdition(prior.ID, job)
	}
	// 新请求追加工作版之前再核对当前权限和版本。
	if e = x.current(true); e != nil {
		return 0, e
	}
	v, e := x.nextWorkNote(in, job)
	if e != nil {
		return 0, e
	}
	return x.persistWorkNote(req, v, seal)
}

// priorNoteEdition 只回读原工作同一实名绑定下的版号，不查正文。
func (x *rosterSession) priorNoteEdition(command, job int64) (int64, error) {
	v, e := x.Tx.HcmPerNote.Query().Where(n.TenantID(x.access.q.Tenant), n.CommandID(command), n.EmploymentID(job), n.BindingID(x.binding)).Only(x.ctx)
	if e != nil {
		return 0, e
	}
	return v.Edition, nil
}

// nextWorkNote 取本工作最后一版核掩码、前版和明确清空，不读取历史正文。
func (x *rosterSession) nextWorkNote(in *api.PersonnelNoteRequest, job int64) (perstore.WorkNoteVersion, error) {
	q := perstore.WorkNoteChange{Employment: job, Mask: in.UpdateMask, Patch: per.NotePatch{Value: in.Note, Clear: in.Clear, Confirm: in.Confirm}}
	// 首版之前旧名册以 "0" 表示无前版。已有版本时仍由 Next 比对并拒绝。
	if in.ExpectedVersion != "" && in.ExpectedVersion != "0" {
		id, e := per.RecordID(in.ExpectedVersion)
		if e != nil {
			return perstore.WorkNoteVersion{}, roles.ErrInvalid
		}
		q.Previous = &id
	}
	state := perstore.WorkNoteState{Employment: job, Day: x.query.Day, Today: x.access.q.Date, Active: true, Writable: true}
	// 版本链按工作隔离，不读取同一人在别家公司的备注。
	last, e := x.Tx.HcmPerNote.Query().Where(n.TenantID(x.access.q.Tenant), n.EmploymentID(job)).Order(ent.Desc(n.FieldEdition)).First(x.ctx)
	if e == nil {
		state.Edition = last.Edition
	} else if !ent.IsNotFound(e) {
		return perstore.WorkNoteVersion{}, e
	}
	return q.Next(state)
}

// persistWorkNote 命令、密文、备注、事件及事实水位全部在同一事务提交。
func (x *rosterSession) persistWorkNote(req flow.Request, v perstore.WorkNoteVersion, seal NoteSeal) (int64, error) {
	ref := fmt.Sprintf("%s:%d", req.ObjectKey, v.Edition)
	c, e := x.record(req, ref, "COMPLETED")
	if e != nil {
		return 0, e
	}
	id, e := x.sealWorkNote(c, v, seal)
	if e != nil {
		return 0, e
	}
	// 清空与正文使用同一版本链，只有正文包含密文引用。
	e = x.Tx.HcmPerNote.Create().SetCreatedAt(x.Now).SetTenantID(c.TenantID).SetCommandID(c.ID).SetMemberID(int64(x.Actor.MembershipID)).
		SetBindingID(x.binding).SetActorKey(x.access.q.Actor).SetEmploymentID(v.Employment).SetEdition(v.Edition).SetNillableSecretID(id).SetCleared(v.Cleared).Exec(x.ctx)
	if e != nil {
		return 0, e
	}
	return v.Edition, x.recordNoteChange(c, v, ref)
}

// recordNoteChange 水位与原命令事件同时登记，整体事务失败时一并撤回。
func (x *rosterSession) recordNoteChange(c *ent.HcmCommand, v perstore.WorkNoteVersion, ref string) error {
	event, e := x.log(c, c.ObjectKey, workLog{Before: v.Edition - 1, After: v.Edition, Receipt: ref})
	if e != nil {
		return e
	}
	return x.Tx.HcmPerChange.Create().SetTenantID(c.TenantID).SetBookID(x.Actor.BookID).SetCommandID(c.ID).SetEventID(event).
		SetObjectKind("NOTE").SetObjectID(v.Employment).SetObjectVersion(v.Edition).SetAfterRef(ref).Exec(x.ctx)
}

// sealWorkNote 清空不写正文，缺少受控来源、失效或串命令的密文全部拒绝。
func (x *rosterSession) sealWorkNote(c *ent.HcmCommand, v perstore.WorkNoteVersion, seal NoteSeal) (*int64, error) {
	if v.Cleared {
		return nil, nil
	}
	if seal == nil {
		return nil, roles.ErrForbidden
	}
	id, e := seal(x.ctx, x.Tx, c.ID, v)
	if e != nil {
		return nil, e
	}
	// 不信任单独返回的密文编号，复核企业、命令及清除状态。
	ok, e := x.Tx.HcmPerSecret.Query().Where(secret.TenantID(c.TenantID), secret.ID(id), secret.CommandID(c.ID), secret.Item("NOTE"),
		secret.EraseState("OPEN"), secret.EraseEpoch(0), secret.PurgedAtIsNil(), secret.CipherNotNil(), secret.CaseIDIsNil(), secret.PersonIDNotNil()).Exist(x.ctx)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, roles.ErrConflict
	}
	return &id, nil
}
