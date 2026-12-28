// 逐项结论绑定经办代次，与照片和字段资料本身的代次分开。
package data

import (
	"context"
	"entgo.io/ent/dialect/sql"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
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
func (q EntryReviewCommand) activeReviews(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerReview) ([]*ent.HcmPerReview, error) {
	var stale []int64
	var current []*ent.HcmPerReview
	for _, row := range rows {
		if row.State != "INVALID" && !sameReviewer(row, q.Member, q.Binding, q.OwnerEpoch) {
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
