// 新号码和在用号码在取数这一层比对，只回答是否相同，旧号码不外传，也不算一次查看。
package data

import (
	"context"
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrSameNumber 新号码和在用号码相同，没有需要办理的变化。
var ErrSameNumber = fmt.Errorf("号码没有变化: %w", roles.ErrConflict)

// NewNumber 一次换号的新号码，和它要替换的在用密文。
type NewNumber struct {
	Tenant int64  // 企业
	Secret int64  // 在用资料的密文，没有在用资料时为零
	Kind   string // 证件种类，工资卡不填
	Number string `json:"-"` // 已按录入规则整理的新号码
}

// RequireNewNumber 在申请的同一把锁内比对，没有在用原件时没有旧号可比。
func (r SecretRepo) RequireNewNumber(ctx context.Context, tx *ent.Tx, q NewNumber) error {
	if r.Keys == nil || tx == nil || q.Tenant <= 0 || q.Number == "" {
		return roles.ErrInvalid
	}
	if q.Secret == 0 {
		return nil
	}
	row, err := tx.HcmPerSecret.Query().Where(s.ID(q.Secret), s.TenantID(q.Tenant), s.CipherNotNil(), s.PurgedAtIsNil(), s.EraseState("OPEN")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	same, err := q.matches(r.Keys, row)
	if err == nil && same {
		return ErrSameNumber
	}
	return err
}

// matches 证件只比对已存的标记，不打开原件。工资卡没有标记，打开后随即清除。
func (q NewNumber) matches(keys *SecretKeys, row *ent.HcmPerSecret) (bool, error) {
	if row.Item == "ID" {
		// 种类也计入标记，同号换种类不算相同。
		tags, err := keys.documentTags(q.Kind, []byte(q.Number))
		return err == nil && row.Marker != nil && slices.Contains([]string{tags.current, tags.previous}, *row.Marker), err
	}
	raw, err := keys.verify(row)
	defer clear(raw)
	if err != nil {
		return false, errSecretFault
	}
	card, err := openCard(raw)
	return err == nil && card.Number == q.Number, err
}
