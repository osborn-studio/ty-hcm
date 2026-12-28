// P51、P53 多项核验可以要求重拍同一份照片，核验及原因必须各自保留。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"testing"
)

// TestPER0025SamePhoto 一次退回两份原件上的四项问题，员工各补交一次，系统按依赖重新核验。
func TestPER0025SamePhoto(t *testing.T) {
	f, m, _ := fillingPair25(t)
	keys := []string{"identity.photo", "identity.expiry", "bank.photo", "bank.holder"}
	f.returnKeys25(t, m.Store, keys)
	form := f.reload25(t, m.Write)
	require.Equal(t, "SUPPLEMENT", form.Stage)
	require.ElementsMatch(t, []string{"bank.photo", "identity.photo"}, form.Allowed)
	require.Len(t, form.Content.Returns, 2)
	f.photoReasons25(t, keys, "RETURNED")
	// 身份证只需补拍一次，银行卡相关意见保持待补状态。
	f.attach25(t, m, "ID_BOTH")
	f.photoReasons25(t, keys[:2], "INVALID")
	f.photoReasons25(t, keys[2:], "RETURNED")
	f.attach25(t, m, "BANK_CARD")
	f.photoReasons25(t, keys, "INVALID")
	require.True(t, f.reload25(t, m.Write).CompleteReturns(nil))
	verifyEntryGuard(t, f.db)
}

// photoReasons25 一项结论和独立理由对应一行，作废后仍能按原单回查。
func (f entryGuard) photoReasons25(t *testing.T, keys []string, state string) {
	t.Helper()
	rows := f.db.Client.HcmPerReview.Query().Where(r.Kind("FIELD"), r.ObjectKeyIn(keys...)).AllX(f.ctx)
	require.Len(t, rows, len(keys))
	reasons := map[int64]bool{}
	for _, row := range rows {
		require.Equal(t, state, row.State)
		require.NotNil(t, row.ReasonRef)
		require.Positive(t, *row.ReasonRef)
		reasons[*row.ReasonRef] = true
	}
	require.Len(t, reasons, len(keys))
}

// attach25 本人对单个待补原件上传一次，使用最新办理版保存。
func (f entryGuard) attach25(t *testing.T, m data.EntryMaterials, category string) {
	t.Helper()
	m.Command = f.selfMaterialCommand25("photo", m.Write)
	m.Write.Target = f.review().Target
	m.Write.Truth, m.Write.Submit = 0, false
	p, _ := f.upload25(t, m, category)
	_, err := m.Attach(f.ctx, p, category)
	require.NoError(t, err)
}
