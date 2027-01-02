// 合并后的两份档案共用一份现值，各版本和密文仍留在原主名下。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperresolution"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileOwner 限定企业和当前根，用来核对同一自然人名下的资料归属。
type profileOwner struct {
	tenant int64 // 企业
	person int64 // 当前根档案
}

// aliases 只认当前仍并入本根的旧档案，已拆开的不再计入。
func (o profileOwner) aliases(ctx context.Context, db *ent.Client) ([]int64, error) {
	return db.HcmPerPerson.Query().Where(person.TenantID(o.tenant), person.CanonicalID(o.person), person.State("MERGED")).
		Order(ent.Asc(person.FieldID)).IDs(ctx)
}

// closeAliases 主档换版时，被并档案的同项旧版在同一时刻停用，历史、原主和密文都不改。
func (a ProfileAdoption) closeAliases(ctx context.Context, tx *ent.Tx) error {
	ids, err := a.aliasProfiles(ctx, tx)
	if err != nil || len(ids) == 0 {
		return err
	}
	n, err := tx.HcmPerProfile.Update().Where(p.TenantID(a.Tenant), p.IDIn(ids...), p.ActiveUntilIsNil()).SetActiveUntil(a.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	// 少关一版就整笔回滚，不留两份现值。
	if n != len(ids) {
		return roles.ErrConflict
	}
	return a.closeUses(ctx, tx, ids...)
}

// aliasProfiles 锁定被并档案仍在用的同项版本，生效时刻不早于本次换版的不能倒着关闭。
func (a ProfileAdoption) aliasProfiles(ctx context.Context, tx *ent.Tx) ([]int64, error) {
	aliases, err := profileOwner{tenant: a.Tenant, person: a.Person}.aliases(ctx, tx.Client())
	if err != nil || len(aliases) == 0 {
		return nil, err
	}
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(a.Tenant), p.PersonIDIn(aliases...), p.FieldCode(a.Field), p.ActiveUntilIsNil()).
		Order(ent.Asc(p.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 按编号顺序返回，供一次批量关闭。
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if !row.ActiveFrom.Before(a.At) {
			return nil, roles.ErrConflict
		}
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// holdsCard 合并时转入主档的整卡仍记原主，只有原主并入本档期间才算同一人的卡。
func (o profileOwner) holdsCard(ctx context.Context, db *ent.Client, owner *int64) (bool, error) {
	if owner == nil || *owner == o.person {
		return owner != nil, nil
	}
	aliases, err := o.aliases(ctx, db)
	return slices.Contains(aliases, *owner), err
}

// mergedRoots 列出各档案历次并入过的主档。拆开后旧用途仍须能按当时的主档判断清除期限。
func mergedRoots(ctx context.Context, tx *ent.Tx, tenant int64, people []int64) (map[int64][]int64, error) {
	rows, err := tx.HcmPerResolution.Query().Where(h.TenantID(tenant), h.Kind("MERGE"), h.OldPersonIDIn(people...), h.NewPersonIDNotNil()).
		Order(ent.Asc(h.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 同一次合并按逐项清单存多行，重复的主档不影响归属判断。
	out := map[int64][]int64{}
	for _, row := range rows {
		out[*row.OldPersonID] = append(out[*row.OldPersonID], *row.NewPersonID)
	}
	return out, nil
}
