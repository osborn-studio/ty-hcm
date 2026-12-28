// 在办入职单同批重建查重条件，按业务根和原单分别装配经办链及候选全集。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryRefreshSets 仅供在企业锁内重查尚未建档的入职原单，已建档的共享值不在本批。
func (r SecretRepo) EntryRefreshSets(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket, at time.Time) (map[int64]perstore.CandidateSet, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	if err := validateRefreshSources(ctx, tx, docs); err != nil {
		return nil, err
	}
	queries, err := r.refreshQueries(ctx, tx, docs)
	if err != nil {
		return nil, err
	}
	// 密文校验全部通过后，再按姓名和证件标记批量查档。
	matches, err := r.batchNameCandidates(ctx, tx, queries, at)
	if err != nil {
		return nil, err
	}
	return freezeRefreshSets(ctx, tx, docs, matches)
}

// freezeRefreshSets 归并关系和经办链每批只取一次。
func freezeRefreshSets(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket, matches map[int64][]perstore.Candidate) (map[int64]perstore.CandidateSet, error) {
	aliases, err := tenantAliases(ctx, tx, docs[0].TenantID)
	if err != nil {
		return nil, err
	}
	handlers, err := perstore.NameHandlers(ctx, tx, docs)
	if err != nil {
		return nil, err
	}
	// 只共用读取结果，各原单的冻结依据仍然独立。
	sets := map[int64]perstore.CandidateSet{}
	for _, d := range docs {
		set := perstore.FreezeNameGroup(d, matches[d.ID], handlers[d.RootCaseID], aliases)
		if set.Digest() == "" {
			return nil, roles.ErrConflict
		}
		sets[d.ID] = set
	}
	return sets, nil
}

// refreshQueries 按本单、密文、用途三重定位，缺一项即停止，不跳过读取失败的原单。
func (r SecretRepo) refreshQueries(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (map[int64]CandidateQuery, error) {
	var links []SecretLink
	pairs := make([]entryPair, 0, len(docs))
	for _, d := range docs {
		if !r.nameKeysReady(d) || d.Kind != "ENTRY" || d.PersonID != nil {
			return nil, ErrPERDependency
		}
		pair, err := entryCandidatePair(d)
		if err != nil {
			return nil, err
		}
		links = append(links, pair.name.Value, pair.id.Value)
		pairs = append(pairs, pair)
	}
	return r.readNamePairs(ctx, tx, pairs, links)
}

// readNamePairs 一次锁定本批密文和历史用途，按密文号顺序取锁。
func (r SecretRepo) readNamePairs(ctx context.Context, tx *ent.Tx, pairs []entryPair, links []SecretLink) (map[int64]CandidateQuery, error) {
	rows, err := lockRefreshSecrets(ctx, tx, pairs[0].row.TenantID, links)
	if err != nil {
		return nil, err
	}
	uses, err := r.Uses.readable(ctx, tx, links)
	if err != nil {
		return nil, err
	}
	// 预载的原件不能跨登记借用，密文仅在本次查重期间解封。
	secrets := mapSecrets(rows)
	result := map[int64]CandidateQuery{}
	for _, pair := range pairs {
		if err = pair.verifyUses(tx, uses); err != nil {
			return nil, err
		}
		result[pair.row.ID], err = pair.batchQuery(r, secrets)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// lockRefreshSecrets 按主键顺序锁定本批全部仍可读的原件。
func lockRefreshSecrets(ctx context.Context, tx *ent.Tx, tenant int64, links []SecretLink) ([]*ent.HcmPerSecret, error) {
	ids := make([]int64, 0, len(links))
	for _, v := range links {
		ids = append(ids, v.ID)
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.EraseState("OPEN"), s.PurgedAtIsNil(), s.EraseEpoch(0), s.CipherNotNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, errSecret
	}
	return rows, nil
}

// batchQuery 核对本单归属后交回单件路径校验证件标记和姓名密文。
func (p entryPair) batchQuery(r SecretRepo, secrets map[int64]*ent.HcmPerSecret) (CandidateQuery, error) {
	rows := []*ent.HcmPerSecret{secrets[p.name.Value.ID], secrets[p.id.Value.ID]}
	for _, v := range rows {
		if v == nil || v.CaseID == nil || *v.CaseID != p.row.CaseID {
			return CandidateQuery{}, errSecret
		}
	}
	return p.query(r, rows)
}

// validateRefreshSources 按修订批量复核来源唯一性，不能在同一修订有两个可核来源时任选入职单。
func validateRefreshSources(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) error {
	ids := make([]int64, 0, len(docs))
	for _, d := range docs {
		ids = append(ids, d.RevisionID)
	}
	rows, err := tx.HcmPerDocket.Query().Where(dk.TenantID(docs[0].TenantID), dk.RevisionIDIn(ids...)).
		Select(dk.FieldID, dk.FieldRevisionID, dk.FieldKind, dk.FieldBookID).Order(dk.ByID()).All(ctx)
	if err != nil {
		return err
	}
	groups := map[int64][]*ent.HcmPerDocket{}
	for _, v := range rows {
		groups[v.RevisionID] = append(groups[v.RevisionID], v)
	}
	// 与原件查看、提交结论共用注册表，缺失、歧义或错账套均停止。
	for _, d := range docs {
		_, src, err := selectNameSource(groups[d.RevisionID])
		if err != nil || src.ID != d.ID || src.BookID != d.BookID {
			return roles.ErrConflict
		}
	}
	return nil
}
