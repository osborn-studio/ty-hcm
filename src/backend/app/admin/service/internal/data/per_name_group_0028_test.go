// 首次派发、接手和详情使用同一候选集合口径，姓名旧号不能截断回避链。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0028GroupParity 接手下一代与相同经办的详情重建结果一致，保留完整归并链。
func TestPER0028GroupParity(t *testing.T) {
	old := ent.HcmPerDocket{TenantID: 1, BookID: 2, RevisionID: 7, MatchEpoch: 3, OwnerBindingID: 9, SubjectKey: "self", BasisDigest: "basis"}
	aliases := map[string]string{"former": "past", "past": "maker", "unrelated": "elsewhere"}
	op := perstore.Takeover{Docket: &old, Next: flow.Actor{BindingID: 11, PersonKey: "next"}, Aliases: aliases, Parties: perstore.Parties{Handlers: []string{"former", "former"}}}
	rows := []perstore.Candidate{{ID: 4, Root: 4, Version: 1, RootVersion: 1, Person: "person", Owner: "person", Photo: "NEVER"}}
	got := takeoverSet(&op, rows)
	// 对照已经生效的新代详情，不借用接手前的绑定、代次或无关别名。
	current := old
	current.MatchEpoch, current.OwnerBindingID = 4, 11
	want := perstore.FreezeNameGroup(&current, rows, []string{"next", "former", "next"}, aliases)
	require.NotEmpty(t, got.Digest())
	require.Equal(t, want.Digest(), got.Digest())
	require.Equal(t, "maker", perstore.PolicyPerson("former", got.Aliases))
	// 名单适配器也要保留同一旧号的完整归并链。
	require.Equal(t, got.Aliases, takeoverAliases([]string{"former"}, aliases))
	require.NotContains(t, got.Aliases, "unrelated")
	require.Equal(t, int64(3), old.MatchEpoch)
	require.Equal(t, int64(9), old.OwnerBindingID)
}
