// 归回原账号后，登记、本人写权、原稿与在办事项必须共同指向核准主体。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferForm 只允许同一登记、同一修订、同一旧归属，关联方不能代为修正填写权。
func (k EntryTransfer) transferForm(ctx context.Context, tx *ent.Tx, rev int64, old *ent.HcmPerEntryAccess) error {
	a := k.Original
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(a.Tenant)), d.BookID(a.Book), d.CaseID(a.Case), d.Kind("ENTRY"),
		d.RevisionID(rev), d.CompanyKey(a.Company), d.SubjectKey(k.PreviousSubject)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if err = k.transferDraft(ctx, tx, row); err != nil {
		return err
	}
	// 原号和误开号对应的核对组不可混用，历史结论保留。
	if err = invalidateDocketNames(ctx, tx, row, a.At); err != nil {
		return err
	}
	if err = k.transferWriter(ctx, tx, row, old); err != nil {
		return err
	}
	if k.PreviousSubject == a.Subject {
		return nil
	}
	return k.transferSlot(ctx, tx, row)
}

// transferDraft 由门店定位的来源稿不改主体。直接稿只允许在旧登记主体仍吻合时换成核准本人。
func (k EntryTransfer) transferDraft(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	v, err := tx.HcmRevision.Query().Where(r.ID(row.RevisionID), r.TenantID(row.TenantID), r.BookID(row.BookID), r.CaseID(row.CaseID), r.FormKey("entry")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	issue := EntryIssue{Store: uint32(row.OrgID), Registration: k.Original}
	issue.Registration.Subject = k.PreviousSubject
	if !issue.subjectMatches(v) {
		return roles.ErrConflict
	}
	// 来源稿始终保留门店主体，直接稿在员工主体变化时按旧登记换版。
	if sourcedRevision(v) || *v.SubjectKey == k.Original.Subject {
		return nil
	}
	return tx.HcmRevision.UpdateOne(v).Where(r.Version(v.Version), r.ApprovalState("DRAFT")).
		SetSubjectKey(k.Original.Subject).SetUpdatedAt(k.Original.At).AddVersion(1).Exec(ctx)
}

// sourcedRevision 只有载荷明确登记门店的来源稿才固定使用门店主体。
func sourcedRevision(v *ent.HcmRevision) bool {
	var source struct{ Store string }
	return json.Unmarshal(v.Payload, &source) == nil && source.Store != ""
}

// transferWriter 按已建立的受限入口重新计算填写人，代录保持原经办的绑定。
func (k EntryTransfer) transferWriter(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, old *ent.HcmPerEntryAccess) error {
	a := k.Original
	update := tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version), d.FillEpoch(row.FillEpoch), d.MatchEpoch(row.MatchEpoch)).
		SetSubjectKey(a.Subject).SetUpdatedAt(a.At).AddVersion(1).AddFillEpoch(1).AddMatchEpoch(1)
	if row.FillMode == "SELF" && (row.Stage == "FILL" || row.Stage == "SUPPLEMENT") {
		if row.WriterRef == nil || *row.WriterRef != entryWriter(old) {
			return roles.ErrConflict
		}
		// 与首次发单使用相同的登记和账号组合，不接受回调传回的作者。
		writer, err := (EntryIssue{Registration: a, Mode: row.FillMode}).writer(ctx, tx)
		if err != nil {
			return err
		}
		update.SetWriterRef(writer)
	}
	return update.Exec(ctx)
}

// transferSlot 关闭旧登记的在办占用，并在原公司重新取得同一事项，已有其他在办则整体回滚。
func (k EntryTransfer) transferSlot(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	a := k.Original
	n, err := tx.HcmPerExclusion.Update().Where(x.TenantID(row.TenantID), x.CaseID(row.CaseID), x.RevisionID(row.RevisionID),
		x.SubjectKey(k.PreviousSubject), x.CompanyKey(row.CompanyKey), x.Kind(row.Kind), x.ClosedAtIsNil()).SetClosedAt(a.At).SetUpdatedAt(a.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return roles.ErrConflict
	}
	row.SubjectKey = a.Subject
	if err = perstore.ReserveDocket(ctx, tx, row); err != nil {
		return err
	}
	// 只改本单尚在使用的资料份额，清除截止、历史份额及其他单据不动。
	return tx.HcmPerRetention.Update().Where(u.TenantID(row.TenantID), u.BookID(row.BookID), u.CaseID(row.CaseID), u.CompanyKey(row.CompanyKey),
		u.SubjectKey(k.PreviousSubject), u.ScopeKeyHasPrefix("entry/"), u.UseUntilIsNil(), u.State("OPEN")).SetSubjectKey(a.Subject).SetUpdatedAt(a.At).AddVersion(1).Exec(ctx)
}
