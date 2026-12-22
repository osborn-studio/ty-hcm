// 仅权威成功时同时登记原批准行、采用结果和回执。
package directory

import "go-wind-admin/app/admin/service/internal/flow"

// adoptSource 原号回查查实成功时也遵守人事防重约束。
func (t *entryExecution) adoptSource(next flow.Execution) error {
	if next.State != "APPLIED" {
		return nil
	}
	if err := t.closeClaim("APPLIED"); err != nil {
		return err
	}
	r, p := t.row, t.body
	return t.Tx.HcmPerEffect.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).
		SetSourceSystem(p.SourceSystem).SetSourceKind(t.sourceKind()).SetSourceKey(t.claimKey()).SetSourceVersion(p.Version).
		SetDigest(t.claimDigest()).SetExecutionID(t.execution.ID).SetResultRef(next.ResultRef).SetAppliedAt(t.Now).Exec(t.ctx)
}
