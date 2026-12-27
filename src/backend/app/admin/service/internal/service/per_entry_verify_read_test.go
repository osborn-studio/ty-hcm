// 核验状态投影只按已落库结论输出，未核项必须显示为待核。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
)

// verifyStateFixture 合成一条已核一项、未核多项的代录原单。
func verifyStateFixture() directory.VerifyState {
	at := time.Date(2028, 2, 24, 3, 4, 5, 0, time.UTC)
	return directory.VerifyState{Case: 7, Revision: 11, Epoch: 2, Stage: "VERIFY", Mode: "PROXY", Version: 5,
		Start: "2028-02-24", Registration: true, DuplicateClear: true,
		Owner:       directory.VerifyOwner{Member: 3, Binding: 4, Epoch: 6, Actor: "clerk"},
		Generations: map[string]int32{"name": 1, "phone": 2},
		Results:     []directory.VerifyConclusion{{Item: "phone", Generation: 2, Pass: true, Proof: 9, Actor: "clerk", Member: 3, Binding: 4, At: at}},
		Person:      directory.VerifyPerson{Response: "DISPUTED", Disputed: []string{"phone"}}}
}

// TestPER0036VerifyView 投影不得泄漏资料值，且以固定顺序给出逐项状态。
func TestPER0036VerifyView(t *testing.T) {
	v := verificationView(verifyStateFixture())
	require.Equal(t, "7", v.GetTarget().GetCaseId())
	require.Equal(t, "11", v.GetTarget().GetRevisionId())
	require.Equal(t, "5", v.GetTarget().GetVersion())
	require.Equal(t, "2", v.GetTarget().GetFillEpoch())
	require.Equal(t, "VERIFY", v.GetStage())
	require.Equal(t, "PROXY", v.GetMode())
	require.Equal(t, "本人说有误", v.GetConfirmation())
	require.Equal(t, "CHECK", v.GetDispute())
	// 必核项顺序固定，已交登记表才出现该项。
	keys := make([]string, 0, len(v.GetItems()))
	for _, item := range v.GetItems() {
		keys = append(keys, item.GetItem())
	}
	require.Equal(t, "name", keys[0])
	require.Equal(t, "registration", keys[len(keys)-1])
}

// TestPER0036VerifyItemState 已核项给结论时刻，未核项必须待核且无结论。
func TestPER0036VerifyItemState(t *testing.T) {
	v := verificationView(verifyStateFixture())
	var phone, name bool
	// 已核项给结论和时刻，未核项不得带任何结论痕迹。
	for _, item := range v.GetItems() {
		switch item.GetItem() {
		case "phone":
			phone = true
			require.Equal(t, int32(2), item.GetGeneration())
			require.Equal(t, "PASSED", item.GetState())
			require.Equal(t, "CONFIRMED", item.GetVerdict())
			require.Equal(t, "2028-02-24T03:04:05Z", item.GetDecidedAt())
		// 未核项不得沿用旧的通过结论或时刻。
		case "name":
			name = true
			require.Equal(t, "PENDING", item.GetState())
			require.Empty(t, item.GetVerdict())
			require.Empty(t, item.GetDecidedAt())
		}
	}
	// 两项都必须出现在视图里，缺一项说明必核清单被缩短。
	require.True(t, phone)
	require.True(t, name)
}

// TestPER0036VerifyConfirmed 本人确认按资料版显示，不做本地推断。
func TestPER0036VerifyConfirmed(t *testing.T) {
	st := verifyStateFixture()
	st.Person = directory.VerifyPerson{Response: "CONFIRMED", Accepted: 5}
	require.Equal(t, "本人已确认", confirmationLabel(st))
	require.Empty(t, disputeState(st.Person))
	st.Person = directory.VerifyPerson{Response: "UPHELD"}
	require.Equal(t, "本人说有误", confirmationLabel(st))
	require.Equal(t, "ACCEPT", disputeState(st.Person))
}
