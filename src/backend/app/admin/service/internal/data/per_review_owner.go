// 逐项结论绑定经办代次，与照片和字段资料本身的代次分开。
package data

import (
	"context"
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// ownerStamp 将核验人的实际成员、绑定和代次纳入本次核验集合摘要。
func ownerStamp(member, binding, epoch int64) string {
	return sumText([]byte(fmt.Sprintf("FIELD/%d/%d/%d", member, binding, epoch)))
}

// CurrentEntryReviewer 送审、批准及回读共用当前身份判断。批准后的接手不重开核验。
func CurrentEntryReviewer(d *ent.HcmPerDocket, row *ent.HcmPerReview) bool {
	if d.Stage == "ARRIVAL" {
		return true
	}
	return sameReviewer(row, d.OwnerMember, d.OwnerBindingID, d.OwnerEpoch)
}

// sameReviewer 不从当前经办代次反填历史核验的代次。
func sameReviewer(row *ent.HcmPerReview, member, binding, epoch int64) bool {
	return member > 0 && binding > 0 && epoch > 0 && row.MemberID == member && row.BindingID == binding &&
		row.SetDigest != nil && *row.SetDigest == ownerStamp(member, binding, epoch)
}

// activeReviews 同一资料代次不能覆盖旧经办结论，给旧行保留带原编号的历史项键。
func (q EntryReviewCommand) activeReviews(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerReview, form EntryForm) ([]*ent.HcmPerReview, error) {
	var stale []int64
	var current []*ent.HcmPerReview
	for _, row := range rows {
		// 保留前任签署及换稿后明确点名补交的旧决定，不覆盖原签署行。
		if row.State != "INVALID" && (!sameReviewer(row, q.Member, q.Binding, q.OwnerEpoch) || q.returnCarried(form, row)) {
			stale = append(stale, row.ID)
			continue
		}
		current = append(current, row)
	}
	// 旧行的原字段、签署人、结论、凭据和资料代次全部保留。
	if len(stale) == 0 {
		return current, nil
	}
	err := tx.HcmPerReview.Update().Where(r.IDIn(stale...), r.TenantID(q.Tenant), r.BookID(q.Book)).
		SetState("INVALID").AddVersion(1).Modify(func(u *sql.UpdateBuilder) {
		u.Set(r.FieldObjectKey, sql.Expr("concat(object_key, '@', id)"))
	}).Exec(ctx)
	return current, err
}

// legacyPhotos 无逐项填写的旧登记仅识别完整七项签署，不允许以单个照片结论放行。
func legacyPhotos(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview) bool {
	var f FormContent
	if json.Unmarshal(doc.Form, &f) != nil || f.Revision != doc.RevisionID {
		return false
	}
	checked := map[per.PhotoField]bool{}
	for _, row := range rows {
		field := per.PhotoField(row.ObjectKey)
		if reviewItemKey(field) == "" {
			continue
		}
		// 本代每项须有唯一签署、来源和依据。
		if checked[field] || row.State != "PASS" || row.CommandID <= 0 || row.Generation <= 0 || !digestOK(row.BasisDigest) {
			return false
		}
		card := field == per.CardBank || field == per.CardHolder || field == per.CardNumber
		if !sourceInFiles(row.SourceKey, doc, card) {
			return false
		}
		checked[field] = true
	}
	return len(checked) == len(reviewPhotoItems)
}
