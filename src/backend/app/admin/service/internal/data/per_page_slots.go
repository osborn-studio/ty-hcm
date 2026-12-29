// 资料更正经办人重新进入时，只读本人同一办理稿上的最新归单定位。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrDifferentCards 原有的整卡冲突只在双方获权后提示。
var ErrDifferentCards = fmt.Errorf("原卡不同: %w", roles.ErrConflict)

// ErrDifferentDocumentOwner 查重只提示原号已被使用，不交付其他档案。
var ErrDifferentDocumentOwner = fmt.Errorf("证件重复: %w", roles.ErrConflict)

// DraftOriginals 经办、授权版本、公司和用途均按续传时同一条件查找。
func DraftOriginals(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery) ([]*ent.HcmPerAsset, error) {
	kind, ok := materialKinds(q.Purpose)
	if !ok || !validMaterialQuery(q) {
		return nil, roles.ErrInvalid
	}
	doc, err := reuseMaterialDoc(ctx, tx, q, kind)
	if err != nil || doc == nil {
		return nil, err
	}
	draft, err := loadMaterialDraft(ctx, tx, doc, q.Purpose)
	if err != nil || draft.Revision.ApprovalState != "DRAFT" {
		return nil, err
	}
	// 未提交的改名证明与证件页分别按原登记槽位恢复。
	refs := draft.originalSlots()
	if len(refs) == 0 {
		return nil, nil
	}
	return currentSlots(ctx, tx, q.Tenant, refs)
}

// originalSlots 不跨原单和用途拼接材料。
func (d *MaterialDraft) originalSlots() map[int64]per.Original {
	refs := map[int64]per.Original{}
	if d.Purpose == "CARD" {
		v := oldCardForm(d.Docket).Card
		if v.ID > 0 {
			refs[v.ID] = v
		}
		return refs
	}
	for _, slot := range identityFormOf(d.Docket.Form, d.Purpose).Materials {
		refs[slot.Original.ID] = slot.Original
	}
	return refs
}

// currentSlots 按原件、密文和版本联合校验，不回传废弃槽位。
func currentSlots(ctx context.Context, tx *ent.Tx, tenant int64, refs map[int64]per.Original) ([]*ent.HcmPerAsset, error) {
	ids := make([]int64, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	rows, err := tx.HcmPerAsset.Query().Where(a.TenantID(tenant), a.IDIn(ids...), a.SupersededAtIsNil()).Order(ent.Asc(a.FieldSeq, a.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 原件被替换后不能用旧申请打开新照片，逐项比对归单时的版本和密文。
	var out []*ent.HcmPerAsset
	for _, row := range rows {
		v := refs[row.ID]
		if v.Edition == row.Edition && v.Secret == row.SecretID && v.Category == row.Category {
			out = append(out, row)
		}
	}
	return out, nil
}
