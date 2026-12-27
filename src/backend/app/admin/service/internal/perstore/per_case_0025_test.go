// 本人资料跨工作变动与恢复优先级，源单确认不能带到新范围。
package perstore

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0025Shared 在职只能沿用现值，照片可限本单补拍，缺号码须先补正式资料。
func TestPER0025Shared(t *testing.T) {
	k := EntryProfile{Stage: "VERIFY", WasShared: true, Shared: true, Missing: CardPhoto}
	p := k.Reconcile()
	require.True(t, p.ReadOnly)
	require.Equal(t, CardPhoto, p.Collect)
	// 只开放缺失的照片，拒绝夹带正式资料。
	require.False(t, p.AllowChange(CardValue))
	require.True(t, p.AllowChange(CardPhoto))
	require.False(t, p.AllowChange(IDPhoto))
	require.False(t, p.MaySubmit)
	k.Missing = IDValue
	require.Equal(t, "PROFILE_REQUIRED", k.Reconcile().Stage)
	k.Missing = 0
	require.True(t, k.Reconcile().MaySubmit)
	k.CardPending = true
	require.False(t, k.Reconcile().MaySubmit)
}

// TestPER0025Exit 最后工作截止，补交合并原缺项，取消后重开重新填写。
func TestPER0025Exit(t *testing.T) {
	k := EntryProfile{Stage: "VERIFY", WasShared: true, PreviousRequired: PhoneValue}
	for _, phase := range []string{"VERIFY", "RETURNED", "SUPPLEMENT"} {
		k.Stage = phase
		p := k.Reconcile()
		require.Equal(t, "SUPPLEMENT", p.Stage)
		require.Equal(t, PhoneValue|IDPhoto|CardPhoto, p.Collect)
		require.True(t, p.RevokeSession && p.Reconfirm && !p.ReadOnly && !p.MaySubmit)
	}
	// 重开和已送审时不能沿用普通待补步骤。
	k.Stage = "REOPEN"
	require.Equal(t, "FILL", k.Reconcile().Stage)
	k.Stage = "APPROVING"
	require.Equal(t, "RETURN_FIRST", k.Reconcile().Stage)
	k.Stage = "APPROVED"
	require.Equal(t, "BLOCKED", k.Reconcile().Stage)
}

// TestPER0025Recovery 恢复不能抢在已送审入职前，先恢复须重认，先换卡只按现卡。
func TestPER0025Recovery(t *testing.T) {
	k := EntryProfile{Stage: "APPROVING", Recovery: true, CurrentCard: 7}
	require.Equal(t, "HOLD_RECOVERY", k.Reconcile().Stage)
	k.Stage = "APPROVED"
	require.Equal(t, "HOLD_RECOVERY", k.Reconcile().Stage)
	k.Stage = "FILL"
	require.Equal(t, int64(7), k.Reconcile().UseCard)
	k.RecoveryStale = true
	require.Equal(t, "BLOCK_RECOVERY", k.Reconcile().Stage)
	k = EntryProfile{Stage: "VERIFY", Shared: true, Changed: CardValue}
	p := k.Reconcile()
	require.True(t, p.Reconfirm && p.ReadOnly && !p.AllowChange(CardValue))
	require.False(t, p.MaySubmit)
}

// TestPER0025Related 仅核验依赖项失效，替换姓名需要重新核持卡人。
func TestPER0025Related(t *testing.T) {
	k := EntryProfile{Stage: "VERIFY", Shared: true, WasShared: true, Changed: PhoneValue}
	p := k.Reconcile()
	require.Equal(t, PhoneValue, p.Invalidate)
	k.Changed = NameValue
	require.Equal(t, NameValue|IDValue|CardValue, k.Reconcile().Invalidate)
	k.Changed = 0
	k.Disputed = true
	require.False(t, k.Reconcile().MaySubmit)
	k.Stage = "UNKNOWN"
	require.False(t, k.Reconcile().AllowChange(IDValue))
}
