// 共用值有误的本人意见和经办核实按原单逐版追加，不保存说明原文。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SharedObjection 待核实项绑定到报错时的共用值，换版后须重新确认。
type SharedObjection struct {
	State     string               // CHECK 等经办核实，ACCEPT 等本人重认
	Fields    []string             // 报错项
	Versions  map[string]FormValue // 受控引用和版次
	ReasonRef int64                // 本人说明引用
	Edition   int64                // 本修订异议序号
}

// SharedResolution 由代录核实入口在同一持锁事务完成鉴权、命令和说明密封。
type SharedResolution struct {
	Command   int64      // 本次受理
	ReasonRef int64      // 本次密封说明
	Actor     flow.Actor // 实际办理人
}

// SharedDispute 在当前修订内取最新结论。各争议项都已更正时仍由本人重认。
func SharedDispute(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (SharedObjection, error) {
	var v SharedObjection
	row, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(doc.TenantID), ev.BookID(doc.BookID), ev.RevisionID(doc.RevisionID),
		ev.EventKey("ENTRY_SHARED")).Order(ent.Desc(ev.FieldEdition)).First(ctx)
	if ent.IsNotFound(err) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	return decodeObjection(row, doc)
}

// decodeObjection 先核实证据版本和摘要，再比较经办对争议项的处理。
func decodeObjection(row *ent.HcmPerEvidence, doc *ent.HcmPerDocket) (SharedObjection, error) {
	var v SharedObjection
	var err error
	if err = json.Unmarshal(row.Basis, &v); err != nil {
		return v, roles.ErrConflict
	}
	raw, _ := json.Marshal(v)
	if row.Digest != sumText(raw) || v.Edition != row.Edition || len(v.Fields) == 0 {
		return v, roles.ErrConflict
	}
	// 未换版项目不能因其他更正而解除异议。
	if v.State == "CHECK" {
		f, err := decodeForm(doc)
		if err != nil {
			return v, err
		}
		if v.corrected(f.Content) {
			v.State = "ACCEPT"
		}
	}
	return v, nil
}

// corrected 只接受全部争议项已换为另一份在用现值。
func (v SharedObjection) corrected(c FormContent) bool {
	for _, key := range v.Fields {
		old, next := v.Versions[key], c.Fields[key]
		if next.Source != "SHARED" || next.Edition <= old.Edition || next.Ref == old.Ref {
			return false
		}
	}
	return true
}

// sharedAnswer 本人只可针对本步只读项目报错，确认必须随声明核对各项版次。
func (e SelfEntry) sharedAnswer(ctx context.Context, w SelfAnswerWrite, ref int64) error {
	if w.Action != "DISPUTE" || !e.Form.Writable || len(w.Checked) == 0 {
		return roles.ErrConflict
	}
	prev, err := SharedDispute(ctx, w.TX, e.Row)
	if err != nil {
		return err
	}
	if prev.State == "CHECK" {
		return roles.ErrConflict
	}
	// 不能把可直接修改的字段夹带进只读值的重认任务。
	v := SharedObjection{Edition: prev.Edition + 1, State: "CHECK", Fields: w.Checked, ReasonRef: ref, Versions: map[string]FormValue{}}
	for _, key := range w.Checked {
		if !e.Form.Content.SharedConfirmation(key) {
			return roles.ErrInvalid
		}
		v.Versions[key] = e.Form.Content.Fields[key]
	}
	a := flow.Actor{MemberID: uint32(e.Access.MemberID), BindingID: e.binding(), PersonKey: e.Row.SubjectKey}
	return v.append(ctx, w.TX, e.Row, SharedResolution{Command: w.Command, ReasonRef: ref, Actor: a})
}

// ResolveSharedDispute 仅当前经办可在核实无误后交本人重认，确有误则等在用资料更正。
func ResolveSharedDispute(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, q SharedResolution) error {
	if doc.FillMode != "SELF" || doc.OwnerMember != int64(q.Actor.MemberID) || doc.OwnerBindingID != q.Actor.BindingID || q.Actor.PersonKey == doc.SubjectKey {
		return roles.ErrForbidden
	}
	v, err := SharedDispute(ctx, tx, doc)
	if err != nil {
		return err
	}
	if v.State != "CHECK" {
		return roles.ErrConflict
	}
	v.State, v.Edition = "ACCEPT", v.Edition+1
	return v.append(ctx, tx, doc, q)
}

// append 报错和核实都要升版，原页面不能覆盖决定。
func (v SharedObjection) append(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, q SharedResolution) error {
	cmd, err := tx.HcmCommand.Get(ctx, q.Command)
	if err != nil {
		return err
	}
	if !v.matches(doc, cmd) || q.ReasonRef <= 0 {
		return roles.ErrConflict
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// 说明与经办分列存储，依据只含引用和版本。
	a := q.Actor
	err = tx.HcmPerEvidence.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetRevisionID(doc.RevisionID).
		SetCommandID(cmd.ID).SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).
		SetEventKey("ENTRY_SHARED").SetEdition(v.Edition).SetReasonRef(q.ReasonRef).SetBasis(raw).SetDigest(sumText(raw)).Exec(ctx)
	if err != nil {
		return err
	}
	return tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(doc.RevisionID), d.FillEpoch(doc.FillEpoch),
		d.OwnerEpoch(doc.OwnerEpoch)).AddVersion(1).SetUpdatedAt(cmd.CreatedAt).Exec(ctx)
}

// matches 本单当前受理命令与决定一一对应。
func (v SharedObjection) matches(doc *ent.HcmPerDocket, cmd *ent.HcmCommand) bool {
	action := "PER_PROXY_DISPUTE"
	if v.State == "ACCEPT" {
		action = "PER_PROXY_UPHOLD"
	}
	return cmd.TenantID == doc.TenantID && cmd.BookID != nil && *cmd.BookID == doc.BookID && cmd.ActionCode == action &&
		cmd.ObjectKey == fmt.Sprintf("case:%d", doc.CaseID) && cmd.ResultRef == fmt.Sprint(doc.RevisionID) && cmd.Outcome == "COMPLETED"
}

// checkObjection 锁内最终关口不允许带未处理异议送交。
func checkObjection(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) error {
	v, err := SharedDispute(ctx, tx, doc)
	if err != nil {
		return err
	}
	if v.State == "CHECK" {
		return roles.ErrConflict
	}
	return nil
}
