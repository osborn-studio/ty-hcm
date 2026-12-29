// 待发起资料与正式安排使用同一密封用途，只有草稿办理稿持有临时引用。
package data

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NewPageDraft 复用发单的建单、首修订逻辑，不触发开户、在办或预留。
func (v EntryIssue) NewPageDraft(ctx context.Context, tx *ent.Tx) (*ent.HcmRevision, error) {
	if v.Registration.Case != 0 || v.Store == 0 || v.Binding <= 0 {
		return nil, roles.ErrInvalid
	}
	if err := v.prepare(ctx, tx); err != nil {
		return nil, err
	}
	return tx.HcmRevision.Get(ctx, v.Revision)
}

// DraftContent 只在调用者已锁定并核权的草稿中读取同人同单的受控安排。
func (r SecretRepo) DraftContent(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, id int64) ([]byte, error) {
	if doc.Kind != "ENTRY" || doc.Stage != "DRAFT" || doc.OwnerMember != int64(r.Session.MembershipID) || doc.BookID != r.Session.BookID || doc.TenantID != int64(r.Session.TenantID) {
		return nil, roles.ErrForbidden
	}
	// 复核引用、用途和保留期，查阅记录与本次回读同事务。
	use, err := offerUse(ctx, tx.Client(), doc, id)
	if err != nil {
		return nil, err
	}
	row, err := (EntryCapacity{Doc: doc, Offer: id}).lockedOffer(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	q := SecretRead{Ref: reference(row), Scope: use.ScopeKey, Book: doc.BookID, User: int64(r.Session.UserID), Binding: doc.OwnerBindingID, Purpose: "DETAIL"}
	proof := sumText([]byte(fmt.Sprintf("DRAFT/%d/%d/%d/%d", doc.ID, doc.Version, doc.OwnerEpoch, id)))
	return r.rosterValue(ctx, tx, delivery{request: q, row: row, scope: proof}, use)
}
