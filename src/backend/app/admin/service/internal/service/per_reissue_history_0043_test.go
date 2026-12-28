// 重开必须区分唯一未到凭据、失效历史与仍在途或已经到岗的事实。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
)

// TestPER0043ReissueOpenFacts 原单、核实版本及关闭命令均不能串用。
func TestPER0043ReissueOpenFacts(t *testing.T) {
	r := reissueRepo{work: &directory.ReissueWork{Doc: &ent.HcmPerDocket{RevisionID: 4}}}
	cmd := &ent.HcmPerDecision{RevisionID: 4, CommandID: 7, Kind: "NO_SHOW"}
	noShow := &ent.HcmPerArrival{ID: 6, RevisionID: 4, Kind: "NO_SHOW", CommandID: 7}
	issue := &ent.HcmPerArrival{ID: 1, RevisionID: 4, Kind: "OBJECTION", EpisodeKey: "issue", FactNo: 1}
	invalid := &ent.HcmPerArrival{ID: 2, RevisionID: 4, Kind: "INVALID", PriorID: &issue.ID, EpisodeKey: "issue", FactNo: 2}
	report := &ent.HcmPerArrival{ID: 3, RevisionID: 4, Kind: "REPORT"}
	// 不能凭另一版失效记录、另一命令或重复的未到记录重开。
	wrong := *invalid
	wrong.RevisionID++
	other := *noShow
	other.CommandID++
	for _, rows := range [][]*ent.HcmPerArrival{{issue, noShow}, {issue, &wrong, noShow}, {report, noShow}, {noShow, noShow}, {&other}, {invalid, noShow}} {
		require.Error(t, r.absence(&ReissueScope{}, cmd, rows))
	}
	require.NoError(t, r.absence(&ReissueScope{}, cmd, []*ent.HcmPerArrival{issue, noShow, invalid}))
}
