// 两档只比较已经核准且仍在使用的整卡，资料到期后不尝试解封。
package data

import (
	"bytes"
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ResolutionCard 以原主的完整版本和实际在用工作为准。
type ResolutionCard struct {
	Owner  int64   // 不可变的原主
	Secret int64   // 同企业原密文
	Uses   []int64 // 允许继续使用的工作份额
}

// CheckResolutionCards 同时核对现用份额、撤用和计期，不能因为没有第二张卡而放过无效的第一张。
func (store SecretRepo) CheckResolutionCards(ctx context.Context, tx *ent.Tx, cards []ResolutionCard) error {
	if len(cards) == 0 {
		return nil
	}
	if store.Keys == nil || len(cards) > 2 {
		return roles.ErrConflict
	}
	rows, err := store.cardRows(ctx, tx, cards)
	if err != nil {
		return err
	}
	// 单卡也要验读正在采用的完整内容。
	if len(rows) == 2 {
		return samePairCards(rows, store.Keys)
	}
	raw, err := store.Keys.verify(rows[0])
	defer clear(raw)
	return err
}

// RestorableCard 拆开时核对合并前原卡的密文仍在本人名下且可验读，已清除或已封存的不恢复。
func (store SecretRepo) RestorableCard(ctx context.Context, tx *ent.Tx, c ResolutionCard) (bool, error) {
	if store.Keys == nil {
		return false, roles.ErrConflict
	}
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(store.Keys.tenant), s.ID(c.Secret), s.PersonID(c.Owner), s.Item("CARD"),
		s.EraseState("OPEN"), s.PurgedAtIsNil(), s.CipherNotNil()).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 只确认内容完整，不带出卡号。
	raw, err := store.Keys.verify(row)
	defer clear(raw)
	return err == nil, err
}

// cardRows 锁定全部原卡，缺一份即停止。
func (store SecretRepo) cardRows(ctx context.Context, tx *ent.Tx, cards []ResolutionCard) ([]*ent.HcmPerSecret, error) {
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.Secret
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(store.Keys.tenant), s.Item("CARD"), s.IDIn(ids...), s.EraseState("OPEN"), s.PurgedAtIsNil(), s.CipherNotNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(cards) {
		return nil, roles.ErrConflict
	}
	return rows, store.cardUses(ctx, tx, rows, cards)
}

// cardUses 清除规则核实到使用权本身，不以其他用途仍有效为由恢复已失效的工作用途。
func (store SecretRepo) cardUses(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret, cards []ResolutionCard) error {
	owners := map[int64]int64{}
	links := make([]SecretLink, len(rows))
	for i, r := range rows {
		if r.PersonID == nil {
			return roles.ErrConflict
		}
		owners[r.ID] = *r.PersonID
		links[i] = reference(r).Freeze()
	}
	permitted, err := store.Uses.readable(ctx, tx, links)
	if err != nil {
		return err
	}
	return matchCardUses(permitted, owners, cards)
}

// matchCardUses 工作期限及原主按同一版密文核定。
func matchCardUses(permitted []*ent.HcmPerRetention, owners map[int64]int64, cards []ResolutionCard) error {
	active := map[int64]int64{}
	for _, r := range permitted {
		active[r.ID] = r.SecretID
	}
	for _, c := range cards {
		if !c.covers(owners[c.Secret], active) {
			return roles.ErrConflict
		}
	}
	return nil
}

// covers 每份在职工作都需有自己的原用途。
func (c ResolutionCard) covers(owner int64, active map[int64]int64) bool {
	if owner <= 0 || owner != c.Owner || len(c.Uses) == 0 {
		return false
	}
	for _, u := range c.Uses {
		if active[u] != c.Secret {
			return false
		}
	}
	return true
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
	// 两边都缺少卡号不能当作同一张卡通过合并核验。
	if len(a) == 0 || len(b) == 0 {
		return roles.ErrConflict
	}
	if !bytes.Equal(a, b) {
		return ErrDifferentCards
	}
	return nil
}
