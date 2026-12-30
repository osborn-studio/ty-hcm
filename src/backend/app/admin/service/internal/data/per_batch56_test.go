// 离职七项人工交接按原系统事项更正，不能凭空新增下游任务。
package data

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER56Correction 系统交接项可按既有工作追加人工更正。
func TestPER56Correction(t *testing.T) {
	q := FollowupRequest{EmploymentID: 1, Change: &FollowupChange{Prior: 2}}
	for _, kind := range []string{"SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "SECONDMENT"} {
		q.Source.Kind = kind
		require.True(t, q.validKind(), kind)
		q.Target = "外部"
		require.False(t, q.validKind(), kind)
		q.Target = ""
	}
	q.Change = nil
	require.False(t, q.validKind())
}

// TestPER56ReadPolicy 列表可省略到期件，期限判定失效必须报错。
func TestPER56ReadPolicy(t *testing.T) {
	mode := readPolicy{optional: true}
	rows := []*ent.HcmPerRetention{{ID: 1, TenantID: 1, SecretID: 1, Version: 1, State: "OPEN"}}
	scopes := map[SecretLink]per.PurgeScope{{Tenant: 1, ID: 1}: {}}
	decisions := map[PurgeUse]PurgeDecision{{1, 1, 1}: PurgeExpired}
	items, err := mode.readableUses(rows, scopes, decisions)
	require.NoError(t, err)
	require.Empty(t, items)
	_, err = (readPolicy{}).readableUses(rows, scopes, decisions)
	require.Error(t, err)
	decisions[PurgeUse{1, 1, 1}] = PurgePending + 1
	_, err = mode.readableUses(rows, scopes, decisions)
	require.Error(t, err)
}
