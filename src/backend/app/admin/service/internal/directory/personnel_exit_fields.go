// 原因码和密封说明是独立字段，处理资格不自动包含任一字段的查看权。
package directory

import (
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"maps"
)

// projectExitReason 只为本次实际动作核可读字段，缺版或权限不足仍可办理但不返回原因。
func (t *approvalTicket) projectExitReason(q policy.Request) {
	t.showExitReason = false
	if t.owners == nil || t.me == nil || q.Member != int64(t.me.MembershipID) {
		return
	}
	d := t.owners.docket
	q.Fields = maps.Clone(q.Fields)
	q.Fields["exitReason"] = "read"
	if !t.storePermit(t.me, q, t.body.Store) {
		return
	}
	// 只核当前公司的独立店或沿用版，不从其他角色拼接字段权限。
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return
	}
	version, ok := versions.Resolve(d.CompanyKey, d.OrgID)
	t.showExitReason = ok && version.Matrix.Allows("handle", "exitReason", false)
}
