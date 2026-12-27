// 本人提交时按已核姓名证件查重并留当前代证据，送审只读复核。
package server_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// TestPER0037NameSetOnSubmit 无人同名也须在提交事务写当前代空组证据。
func TestPER0037NameSetOnSubmit(t *testing.T) {
	// 从正式配置、发单到本人提交，均走真实事务。
	x := startFormal0037(t)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	// 提交后原单停在核验步骤，证据必须已按当前代写入。
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	require.Equal(t, "VERIFY", row.Stage)
	ev := nameSetEvidence0037(x, row)
	var group struct {
		Source  string            `json:"Source"`
		Version int64             `json:"Version"`
		Members []json.RawMessage `json:"Members"`
	}
	require.NoError(t, json.Unmarshal(ev.Basis, &group))
	require.Empty(t, group.Members)
	require.NotEmpty(t, group.Source)
	require.Positive(t, group.Version)
	require.Equal(t, v.d.MatchEpoch, row.MatchEpoch)
}

// nameSetEvidence0037 按当前代读取本单唯一证据，缺失或多条都失败。
func nameSetEvidence0037(x *formal0037, row *ent.HcmPerDocket) *ent.HcmPerEvidence {
	return x.db.Client.HcmPerEvidence.Query().Where(
		hcmperevidence.TenantID(row.TenantID), hcmperevidence.BookID(row.BookID),
		hcmperevidence.RevisionID(row.RevisionID), hcmperevidence.EventKey("NAME_SET"),
		hcmperevidence.Edition(row.MatchEpoch)).OnlyX(x.ctx)
}
