// 旧号只在标识历史里存在时，也须锁内核原号、公司和实际人员根。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// staffIdentity 以原号主为依据，返聘时还须验证最新人员根。
type staffIdentity struct {
	tenant  int64  // 企业
	company string // 公司域
	number  string // 原始工号
	owner   string // 首位号主
	current string // 返聘时已核实的根
}

// check 只排除被正式更正替代的标识，离职和失效不能让原号转给他人。
func (k staffIdentity) check(ctx context.Context, tx *ent.Tx) error {
	refs, err := tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(k.tenant), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.Namespace(k.company), hcmperidentifier.ValueKey(k.number), hcmperidentifier.ReplacedByIsNil()).
		Select(hcmperidentifier.FieldPersonID).ForShare().All(ctx)
	if err != nil || len(refs) == 0 {
		return err
	}
	ids := make(map[int64]bool)
	for _, r := range refs {
		ids[r.PersonID] = true
	}
	// 原号主可能是合并前的历史主体。
	root, err := k.root(ctx, tx)
	if err != nil {
		return err
	}
	return k.matches(ctx, tx, root, ids)
}

// root 只采用同一企业内单级有效的归根映射，保留首位原主体。
func (k staffIdentity) root(ctx context.Context, tx *ent.Tx) (*ent.HcmPerPerson, error) {
	p, err := tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(k.tenant), hcmperperson.PersonKey(k.owner)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, orgfacts.ErrConflict
	}
	if err != nil || p.CanonicalID == nil {
		return p, err
	}
	if p.State != "MERGED" {
		return nil, orgfacts.ErrConflict
	}
	// 核实保留人，不能因历史别名跨企业或跨原账取号。
	root, err := tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(k.tenant), hcmperperson.ID(*p.CanonicalID),
		hcmperperson.OriginBookID(p.OriginBookID)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, orgfacts.ErrConflict
	}
	return root, err
}

// matches 批量核对每条原标识，不容许漏人、异主或未完成合并。
func (k staffIdentity) matches(ctx context.Context, tx *ent.Tx, root *ent.HcmPerPerson, ids map[int64]bool) error {
	if root.State != "ACTIVE" || root.CanonicalID != nil || k.current != "" && root.PersonKey != k.current {
		return orgfacts.ErrConflict
	}
	keys := make([]int64, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	// 所有关联人都必须是此根或指向此根的已合并主体。
	n, err := tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(k.tenant), hcmperperson.IDIn(keys...),
		hcmperperson.OriginBookID(root.OriginBookID), hcmperperson.Or(hcmperperson.ID(root.ID),
			hcmperperson.And(hcmperperson.State("MERGED"), hcmperperson.CanonicalID(root.ID)))).Count(ctx)
	if err == nil && n != len(ids) {
		return orgfacts.ErrConflict
	}
	return err
}
