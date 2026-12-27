// 证件更正只在核准采用后计入人员身份，历史标记需要有采用依据。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// TestPER0028PendingMarker 两次申请只有后一次真正采用，前一次的号码不能成为强匹配。
func TestPER0028PendingMarker(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "PASSPORT", Value: "B0028123", Reason: "合成证件待核"}
	_, err := f.save26(in)
	require.NoError(t, err)
	marker, err := f.m.Store.Keys.DocumentMarker(in.Kind, []byte(in.Value))
	require.NoError(t, err)
	require.Empty(t, f.candidates26(t, "另一姓名", marker))
	// 退回后以另一证件单独送审，已退回原材料仍留档。
	rev := f.revision(t, "company", "identity")
	f.a.Revision = &rev
	f.a.Command = f.command("changed", "operator")
	f.m.Use.Command = f.a.Command
	in.Value = "B0028567"
	_, err = f.save26(in)
	require.NoError(t, err)
	f.install26(t)
	require.Empty(t, f.candidates26(t, "另一姓名", marker))
	f.match26(t, in)
}

// verifiedOwner26 提供真实迁入登记的独立归属依据，不靠申请记录证明证件已采用。
func (f correction26) verifiedOwner26(t *testing.T, p *ent.HcmPerPerson, in service.Correction) {
	t.Helper()
	marker, err := f.m.Store.Keys.DocumentMarker(in.Kind, []byte(in.Value))
	require.NoError(t, err)
	f.db.Client.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetPersonID(p.ID).SetOriginBookID(p.OriginBookID).
		SetRevisionID(p.RevisionID).SetKind("VERIFIED").SetNamespace(in.Kind).SetValueKey(marker).SetSourceKey("verified-old").
		SetProofRef("confirmed").SetValidFrom(f.a.At).ExecX(f.ctx)
}
