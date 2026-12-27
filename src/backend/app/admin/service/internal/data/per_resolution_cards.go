// 合拆的整卡核同仅在已锁定的实际工作内进行，不向调用人提供卡内容或比对标记。
package data

import (
	"bytes"
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RequireMatchingCards 批量查两份原资料，任一不可验或不相同都不允许合拆换卡。
func (f *ResolutionFacts) RequireMatchingCards(ctx context.Context, tx *ent.Tx, store SecretRepo) error {
	refs := f.cardReferences()
	if len(refs) != 2 || store.Keys == nil || store.Keys.tenant != f.From.TenantID {
		return roles.ErrConflict
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(f.From.TenantID), s.Item("CARD"), s.IDIn(refs...), s.EraseState("OPEN"), s.PurgedAtIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != 2 {
		return roles.ErrConflict
	}
	return samePairCards(rows, store.Keys)
}

// samePairCards 验证两份完整卡资料，临时内容不离开本次函数。
func samePairCards(rows []*ent.HcmPerSecret, keys *SecretKeys) error {
	a, err := keys.verify(rows[0])
	if err != nil {
		return err
	}
	defer clear(a)
	b, err := keys.verify(rows[1])
	if err != nil {
		return err
	}
	defer clear(b)
	if len(a) == 0 || !bytes.Equal(a, b) {
		return roles.ErrConflict
	}
	return nil
}

// cardReferences 从原版与真实工作用途的交集取密文，拒绝仅供结清的用途。
func (f *ResolutionFacts) cardReferences() []int64 {
	var ids []int64
	for _, p := range f.Profiles {
		if p.FieldCode != "CARD" || p.SecretID == nil || p.ActiveUntil != nil {
			continue
		}
		// 同一版多个工作用途只取一次。
		for _, u := range f.Retentions {
			if u.ProfileID == nil || *u.ProfileID != p.ID || u.SecretID != *p.SecretID || u.EmploymentID == nil || !usable(u) {
				continue
			}
			if u.State == "OPEN" && u.ClosedAt == nil && u.ScopeKey == fmt.Sprintf("profile:%d:CARD", *u.EmploymentID) {
				ids = append(ids, *p.SecretID)
				break
			}
		}
	}
	return ids
}
