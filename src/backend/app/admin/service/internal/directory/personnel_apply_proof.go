// 冻结每组关联的原始版本，跨组只批量加载一次。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// applyProof 对同一键的多个有效版本拒绝取任意一个。
type applyProof map[string]*ent.HcmPerPolicy

// proofs 仅核对在本批次出现的受控原件。
func (x *importSession) proofs(groups []perfile.Group) (applyProof, error) {
	keys := make([]string, 0, len(groups))
	for _, g := range groups {
		keys = append(keys, groupOrigin(g).Values["来源键"])
	}
	day := x.validToday()
	rows, err := x.Tx.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(x.access.q.Tenant),
		hcmperpolicy.Kind("APPROVAL"), perstore.PolicyForUse(), hcmperpolicy.PolicyKeyIn(keys...), hcmperpolicy.ValidFromLTE(day),
		// 企业内匹配的批准依据必须仍在有效期内。
		hcmperpolicy.Or(hcmperpolicy.ValidUntilIsNil(), hcmperpolicy.ValidUntilGT(day))).ForShare().All(x.ctx)
	if err != nil {
		return nil, err
	}
	return approvalIndex(rows), nil
}

// approvalIndex 多版或缺原件均不得进入确认。
func approvalIndex(rows []*ent.HcmPerPolicy) applyProof {
	out := applyProof{}
	for _, row := range rows {
		if _, ok := out[row.PolicyKey]; ok {
			out[row.PolicyKey] = nil
		} else {
			out[row.PolicyKey] = row
		}
	}
	return out
}

// groupOrigin 同人入职以人员表为主行，历史以核准行为主。
func groupOrigin(g perfile.Group) perfile.Row {
	primary := g.Rows[0]
	for _, r := range g.Rows {
		if r.Tab == "人员" {
			return r
		}
		if r.Values["来源键"] < primary.Values["来源键"] {
			primary = r
		}
	}
	return primary
}

// seal 组摘要不受工作表排列、文件格式和批次请求号影响。
func (p applyProof) seal(g perfile.Group) (string, bool) {
	v := groupOrigin(g).Values
	a := p[v["来源键"]]
	if a == nil || a.ApprovalRef == "" || fmt.Sprint(a.RevisionNo) != v["来源版本"] {
		return g.Digest, false
	}
	return orgDigest(g.Digest, a.ID, a.RevisionNo, a.Digest, a.ApprovalRef), true
}
