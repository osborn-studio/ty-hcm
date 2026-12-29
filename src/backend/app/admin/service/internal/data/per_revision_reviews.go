// 同一入职单退撤换稿时，按新旧修订的实际资料逐项承接人工核验。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// carryReviews 仅处理经原单换稿校验且已重新绑定原件用途的表单，不承接同名或审批结论。
func carryReviews(ctx context.Context, tx *ent.Tx, old *ent.HcmPerDocket, f FormContent) ([]byte, error) {
	f.ReviewOrigin = nil
	raw, err := json.Marshal(f)
	if err != nil || old.EffectiveOn == nil || f.Offer == 0 {
		return raw, err
	}
	// 只读取原工作账套下原修订的有效签署，不回溯已失效的历史版本。
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(old.TenantID), r.BookID(old.BookID), r.RevisionID(old.RevisionID),
		r.Kind("FIELD"), r.State("PASSED"), r.DecidedAtNotNil(), r.Verdict("CONFIRMED")).ForShare().All(ctx)
	if err != nil || len(rows) == 0 {
		return raw, err
	}
	// 除修订和对应的受控用途外，新表单的业务字段均来自上一步锁内原稿。
	next := *old
	next.RevisionID, next.Form = f.Revision, raw
	return (reviewRevision{old, &next}).save(ctx, tx, f, rows)
}

// reviewRevision 对照同一办理单换版前后的受控资料。
type reviewRevision struct {
	old  *ent.HcmPerDocket // 上一版已签署原稿
	next *ent.HcmPerDocket // 正在登记的草稿
}

// save 沿用实际核验命令与签署人，将旧命令记入本稿以区分换稿后新作的决定。
func (v reviewRevision) save(ctx context.Context, tx *ent.Tx, f FormContent, rows []*ent.HcmPerReview) ([]byte, error) {
	var batch []*ent.HcmPerReviewCreate
	f.ReviewOrigin = map[string]int64{}
	for _, row := range rows {
		if !CurrentEntryReviewer(v.old, row) {
			continue
		}
		// 原依据失效则留待经办重核，不为旧结论生成新的通过依据。
		if basis := v.basis(row, f); basis != "" {
			batch = append(batch, v.copyDecision(tx, row, basis))
			f.ReviewOrigin[row.ObjectKey] = row.CommandID
		}
	}
	if len(batch) > 0 {
		if err := tx.HcmPerReview.CreateBulk(batch...).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return json.Marshal(f)
}

// basis 先核实旧代、原件来源、逐项凭据及有效期判断，再计算新用途对应的依据。
func (v reviewRevision) basis(row *ent.HcmPerReview, f FormContent) string {
	key := row.ObjectKey
	if field := reviewPhotoField(key); field != "" {
		return v.photoBasis(row, field)
	}
	// 整件摘要包含全部原件的用途，电话和其他材料仍用原核验命令的依据。
	if !itemRowMatch(row, v.old, key, f.ReviewGeneration(key)) {
		return ""
	}
	switch key {
	case "identity.photo", "bank.photo":
		set, err := EntryPhotoSet(v.next, key)
		if err == nil {
			return EntryPhotoBasis(set)
		}
	case "phone", "registration", "materials":
		return row.BasisDigest
	}
	return ""
}

// photoBasis 照片比对只允许修订及用途变化，证件有效期仍按原计划入职日核对。
func (v reviewRevision) photoBasis(row *ent.HcmPerReview, field per.PhotoField) string {
	day := v.old.EffectiveOn.Format(time.DateOnly)
	previous, err := CurrentPhoto(v.old, field, day, "MANUAL")
	if err != nil || !photoRowChecked([]*ent.HcmPerReview{row}, previous) {
		return ""
	}
	current, err := CurrentPhoto(v.next, field, day, "MANUAL")
	if err != nil || current.Asset != previous.Asset || current.Edition != previous.Edition || current.Generation != previous.Generation {
		return ""
	}
	return current.Basis
}

// copyDecision 只承接人工结论，不给新审批人发放旧查阅凭据。
func (v reviewRevision) copyDecision(tx *ent.Tx, row *ent.HcmPerReview, basis string) *ent.HcmPerReviewCreate {
	return tx.HcmPerReview.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(v.next.RevisionID).
		SetKind(row.Kind).SetObjectKey(row.ObjectKey).SetGeneration(row.Generation).SetBasisDigest(basis).
		SetNillableSetDigest(row.SetDigest).SetNillablePhotoState(row.PhotoState).SetNillableSourceKey(row.SourceKey).
		SetActorKey(row.ActorKey).SetNillablePrincipalKey(row.PrincipalKey).SetBindingID(row.BindingID).SetMemberID(row.MemberID).
		SetCommandID(row.CommandID).SetNillableReasonRef(row.ReasonRef).SetNillableProofID(row.ProofID).
		SetNillableDecidedAt(row.DecidedAt).SetState(row.State).SetNillableVerdict(row.Verdict)
}

// CarriedReview 换稿时记录的原命令须与本项的通过结论一致，之后重核的结论不再算沿用。
func (f FormContent) CarriedReview(row *ent.HcmPerReview) bool {
	return row.CommandID > 0 && f.ReviewOrigin[row.ObjectKey] == row.CommandID && reviewPass(row)
}

// returnCarried 只允许当前经办明确点名退补本代沿用项，禁止再次通过或覆盖本稿已作的决定。
func (q EntryReviewCommand) returnCarried(f EntryForm, row *ent.HcmPerReview) bool {
	if f.Mode != "SELF" || !f.Content.CarriedReview(row) {
		return false
	}
	for _, item := range q.Items {
		if !item.Pass && item.Key == row.ObjectKey && item.Generation == row.Generation {
			return true
		}
	}
	return false
}
