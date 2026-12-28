// 提交后新增同名必须让送审退回，不允许拿旧空组证据直接放行。
package server_test

import (
	"testing"
)

// TestPER0037NewSameNameBlocks 查重后出现同名，预览须 409 并要求重新核对。
func TestPER0037NewSameNameBlocks(t *testing.T) {
	x := startFormal0037(t)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	x.db.Client.HcmPerPerson.Create().SetTenantID(row.TenantID).SetOriginBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetPersonKey("b45-late-same-name").SetProofRef("b45-late").SetPersonNo("P0043LATE").SetDisplayName(x.person.Name).SetState("ACTIVE").ExecX(x.ctx)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
}
