// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"testing"
)

// TestPER0035IssuedHTTP 两个公司的已办成单都只读对应工作主号。
func TestPER0035IssuedHTTP(t *testing.T) {
	x := startFormal0037(t)
	var person int64
	for _, company := range []string{"co1", "co2"} {
		x.prepareApplicant0037(t, formalApplicant0037{Company: company, Existing: person})
		v, ap := x.approve0037(t, x.register0037(t))
		person = x.arrive0037(t, v, ap).PersonID
		view := v.selfRead0037(t, x.relogin0035(t, v))
		require.Equal(t, "COMPLETED", view["stage"])
		require.Empty(t, view["actions"])
		use := x.db.Client.HcmPerStaffUse.Query().Where(hcmperstaffuse.RevisionID(v.d.RevisionID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.CompanyKey(company)).OnlyX(v.ctx)
		require.Equal(t, x.db.Client.HcmPerStaffOwner.GetX(v.ctx, use.OwnerID).StaffNo, view["staff"])
	}
}
