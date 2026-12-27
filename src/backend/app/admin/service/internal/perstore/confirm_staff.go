// 受理登记的新人沿用核验主体，历史原单仍按原建档规则生成不可猜测的档案键。
package perstore

import (
	"context"
	"crypto/rand"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personKey 优先用本修订实发的号主，无新号时核实原册所属的已采用原单。
func (s sourceSnapshot) personKey(ctx context.Context, tx *ent.Tx, rev int64) (string, error) {
	owner, err := tx.HcmPerStaffOwner.Query().Where(o.TenantID(s.Tenant), o.CompanyKey(s.scope.Company), o.RevisionID(rev)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return s.rosterSubject(ctx, tx, rev)
	}
	if err != nil {
		return "", err
	}
	ok, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CompanyKey(s.scope.Company), d.RevisionID(rev),
		d.SubjectKey(owner.SubjectKey), d.Kind("ENTRY"), d.PersonIDIsNil(), d.Stage("APPLIED")).Exist(ctx)
	if err == nil && !ok {
		return "", roles.ErrConflict
	}
	return owner.SubjectKey, err
}

// rosterSubject 原号的修订属于旧册。发号已在同一企业锁内核实双签、期间及本人，建档另对原单。
func (s sourceSnapshot) rosterSubject(ctx context.Context, tx *ent.Tx, rev int64) (string, error) {
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CompanyKey(s.scope.Company), d.RevisionID(rev),
		d.Kind("ENTRY"), d.PersonIDIsNil(), d.Stage("APPLIED")).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return rand.Text(), nil
	}
	if err != nil {
		return "", err
	}
	// 没有号主的历史导入仍采用独立档案键。
	owners, err := tx.HcmPerStaffOwner.Query().Where(o.TenantID(s.Tenant), o.CompanyKey(doc.CompanyKey), o.SubjectKey(doc.SubjectKey)).ForShare().All(ctx)
	if err != nil {
		return "", err
	}
	if len(owners) == 0 {
		return rand.Text(), nil
	}
	return doc.SubjectKey, s.rosterOwners(ctx, tx, owners)
}

// rosterOwners 每份原号都必须能回到它自己的证据及修订，不能将其他公司的同号带入。
func (s sourceSnapshot) rosterOwners(ctx context.Context, tx *ent.Tx, owners []*ent.HcmPerStaffOwner) error {
	ids := make([]int64, 0, len(owners))
	revisions := make(map[int64]int64, len(owners))
	for _, owner := range owners {
		ids = append(ids, owner.ID)
		revisions[owner.ID] = owner.RevisionID
	}
	rows, err := tx.HcmPerEvidence.Query().Where(e.TenantID(s.Tenant), e.EventKey("STAFF_CLAIM"), e.EditionIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	// 以不可变号主编号和签字版本逐一销账。
	for _, row := range rows {
		if revisions[row.Edition] != row.RevisionID {
			return roles.ErrConflict
		}
		delete(revisions, row.Edition)
	}
	if len(revisions) != 0 {
		return roles.ErrConflict
	}
	return nil
}
