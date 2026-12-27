// 受理登记的新人沿用核验主体，历史原单仍按原建档规则生成不可猜测的档案键。
package perstore

import (
	"context"
	"crypto/rand"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personKey 锁内仅允许本修订刚实发的号主与已采用原单共同确认新人主体。
func (s sourceSnapshot) personKey(ctx context.Context, tx *ent.Tx, rev int64) (string, error) {
	owner, err := tx.HcmPerStaffOwner.Query().Where(o.TenantID(s.Tenant), o.CompanyKey(s.scope.Company), o.RevisionID(rev)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return rand.Text(), nil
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
