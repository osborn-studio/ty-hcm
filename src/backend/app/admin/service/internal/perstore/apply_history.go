// 历史资料的原批准记录须同时绑定原件内容、来源、账套及门店。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	policy "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// historyApproval 仅用于历史复核，不能充当入职身份核验。
type historyApproval struct {
	Book    string `json:"bookId"`
	Store   string `json:"store"`
	Company string `json:"company"`
	Source  string `json:"source"`
	Sum     string `json:"historyDigest"`
}

// HistorySource 使用批准依据和原内容摘要再次校验签认。
func (q Lookup) HistorySource(ctx context.Context, db *ent.Client, basis HistoryProof) (string, error) {
	p, err := q.approvedPolicy(ctx, db, policyScope{q.Tenant, "APPROVAL", q.Key}, policy.StateIn("LEGACY", "CONFIRMED"))
	if err != nil {
		return "", err
	}
	var spec historyApproval
	if decode(p.Spec, &spec) != nil || p.RevisionNo != q.Version || p.ApprovalRef != basis.Reference || p.ID != basis.Policy {
		return "", roles.ErrConflict
	}
	// 只有完整授权范围和历史摘要吻合时才返回公司。
	if spec.Book != fmt.Sprint(q.Book) || spec.Store != q.Store || spec.Source != basis.Source || spec.Sum != basis.Digest || !keys(spec.Company) {
		return "", roles.ErrConflict
	}
	return spec.Company, nil
}

// HistoryProof 引用固定的原批准行，不能由同名新行替代。
type HistoryProof struct {
	Policy                    int64
	Source, Reference, Digest string
}
