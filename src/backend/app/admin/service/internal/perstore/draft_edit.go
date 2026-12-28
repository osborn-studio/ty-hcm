// 人工入职草稿的暂存与作废：先做不依赖数据库的纯判定，再在调用方事务内按旧版本条件更新。
package perstore

import (
	"context"
	"encoding/json"
	"math"
	"time"

	// 按当前修订限制数据库写入条件。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/flow"
)

const (
	// draftFormKey 是建档表单在修订行上的标识；授权目录项 per.entry 不是表单键。
	draftFormKey = "entry"
	// draftFormVersion 是当前唯一可编辑的表单版本。
	draftFormVersion = "1"
	// draftState 是唯一可暂存或作废的审批状态。
	draftState = "DRAFT"
	// draftSave 暂存草稿，draftVoid 作废草稿；送审另有独立入口。
	draftSave = "SAVE"
	draftVoid = "VOID"
)

// DraftEdit 是一次已获授权的草稿编辑。调用方已核验授权，并在企业锁和授权事务内执行。
type DraftEdit struct {
	Actor    flow.Actor // 当前已核验的操作者，须与原经办人及原身份绑定相同。
	OwnerKey string     // 服务端记录的原经办自然人键。
	Action   string     // SAVE 或 VOID。
	Number   int32      // 页面持有的业务修订号。
	Version  int64      // 页面持有的旧版本。
	Payload  []byte     // 暂存表单或作废时由服务端重建的无资料回执。
	Now      time.Time  // 服务端时间，写入更新时间。
}

// Next 是暂存和作废共用的纯判定，不改动传入行；被拒时不返回可写版本。
func (e DraftEdit) Next(row *ent.HcmRevision) (flow.Revision, error) {
	if err := e.check(row); err != nil {
		return flow.Revision{}, err
	}
	owner, err := draftOwner(e, row)
	if err != nil {
		return flow.Revision{}, err
	}
	// 授权已由调用方核毕；修订号和旧版本交由固定流程逐项比对。
	r := flow.Revision{Number: row.RevisionNo, Version: row.Version, State: row.ApprovalState, Owner: owner}
	c := flow.Decision{Action: e.Action, Actor: e.Actor, Authorized: true, Number: e.Number, ExpectedVersion: e.Version}
	next, err := flow.Decide(r, c)
	// 固定流程拒绝时只返回原因，不带回原修订，避免调用方误写。
	if err != nil {
		return flow.Revision{}, err
	}
	return next, nil
}

// check 汇总不依赖数据库的拒绝条件：目标行、表单、状态、动作、服务时刻，以及暂存时的表单对象。
func (e DraftEdit) check(row *ent.HcmRevision) error {
	// 未落库或缺少修订、企业、账套标识的行没有可条件更新的目标。
	if !draftStored(row) {
		return flow.ErrInvalid
	}
	// 仅建档表单第一版的草稿可编辑，其他表单或版本不是本入口的输入。
	if row.FormKey != draftFormKey || row.FormVersion != draftFormVersion {
		return flow.ErrInvalid
	}
	// 非草稿状态不能经本入口改动；动作只开放暂存和作废。
	if row.ApprovalState != draftState || (e.Action != draftSave && e.Action != draftVoid) {
		return flow.ErrState
	}
	// 零值时刻不能写入更新时间；暂存只接受非空 JSON 对象，作废不看载荷。
	if e.Now.IsZero() || (e.Action == draftSave && !draftObject(e.Payload)) {
		return flow.ErrInvalid
	}
	return nil
}

// draftOwner 用行内成员、身份和服务端原始自然人键还原原经办人，交由固定流程与操作者整体比对。
func draftOwner(e DraftEdit, row *ent.HcmRevision) (flow.Actor, error) {
	// 行内成员号须能无损还原为流程身份；越界值截断后可能恰好与操作者同值，先按禁止处理。
	if row.OwnerMemberID < 1 || row.OwnerMemberID > math.MaxUint32 {
		return flow.Actor{}, flow.ErrForbidden
	}
	return flow.Actor{MemberID: uint32(row.OwnerMemberID), BindingID: row.OwnerBindingID, PersonKey: e.OwnerKey}, nil
}

// draftStored 判断是否为已落库且带有企业、账套和原单标识的修订行。
func draftStored(row *ent.HcmRevision) bool {
	return row != nil && row.ID > 0 && row.TenantID > 0 && row.BookID > 0 && row.CaseID > 0
}

// draftObject 判断载荷是否为至少含一个成员的 JSON 对象；字段内容与权限由调用方先行核定。
func draftObject(payload []byte) bool {
	var object map[string]json.RawMessage
	// 空值、数组、标量、空对象、null 及非法 JSON 均不能作为表单暂存。
	return json.Unmarshal(payload, &object) == nil && len(object) > 0
}

// Save 先纯判定，再在调用方事务内按租户、账套、修订、旧版本、状态、表单和原人条件更新。不开事务，不改其他字段。
func (e DraftEdit) Save(ctx context.Context, db *ent.Client, row *ent.HcmRevision) (*ent.HcmRevision, error) {
	next, err := e.Next(row)
	if err != nil {
		return nil, err
	}
	// 写入时暂存稿和服务端的作废回执都必须是完整对象。
	if db == nil || !draftObject(e.Payload) {
		return nil, flow.ErrInvalid
	}
	// 发单后只能带原因整单取消，不能让旧草稿作废留下未关闭的在办。
	if e.Action == draftVoid {
		if err := checkUnissuedDraft(ctx, db, row); err != nil {
			return nil, err
		}
	}
	saved, err := e.draftUpdate(db, row, next).Save(ctx)
	// 条件不成立说明行已被其他窗口推进或关闭，按版本冲突处理。
	if ent.IsNotFound(err) {
		return nil, flow.ErrConflict
	}
	return saved, err
}

// checkUnissuedDraft 在原单锁内按原单查办理登记，当前修订和经办人不变也算已发。
func checkUnissuedDraft(ctx context.Context, db *ent.Client, row *ent.HcmRevision) error {
	if row.RevisionNo != 1 || row.PreviousID != nil || row.SubmittedAt != nil || row.AcceptNo != nil {
		return flow.ErrConflict
	}
	issued, err := db.HcmPerDocket.Query().Where(hcmperdocket.TenantID(row.TenantID),
		hcmperdocket.BookID(row.BookID), hcmperdocket.CaseID(row.CaseID)).Exist(ctx)
	if err != nil {
		return err
	}
	if issued {
		return flow.ErrConflict
	}
	// 缺少办理登记也不可删除已有本人账号入口的原单，包括失效的旧代。
	opened, err := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.TenantID(row.TenantID), hcmperentryaccess.CaseID(row.CaseID)).Exist(ctx)
	if opened {
		return flow.ErrConflict
	}
	return err
}

// draftUpdate 只组装备好条件的更新：写新版本、状态和服务时刻；作废同步替换为无个人资料的回执。
func (e DraftEdit) draftUpdate(db *ent.Client, row *ent.HcmRevision, next flow.Revision) *ent.HcmRevisionUpdateOne {
	u := db.HcmRevision.UpdateOneID(row.ID).Where(draftConditions(row)...).
		SetVersion(next.Version).SetApprovalState(next.State).SetUpdatedAt(e.Now)
	// 模块语言版本仍是 go1.25，手写文件不能直接点名载荷类型，故借行内字段的类型复制字节；
	// 零容量保证不共用请求方的底层数组。
	return u.SetPayload(append(row.Payload[:0:0], e.Payload...))
}

// draftConditions 是条件更新的全部前提，任一不符即不得覆盖原稿。
func draftConditions(row *ent.HcmRevision) []predicate.HcmRevision {
	return []predicate.HcmRevision{
		hcmrevision.ID(row.ID), hcmrevision.TenantID(row.TenantID), hcmrevision.BookID(row.BookID),
		hcmrevision.CaseID(row.CaseID), hcmrevision.RevisionNo(row.RevisionNo),
		hcmrevision.FormKey(row.FormKey), hcmrevision.FormVersion(row.FormVersion),
		hcmrevision.Version(row.Version), hcmrevision.ApprovalState(row.ApprovalState),
		hcmrevision.OwnerMemberID(row.OwnerMemberID), hcmrevision.OwnerBindingID(row.OwnerBindingID),
	}
}
