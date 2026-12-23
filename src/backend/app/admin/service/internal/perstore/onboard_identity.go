// 人员复用仅允许同范围原人，同名异人只能凭独立核准分别建档。
package perstore

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryIdentity 仅对同一账套、同一门店办理，普通查重投影保持原权限。
func (q Lookup) EntryIdentity(ctx context.Context, tx *ent.Tx) (*ent.HcmPerPerson, error) {
	s, err := q.loadSource(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	h, err := s.lookup(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	if h.outcome == "NONE" && len(h.people) == 0 {
		return nil, nil
	}
	// 原 sameVerified 复用不变，其余仅允许独立核准的同名异人新建。
	if s.sameVerified(h) {
		return s.lockIdentity(ctx, tx, h.people[0])
	}
	return nil, s.distinctAllowed(ctx, tx.Client(), h)
}

// sameVerified 单独的姓名、旧工号、外部编号或多个候选不能认领。
func (s sourceSnapshot) sameVerified(h matches) bool {
	if h.outcome != "UNIQUE" || len(h.people) != 1 || s.row.PersonNo == "" {
		return false
	}
	person := h.people[0]
	if person.State != "ACTIVE" || person.PersonNo != s.row.PersonNo || person.DisplayName != s.row.Name || person.OriginBookID != s.Book {
		return false
	}
	// 永久号还须与核验标识对应同一人。
	for _, v := range h.identifiers {
		if v.Kind == "VERIFIED" && v.PersonID == person.ID && v.ValueKey == s.row.Verified {
			return true
		}
	}
	return false
}

// lockIdentity 同一门店的复聘和新增雇主都要复核实际关系。
func (s sourceSnapshot) lockIdentity(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson) (*ent.HcmPerPerson, error) {
	r, err := tx.HcmRevision.Query().Where(hcmrevision.TenantID(s.Tenant), hcmrevision.BookID(s.Book), hcmrevision.ID(person.RevisionID),
		hcmrevision.FormKey("entry"), hcmrevision.ApprovalState("APPROVED")).Only(ctx)
	var snap map[string]json.RawMessage
	if err != nil || json.Unmarshal(r.Snapshot, &snap) != nil || !sameText(snap["store"], s.Store) {
		return nil, roles.ErrConflict
	}
	// 先锁人再锁雇佣，不能凭旧永久号绕开原企业。
	locked, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.Tenant), p.ID(person.ID), p.State("ACTIVE"), p.PersonNo(s.row.PersonNo)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.HcmPerEmployment.Query().Where(e.TenantID(s.Tenant), e.PersonID(person.ID)).Order(ent.Asc(e.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if !s.allowedEmployer(rows, snap) {
		return nil, roles.ErrConflict
	}
	return locked, nil
}

// allowedEmployer 新雇主可并存，已有同公司记录只能凭正式离职依据复聘。
func (s sourceSnapshot) allowedEmployer(rows []*ent.HcmPerEmployment, snap map[string]json.RawMessage) bool {
	for _, row := range rows {
		if row.EmployerKey == s.scope.Company {
			return CheckRehire(rows, s.scope.Company, s.Day) == nil
		}
	}
	return !sameText(snap["company"], s.scope.Company) && s.otherCompany(rows, snap)
}

// otherCompany 以实际原雇佣的核准公司核对来源，排除同雇主重复建档。
func (s sourceSnapshot) otherCompany(rows []*ent.HcmPerEmployment, snap map[string]json.RawMessage) bool {
	found := false
	for _, v := range rows {
		if v.EmployerKey == s.scope.Company && (v.ValidUntil == nil || v.ValidUntil.After(s.Day)) {
			return false
		}
		if sameText(snap["company"], v.EmployerKey) {
			found = true
		}
	}
	return found
}

// BindEmployer 仅登记新增公司的外部号，原永久号和原证件标识不可重复签发。
func (q Lookup) BindEmployer(ctx context.Context, tx *ent.Tx, revision, person int64) error {
	s, err := q.loadSource(ctx, tx.Client())
	if err != nil {
		return err
	}
	if err = s.checkRevision(ctx, tx, revision); err != nil {
		return err
	}
	return tx.HcmPerIdentifier.Create().SetTenantID(q.Tenant).SetOriginBookID(q.Book).SetRevisionID(revision).SetPersonID(person).
		SetValidFrom(q.Day).SetProofRef(s.proof).SetKind("EXTERNAL").SetNamespace(s.scope.Company).SetSourceKey(s.scope.Domain).SetValueKey(s.row.External).Exec(ctx)
}
