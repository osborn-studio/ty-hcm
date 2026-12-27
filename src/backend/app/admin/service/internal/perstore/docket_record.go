// 办理在办与参与证据均使用已加锁的原单。审批任务和采用来源由各自流程处理。
package perstore

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// docketError 只归一业务键及版本冲突，保留死锁与序列化失败供外层事务判定。
func docketError(err error) error {
	if ent.IsConstraintError(err) || ent.IsNotFound(err) {
		return flow.ErrConflict
	}
	return err
}

// ReserveDocket 按同一企业内的真实主体、公司及事项占用，不向调用方泄露对方的单号。
func ReserveDocket(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	if tx == nil || d == nil || d.SubjectKey == "" || d.CompanyKey == "" || d.Kind == "" {
		return flow.ErrInvalid
	}
	key, err := exclusionKey(d.Kind, d.SubjectKey, d.CompanyKey)
	if err != nil {
		return err
	}
	err = tx.HcmPerExclusion.Create().SetTenantID(d.TenantID).SetSubjectKey(d.SubjectKey).SetCompanyKey(d.CompanyKey).
		SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).SetKind(d.Kind).SetSlotKey(key).Exec(ctx)
	return docketError(err)
}

// exclusionKey 发单和晚核本人使用完全相同的企业业务键。
func exclusionKey(kind, subject, company string) (string, error) {
	raw, err := json.Marshal([]string{kind, subject, company})
	return digest(raw), err
}

// DocketParticipant 记录由实际经办、提交或审批本人完成的动作，不替换历史经办。
type DocketParticipant struct {
	Docket    *ent.HcmPerDocket // 动作所涉原修订。
	CommandID int64             // 同笔命令。
	Actor     flow.Actor        // 当前参与人。
	Principal string            // 被代理人，直接办理时为空。
	Role      string            // 本次参与职责。
}

// Add 本人办理时记录人与参与人相同，委托同时保留代理关系。
func (i DocketParticipant) Add(ctx context.Context, tx *ent.Tx) error {
	d, a := i.Docket, i.Actor
	if d == nil || tx == nil || i.CommandID <= 0 || a.MemberID == 0 || a.BindingID <= 0 || a.PersonKey == "" || a.PersonKey == i.Principal {
		return flow.ErrInvalid
	}
	row := tx.HcmPerInvolvement.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRootCaseID(d.RootCaseID).
		SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).SetCommandID(i.CommandID).SetRoleCode(i.Role).SetOwnerEpoch(d.OwnerEpoch).
		SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).
		SetRoleMemberID(int64(a.MemberID)).SetRoleBindingID(a.BindingID).SetRolePersonKey(a.PersonKey).SetBasisDigest(d.BasisDigest)
	// 不用空字符串代替未发生的委托。
	if i.Principal != "" {
		row.SetPrincipalKey(i.Principal).SetRolePrincipalKey(i.Principal)
	}
	return docketError(row.Exec(ctx))
}
