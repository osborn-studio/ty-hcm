// 逐项核验凭据按实际展示记录和本命令密封说明回查，不新增表列。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	asset "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	sec "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryReviewViewScope 绑定本单本次核验的实际用户、绑定、修订、经办代次和原件版本。
type entryReviewViewScope struct {
	tenant     int64  // 企业
	book       int64  // 账套
	caseID     int64  // 原单
	revision   int64  // 修订
	ownerEpoch int64  // 经办代次
	member     int64  // 当前成员
	binding    int64  // 当前绑定
	actor      string // 实际经办自然人
	command    int64  // 本次核验命令
}

// verify 逐项回查 HcmPerViewLog 和当前原件行，任何一项缺失或错配整批拒绝。
func (s entryReviewViewScope) verify(ctx context.Context, tx *ent.Tx, items []EntryItemDecision, form *materialForm) error {
	if tx == nil || form == nil || s.tenant <= 0 || s.book <= 0 || s.caseID <= 0 || s.revision <= 0 ||
		s.ownerEpoch <= 0 || s.binding <= 0 || s.actor == "" || len(items) == 0 {
		return roles.ErrConflict
	}
	binding, err := tx.HcmPersonBinding.Get(ctx, s.binding)
	if err != nil || binding.UserID <= 0 || binding.PersonKey != s.actor {
		return roles.ErrConflict
	}
	// 每个现场记录只能指向本项当前引用的原件和版本。
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		if item.Proof <= 0 || item.Asset <= 0 || item.Edition <= 0 || !s.formHasOriginal(form, item.Asset, item.Edition) {
			return roles.ErrConflict
		}
		ids = append(ids, item.Proof)
	}
	rows, err := tx.HcmPerViewLog.Query().Where(v.TenantID(s.tenant), v.BookID(s.book), v.IDIn(ids...),
		v.UserID(binding.UserID), v.BindingID(s.binding), v.Purpose("VERIFY"), v.Phase("VIEWED"),
		v.CaseID(s.caseID), v.RevisionID(s.revision), v.OwnerEpoch(s.ownerEpoch), v.AssetIDNotNil(), v.SetDigestNotNil()).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return roles.ErrConflict
	}
	byID := make(map[int64]*ent.HcmPerViewLog, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	// 同一凭据不能跨项或换版本重复使用。
	for _, item := range items {
		row := byID[item.Proof]
		if row == nil || row.AssetID == nil || *row.AssetID != item.Asset {
			return roles.ErrConflict
		}
		current, err := tx.HcmPerAsset.Query().Where(asset.TenantID(s.tenant), asset.ID(item.Asset),
			asset.Edition(item.Edition), asset.SupersededAtIsNil()).Only(ctx)
		if err != nil || current.SecretID != row.SecretID || row.ReadKey == "" {
			return roles.ErrConflict
		}
	}
	return nil
}

// formHasOriginal 当前办理稿必须仍引用该件该版，旧件和换版都不能沿用。
func (s entryReviewViewScope) formHasOriginal(form *materialForm, id, edition int64) bool {
	for _, file := range form.Content.Originals.Files {
		if file.ID == id && file.Edition == edition {
			return true
		}
	}
	return form.Content.Card.ID == id && form.Content.Card.Edition == edition
}

// entryReviewPhoneScope 手机核实说明以本单本命令密封保存。
type entryReviewPhoneScope struct {
	tenant  int64 // 企业
	caseID  int64 // 原单
	command int64 // 本次核验命令
}

// verify 说明必须由本单当前命令密封且仍未清除。
func (s entryReviewPhoneScope) verify(ctx context.Context, tx *ent.Tx, ids []int64) error {
	if tx == nil || s.tenant <= 0 || s.caseID <= 0 || s.command <= 0 || len(ids) == 0 {
		return roles.ErrConflict
	}
	n, err := tx.HcmPerSecret.Query().Where(sec.TenantID(s.tenant), sec.IDIn(ids...), sec.CaseID(s.caseID),
		sec.Item("REASON"), sec.CommandID(s.command), sec.EraseState("OPEN"), sec.EraseEpoch(0), sec.PurgedAtIsNil(), sec.CipherNotNil()).Count(ctx)
	if err != nil || n != len(ids) {
		return roles.ErrConflict
	}
	return nil
}
