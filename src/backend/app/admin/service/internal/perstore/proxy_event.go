// 代录办理复用当前锁内命令、参与记录与受控证据，历史证据不可改写。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// ProxyEvent 在调用方锁内核完本人准入或经办授权之后写入，身份和命令不取自表单。
type ProxyEvent struct {
	Command  *ent.HcmCommand  // 同事务的受理记录
	Actor    flow.Actor       // 当前获权绑定
	Action   per.ProxyAction  // 针对本版的实际动作
	Reason   string           // 初次代录原因
	Reported map[string]int64 // 本人报错时锁内读取的版本
}

// Append 每次在已锁原单上追加一份完整受控证据，改变版本防止另一页覆盖结论。
func (q ProxyEvent) Append(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	if err := q.authorizedProxy(ctx, tx, d); err != nil {
		return err
	}
	// 先读上次决定，不能由请求跳过尚未解决的异议。
	prev, err := lastProxy(ctx, tx, d)
	if err != nil {
		return err
	}
	q.Action.Actor, q.Action.Stage = q.Actor.PersonKey, d.Stage
	// matches 已核当前成员与绑定。到岗接手仅转交核实责任。
	if q.Action.Kind == "UPHOLD" || q.Action.Kind == "REOPEN" {
		q.Action.Handler = q.Actor.PersonKey
	}
	next, err := q.next(d, prev)
	if err != nil {
		return err
	}
	return q.persist(ctx, tx, d, proxyBasis{Record: next, Edition: prev.Edition + 1, Form: digest(d.Form), Kind: q.Action.Kind, Checked: q.Action.Checked, Reported: q.Reported})
}

// authorizedProxy 先核本代填写引用和指派，再校验实际办理账号。
func (q ProxyEvent) authorizedProxy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	if tx == nil {
		return flow.ErrInvalid
	}
	allowed, err := proxyWriter(ctx, tx, d)
	if err != nil {
		return err
	}
	if !allowed || !q.matches(d) {
		return flow.ErrInvalid
	}
	// 本人确认与经办代录都必须由仍在用的本人绑定签字。
	ok, err := tx.HcmPersonBinding.Query().Where(b.ID(q.Actor.BindingID), b.PersonKey(q.Actor.PersonKey), b.EndedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return flow.ErrForbidden
	}
	return nil
}

// matches 当前经办才能代录、改动和核实。本人反馈与当面核对人独立核对。
func (q ProxyEvent) matches(d *ent.HcmPerDocket) bool {
	k, a := q.Command, q.Actor
	if k == nil || k.ID <= 0 || k.TenantID != d.TenantID || k.BookID == nil || *k.BookID != d.BookID || a.MemberID == 0 || a.BindingID <= 0 ||
		k.ObjectKey != fmt.Sprintf("case:%d", d.CaseID) || k.ActionCode != "PER_PROXY_"+q.Action.Kind || k.Outcome != "COMPLETED" || k.ResultRef != fmt.Sprint(d.RevisionID) {
		return false
	}
	switch q.Action.Kind {
	case "START", "EDIT", "UPHOLD", "REOPEN":
		return int64(a.MemberID) == d.OwnerMember && a.BindingID == d.OwnerBindingID
	case "CONFIRM", "DISPUTE":
		return a.PersonKey == d.SubjectKey
	case "WITNESS":
		return a.PersonKey != d.SubjectKey
	}
	return false
}

// next 只有首次记录能给出代录身份和原因。换表单后必须重新作出修改决定。
func (q ProxyEvent) next(d *ent.HcmPerDocket, v proxyBasis) (per.ProxyRecord, error) {
	if q.Action.Kind != "START" {
		if v.Edition == 0 || (v.Form != digest(d.Form)) != (q.Action.Kind == "EDIT") {
			return per.ProxyRecord{}, flow.ErrConflict
		}
		return v.Record.Decide(q.Action)
	}
	p := per.ProxyRecord{Subject: d.SubjectKey, Clerk: q.Actor.PersonKey, Recorded: q.Command.CreatedAt, Reason: q.Reason, ReasonRef: q.Action.ReasonRef,
		OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch, Edition: 1, Response: "UNCONFIRMED"}
	if v.Edition != 0 || d.Stage != "VERIFY" && d.Stage != "RETURNED" || !p.CanSubmit() {
		return per.ProxyRecord{}, flow.ErrConflict
	}
	return p, nil
}

// persist 批准前把参与人纳入原单回避链。写入失败由外层回滚命令和原单。
func (q ProxyEvent) persist(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, v proxyBasis) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	a, k := q.Actor, q.Command
	if v.Kind == "START" || v.Kind == "EDIT" {
		i := DocketParticipant{Docket: d, CommandID: k.ID, Actor: a, Role: "PROXY"}
		if err = i.Add(ctx, tx); err != nil {
			return err
		}
	}
	// 主体、经办和命令分列存储，原说明只使用受控引用。
	proof := tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetMemberID(int64(a.MemberID)).
		SetBindingID(a.BindingID).SetActorKey(a.PersonKey).SetCommandID(k.ID).SetEventKey("ENTRY_PROXY").SetEdition(v.Edition).SetBasis(raw).SetDigest(digest(raw))
	if q.Action.ReasonRef > 0 {
		proof.SetReasonRef(q.Action.ReasonRef)
	}
	if err = proof.Exec(ctx); err != nil {
		return docketError(err)
	}
	return docketError(tx.HcmPerDocket.UpdateOne(d).Where(r.Version(d.Version), r.RevisionID(d.RevisionID), r.OwnerEpoch(d.OwnerEpoch), r.FillEpoch(d.FillEpoch)).AddVersion(1).SetUpdatedAt(k.CreatedAt).Exec(ctx))
}
