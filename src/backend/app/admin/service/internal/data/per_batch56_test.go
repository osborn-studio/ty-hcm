// 离职七项人工交接按原系统事项更正，不能凭空新增下游任务。
package data

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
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

// TestPER56RecordKept 姓名和用工安排属于办理记录，期满只清证卡，不从列表消失。期限未明的仍不显示。
func TestPER56RecordKept(t *testing.T) {
	mode, k := readPolicy{optional: true}, PurgeUse{1, 1, 1}
	for item, kept := range map[string]bool{"NAME": true, "OFFER": true, "ID": false, "PHONE": false} {
		scopes := map[SecretLink]per.PurgeScope{{Tenant: 1, ID: 1, Item: item}: {}}
		// 每种判定都用新的用途行，避免前一次改过的截止影响后一次。
		read := func(d PurgeDecision) []*ent.HcmPerRetention {
			past := time.Now().Add(-time.Hour)
			rows := []*ent.HcmPerRetention{{ID: 1, TenantID: 1, SecretID: 1, Version: 1, State: "OPEN", DueAt: &past}}
			items, err := mode.readableUses(rows, scopes, map[PurgeUse]PurgeDecision{k: d})
			require.NoError(t, err)
			return items
		}
		require.Equal(t, kept, len(read(PurgeExpired)) == 1, item)
		require.Empty(t, read(PurgePending), item)
	}
}
