// 在职录入沿用同名核对的已采用资料和已核标识，只在企业锁内确认唯一现档。
package data

import (
	"context"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningDocumentOwner 标记已含证件种类，入职材料未采用之前不能成为号主。
func (q OpeningFactQuery) OpeningDocumentOwner(ctx context.Context, tx *ent.Tx, markers map[string]string) (*ent.HcmPerPerson, error) {
	m := queueMatches{map[string][]int64{}, map[string][]*ent.HcmPerIdentifier{}}
	if err := m.documents(ctx, tx, q.Tenant, slices.Sorted(maps.Keys(markers))); err != nil {
		return nil, err
	}
	hits := map[int64]bool{}
	for marker, kind := range markers {
		// 主标记和兼容标记必须一起查明，不允许任选命中的一人。
		maps.Copy(hits, m.owners(CandidateQuery{Document: kind, Marker: marker}))
	}
	if len(hits) == 0 {
		return nil, nil
	}
	return q.openingRoot(ctx, tx, slices.Sorted(maps.Keys(hits)))
}

// openingRoot 只接受有效根及归向该根的合并旧档，挂空、跨根或循环均终止。
func (q OpeningFactQuery) openingRoot(ctx context.Context, tx *ent.Tx, ids []int64) (*ent.HcmPerPerson, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.IDIn(ids...)).Order(p.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	roots, err := (CandidateQuery{Tenant: q.Tenant}).roots(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	// 别名指向同一现档时不重复计人。
	var owner *ent.HcmPerPerson
	for _, row := range rows {
		root := candidateOwner(row, roots)
		if root == nil || root.State != "ACTIVE" || root.CanonicalID != nil || root.PersonKey == "" || owner != nil && owner.ID != root.ID {
			return nil, roles.ErrConflict
		}
		owner = root
	}
	return owner, nil
}

// OpeningVerified 按当前根及别名核对所有仍有效的证件，原号补缺不能替换证件。
func (q OpeningFactQuery) OpeningVerified(ctx context.Context, tx *ent.Tx, markers map[string]string) (bool, error) {
	ids, err := (ProfileWorkQuery{Tenant: q.Tenant, Person: q.Person}).roots(ctx, tx)
	if err != nil {
		return false, err
	}
	rows, err := tx.HcmPerIdentifier.Query().Where(id.TenantID(q.Tenant), id.PersonIDIn(ids...), id.Kind("VERIFIED"),
		id.ReplacedByIsNil()).Order(id.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return false, err
	}
	return q.verifiedToday(ctx, tx, rows, markers)
}

// verifiedToday 归属只记日期，按登记它的账套当地日期核对，不能直接和办理时刻相比。
func (q OpeningFactQuery) verifiedToday(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerIdentifier, markers map[string]string) (bool, error) {
	books := make([]int64, 0, len(rows))
	for _, row := range rows {
		books = append(books, row.OriginBookID)
	}
	days, err := q.bookDays(ctx, tx, books)
	if err != nil {
		return false, err
	}
	return days.verified(rows, markers)
}

// verified 只复用同种、同号、已生效的核准记录，不能用新行覆盖不同的旧归属。已到期的不算，还没生效的拒绝。
func (s openingDays) verified(rows []*ent.HcmPerIdentifier, markers map[string]string) (bool, error) {
	found := false
	for _, row := range rows {
		started, err := s.current(row.OriginBookID, row.ValidFrom, nil)
		if err != nil {
			return false, err
		}
		if row.ValidUntil != nil && s.days[row.OriginBookID] >= row.ValidUntil.Format(time.DateOnly) {
			continue
		}
		// 一份不符就整组拒绝。
		if !started || row.ProofRef == "" || markers[row.ValueKey] != row.Namespace {
			return false, roles.ErrConflict
		}
		found = true
	}
	return found, nil
}
