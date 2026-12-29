// 本人只改开户行或卡号时，整套旧卡核验结论都必须失效。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERSelfPairRecheck 对两种单项掩码分别核实旧卡结论和不相关的电话核验。
func TestPERSelfPairRecheck(t *testing.T) {
	for _, key := range []string{"bank.name", "bank.number"} {
		t.Run(key, func(t *testing.T) { checkCardRecheck(t, key) })
	}
}

// checkCardRecheck 旧核验保留原始记录，仅切换为失效状态。
func checkCardRecheck(t *testing.T, key string) {
	ctx, c, write := formFixture(t)
	// 通用填写夹具未开放银行卡，本例只授予这一对字段。
	allowed, err := entryWritable([]string{"bank.name", "bank.number"})
	require.NoError(t, err)
	c.HcmPerDocket.UpdateOne(c.HcmPerDocket.Query().OnlyX(ctx)).SetAllowedFields(allowed).ExecX(ctx)
	q := reviewCommand(ctx, c)
	want := map[string]string{"bank.name": "INVALID", "bank.number": "INVALID", "bank.photo": "INVALID", "bank.holder": "INVALID", "phone": "PASSED"}
	for item := range want {
		c.HcmPerReview.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRevisionID(q.Target.Revision).
			SetKind("FIELD").SetGeneration(1).SetObjectKey(item).SetState("PASSED").SetBasisDigest(q.Digest).
			SetActorKey(q.Actor).SetMemberID(q.Member).SetBindingID(q.Binding).SetCommandID(q.Command).ExecX(ctx)
	}
	// 覆盖实际保存入口的按项失效逻辑，未修改的电话仍可沿用。
	write.Values = map[string]int64{key: 501}
	require.NoError(t, formTx(ctx, c, write))
	got := map[string]string{}
	for _, row := range c.HcmPerReview.Query().AllX(ctx) {
		got[row.ObjectKey] = row.State
	}
	require.Equal(t, want, got)
}
