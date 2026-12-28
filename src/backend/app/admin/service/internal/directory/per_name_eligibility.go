// 送审、恢复和正式采用时按整组现行资格复验已作出的同名结论。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// CurrentNameReviewers 在原单事务内重建一次合格来源，逐一核查已有异人结论。组代和结论完整性由调用方另核。
func CurrentNameReviewers(ctx context.Context, tx *ent.Tx, in data.NameDispatch, rows []*ent.HcmPerReview) (bool, error) {
	var sources []perstore.NameSource
	loaded := false
	for _, row := range rows {
		if !nameReviewPassed(row) {
			continue
		}
		// 无已核结论的组不需要重新派发，也不应把未决项当作失权。
		if !loaded {
			current, err := DispatchNameReviewers(ctx, tx, in)
			if err != nil {
				return false, err
			}
			sources, loaded = current, true
		}
		if !NameReviewerEligible(row, sources) {
			return false, nil
		}
	}
	// 所有来源复用签署证据复验，待核不冒充已核。
	return data.CheckNameEvidence(ctx, tx, in.Set, passedNameRows(rows))
}

// NameReviewerEligible 比对原核对人的三项身份。只接收锁内已核范围和整组回避的来源，允许另一份仍有效的完整授权。
func NameReviewerEligible(row *ent.HcmPerReview, sources []perstore.NameSource) bool {
	if row == nil || row.CheckActorKey == nil || row.CheckBindingID == nil || row.CheckMemberID == nil || row.CheckPrincipalKey != nil {
		return false
	}
	// 当前派发只签发本人直办来源，不用直接授权代替历史委托。
	for _, src := range sources {
		a := src.Actor
		if src.Source != "" && src.Digest != "" && a.MemberID > 0 && a.BindingID > 0 && a.PersonKey != "" &&
			int64(a.MemberID) == *row.CheckMemberID && a.BindingID == *row.CheckBindingID && a.PersonKey == *row.CheckActorKey {
			return true
		}
	}
	return false
}
