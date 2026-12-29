// 锁内状态白名单与本人重认依赖。
package data

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0002Stages 冻结、待到岗和已办结的原单不能被修改。
func TestPERPage0002Stages(t *testing.T) {
	for _, stage := range []string{"FILL", "VERIFY", "RETURNED"} {
		require.True(t, canArrange(stage))
	}
	for _, stage := range []string{"DRAFT", "SUPPLEMENT", "APPROVING", "ARRIVAL", "EMPLOYED", "CANCELLED", "DONE"} {
		require.False(t, canArrange(stage))
	}
}

// TestPERPage0002Position 换岗使本次确认失效，原证件与银行卡核验仍可沿用。
func TestPERPage0002Position(t *testing.T) {
	f := EntryForm{Stage: "RETURNED", Mode: "SELF", Content: FormContent{Truth: 42, EntryRefs: EntryRefs{Offer: 55}}}
	a := per.EntryArrangement{Position: "post1", Start: "2026-12-01"}
	b := a
	b.Position = "post2"
	f.reviseArrangement(a, b)
	require.Equal(t, "SUPPLEMENT", f.Stage)
	require.Zero(t, f.Content.Truth)
	require.Empty(t, f.Content.ReviewFloor)
	require.True(t, f.CompleteReturns(map[string]int64{"arrangement": 55}))
	require.False(t, f.CompleteReturns(map[string]int64{"arrangement": 54}))
}
