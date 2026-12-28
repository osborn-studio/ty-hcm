// 原单重新拉取时在同一锁内收回已过期的共用依据。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0037LastWorkEnded 最后一份工作已截止，旧共用资料不能直接送审，须回到本人重拍重填。
func TestPER0037LastWorkEnded(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, false)
	f.markShared0037()
	// 锁内发现当前范围与原确认不一致。
	row := f.db.HcmPerDocket.UpdateOne(f.doc).SetStage("VERIFY").ClearWriterRef().SetForm(marshalProfileForm(t, f.form)).SaveX(f.ctx)
	tx := unsealTx(t, f.db)
	form, err := EntryFormForDocket(f.ctx, tx, row, k.Operator.At)
	require.NoError(t, err)
	require.Equal(t, "SUPPLEMENT", form.Stage)
	require.Zero(t, form.Content.Truth)
	require.NotNil(t, row.WriterRef)
	require.NotEmpty(t, *row.WriterRef)
	require.True(t, form.CanEdit("identity.photo") && form.CanEdit("bank.photo") && form.CanEdit("name"))
	require.Zero(t, form.Content.Fields["name"].Ref)
	require.False(t, form.CompleteReturns(nil))
	// 重读不能再撤销已经补交的版本。
	again, err := EntryFormForDocket(f.ctx, tx, row, k.Operator.At)
	require.NoError(t, err)
	require.Equal(t, form.Target, again.Target)
}

// markShared0037 建立上次确认有效的共享字段。
func (f *unsealFixture) markShared0037() {
	v := f.form.Fields["name"]
	v.Source = "SHARED"
	f.form.Fields["name"] = v
	f.form.Truth = 55
	f.db.HcmPerEntryAccess.Update().SetDedicated(false).SaveX(f.ctx)
}
