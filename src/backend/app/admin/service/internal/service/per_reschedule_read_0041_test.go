// 改期读侧只投影锁内核验现况，不推断证件到期日。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPER0041VerifyProjection 原结论依据原入职日，已过期通过仍须按新日重核。
func TestPER0041VerifyProjection(t *testing.T) {
	at := time.Date(2028, 2, 24, 4, 0, 0, 0, time.UTC)
	st := directory.VerifyState{Stage: "ARRIVAL", Mode: "SELF", Version: 7, Start: "2028-02-24", DuplicateClear: true,
		Owner:       directory.VerifyOwner{Member: 2, Binding: 3, Epoch: 4, Actor: "clerk"},
		Generations: map[string]int32{"identity.expiry": 5},
		Results:     []directory.VerifyConclusion{{Item: "identity.expiry", Generation: 5, Pass: true, Verdict: "EXPIRED", State: "PASSED", Proof: 9, Actor: "reviewer", Member: 8, Binding: 9, Epoch: 2, At: at}}}
	got := rescheduleVerification(st, "authority")
	require.Equal(t, int64(7), got.Version)
	require.Equal(t, ExpiryCheck{State: "EXPIRED", Basis: "2028-02-24"}, got.Expiry)
	require.Equal(t, int32(5), got.Results["identity.expiry"].Generation)
	require.True(t, got.Results["identity.expiry"].Pass)
	require.Equal(t, "reviewer", got.Results["identity.expiry"].SeenBy.Actor)
	require.True(t, got.DuplicateClear)
}

// TestPER0041ExplicitExpiry 逐项通过只说明核验完成，不能代替有效期结论。
func TestPER0041ExplicitExpiry(t *testing.T) {
	st := directory.VerifyState{Start: "2028-02-24", Results: []directory.VerifyConclusion{{Item: "identity.expiry", Pass: true, Verdict: "CONFIRMED"}}}
	require.Empty(t, rescheduleExpiry(st))
	st.Results[0].PhotoState = "EXPIRED"
	require.Equal(t, "EXPIRED", rescheduleExpiry(st).State)
}
