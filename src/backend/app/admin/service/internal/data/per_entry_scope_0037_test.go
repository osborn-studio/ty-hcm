// 原单重新拉取时在同一锁内收回已过期的共用依据。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0037LastWorkEnded 最后一份工作已截止，旧共用资料不能直接送审，本人和代录分别补件。
func TestPER0037LastWorkEnded(t *testing.T) {
	t.Run("本人重登重认", selfRetake0037)
	t.Run("代录重采", proxyRetake0037)
}

// proxyRetake0037 代录经办重新填写姓名并重拍两类照片，不能保留旧值。
func proxyRetake0037(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, false)
	f.markShared0037()
	// 锁内发现当前范围与原确认不一致。
	row := f.db.HcmPerDocket.UpdateOne(f.doc).SetFillMode("PROXY").SetStage("VERIFY").ClearWriterRef().SetForm(marshalProfileForm(t, f.form)).SaveX(f.ctx)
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

// selfRetake0037 同一本单的合法副本保留待确认，旧会话须失效，重登后才能补拍。
func selfRetake0037(t *testing.T) {
	f := newUnsealFixture(t)
	// 本人读取已建档人员时须有和正式企业相同的计时控制行。
	f.db.HcmTenantGuard.Create().SetID(f.doc.TenantID).ExecX(f.ctx)
	k := profileMaterialCheck(t, f, false)
	f.markShared0037()
	row := f.db.HcmPerDocket.UpdateOne(f.doc).SetStage("VERIFY").ClearWriterRef().SetForm(marshalProfileForm(t, f.form)).SaveX(f.ctx)
	tx := unsealTx(t, f.db)
	a := tx.HcmPerEntryAccess.Query().OnlyX(f.ctx)
	old := SelfEntry{Row: row, Access: a}
	entry, err := LoadSelfEntry(f.ctx, tx, old.Scope(), k.Operator.At)
	require.NoError(t, err)
	require.True(t, entry.Form.NeedsRetake())
	again, err := entry.StartRetake(f.ctx, tx)
	require.NoError(t, err)
	require.True(t, again)
	// 原入口代次即使知道当前修订也不能沿用。
	_, err = LoadSelfEntry(f.ctx, tx, old.Scope(), k.Operator.At)
	// 入口已变是冲突，不是系统故障。读取可以重新取一次，写入请本人重新核对。
	require.ErrorIs(t, err, roles.ErrConflict)
	require.ErrorIs(t, err, roles.ErrWorkSetChanged)
	old.Access = tx.HcmPerEntryAccess.GetX(f.ctx, a.ID)
	require.Equal(t, a.Epoch+1, old.Access.Epoch)
	next, err := LoadSelfEntry(f.ctx, tx, old.Scope(), k.Operator.At)
	require.NoError(t, err)
	f.checkRetake0037(t, next)
}

// checkRetake0037 本人需重新确认已有姓名，未重拍前即使确认也不能完成补交。
func (f *unsealFixture) checkRetake0037(t *testing.T, e SelfEntry) {
	t.Helper()
	form, name := e.Form, f.form.Fields["name"]
	require.Equal(t, "SUPPLEMENT", form.Stage)
	require.Zero(t, form.Content.Truth)
	require.NotNil(t, e.Row.WriterRef)
	require.Equal(t, e.Writer(), *e.Row.WriterRef)
	require.True(t, form.CanEdit("identity.photo") && form.CanEdit("bank.photo"))
	require.False(t, form.CanEdit("name"))
	require.Equal(t, name, form.Content.Fields["name"])
	require.True(t, form.Content.Returns["name"].ReadOnly)
	require.Equal(t, name.Edition, form.Content.Returns["name"].Edition)
	require.False(t, form.CompleteReturns(nil))
	require.False(t, form.CompleteReturns(map[string]int64{"name": name.Edition}))
	require.False(t, form.NeedsRetake())
}
