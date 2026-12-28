// 证件更正原因只在原工作、本人、已采用的证件版本和批准来源相符时套用证件计期。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"strings"
)

// profileReason 先锁定唯一主体和原工作，不从当前任职反推历史归属。
func profileReason(ctx context.Context, tx *ent.Tx, link SecretLink, use *ent.HcmPerRetention) (bool, error) {
	if use.SubjectKey == nil || use.CompanyKey == nil || use.CaseID != nil || use.EmploymentID == nil {
		return false, nil
	}
	reason, err := tx.HcmPerSecret.Query().Where(s.TenantID(link.Tenant), s.ID(link.ID), s.UID(link.UID), s.Item("REASON"), s.CaseIDIsNil()).
		Select(s.FieldPersonID, s.FieldCommandID).Only(ctx)
	if err != nil || reason.PersonID == nil || reason.CommandID == nil {
		return false, err
	}
	// 资料登记人必须同时拥有计期工作与原主体标识。
	owner := *reason.PersonID
	ok, err := tx.HcmPerPerson.Query().Where(p.TenantID(link.Tenant), p.ID(owner), p.PersonKey(*use.SubjectKey)).Exist(ctx)
	if err != nil || !ok {
		return false, err
	}
	ok, err = tx.HcmPerEmployment.Query().Where(j.TenantID(link.Tenant), j.ID(*use.EmploymentID), j.OriginBookID(use.BookID), j.EmployerKey(*use.CompanyKey), j.PersonID(owner)).Exist(ctx)
	if err != nil || !ok {
		return false, err
	}
	return adoptedReason(ctx, tx, reason, use)
}

// adoptedReason 更正命令必须有对应的已批证件版本及该工作的实际采用用途。
func adoptedReason(ctx context.Context, tx *ent.Tx, reason *ent.HcmPerSecret, use *ent.HcmPerRetention) (bool, error) {
	profile, err := tx.HcmPerProfile.Query().Where(v.TenantID(use.TenantID), v.PersonID(*reason.PersonID), v.CommandID(*reason.CommandID), v.FieldCode("ID")).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return false, nil
	}
	if err != nil || profile.SecretID == nil || profile.RevisionID == nil || use.ProfileID != nil && *use.ProfileID != profile.ID {
		return false, err
	}
	// 禁止把同命令的其他字段或他人审批作为证件依据。
	ok, err := tx.HcmRevision.Query().Where(r.TenantID(use.TenantID), r.BookID(use.BookID), r.ID(*profile.RevisionID), r.SubjectKey(*use.SubjectKey),
		r.FormKey("identity"), r.ApprovalState("APPROVED"), r.AcceptNoNotNil()).Exist(ctx)
	if err != nil || !ok {
		return false, err
	}
	ok, err = tx.HcmPerSecret.Query().Where(s.TenantID(use.TenantID), s.ID(*profile.SecretID), s.PersonID(*reason.PersonID), s.CommandID(*reason.CommandID), s.Item("ID")).Exist(ctx)
	if err != nil || !ok {
		return false, err
	}
	// 采用行独立记录工作，不能只看说明上的文字定位。
	return tx.HcmPerRetention.Query().Where(u.TenantID(use.TenantID), u.SecretID(*profile.SecretID), u.ProfileID(profile.ID), u.BookID(use.BookID),
		u.EmploymentID(*use.EmploymentID), u.CompanyKey(*use.CompanyKey), u.ScopeKey(strings.TrimSuffix(use.ScopeKey, "/reason")), u.CaseIDIsNil(),
		u.Or(u.SubjectKeyIsNil(), u.SubjectKey(*use.SubjectKey))).Exist(ctx)
}
