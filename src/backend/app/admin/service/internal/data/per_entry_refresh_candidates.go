// 同一企业中的多个原单按姓名、证件类型和核准标记分组，共用一次档案与归并读取。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// batchNameCandidates 按原号有序装入人员及现根，批量补入旧件状态和现行工作。
func (r SecretRepo) batchNameCandidates(ctx context.Context, tx *ent.Tx, queries map[int64]CandidateQuery, at time.Time) (map[int64][]perstore.Candidate, error) {
	b := NameQueueFacts{Store: r, At: at, Queries: queries, Groups: map[int64][]perstore.Candidate{}, refresh: true}
	if err := b.match(ctx, tx); err != nil {
		return nil, err
	}
	return b.Groups, nil
}

// refreshGroup 重算入职命中，姓名不同的证件强命中同样保留，悬空归属阻断。
func (b *NameQueueFacts) refreshGroup(rev int64, cands []perstore.Candidate, owners map[int64]bool) error {
	for _, v := range cands {
		v.Strong = owners[v.ID]
		if v.Strong || b.People[v.ID].DisplayName == b.Queries[rev].Name {
			b.Groups[rev] = append(b.Groups[rev], v)
			delete(owners, v.ID)
		}
	}
	if len(owners) != 0 {
		return roles.ErrConflict
	}
	return nil
}
