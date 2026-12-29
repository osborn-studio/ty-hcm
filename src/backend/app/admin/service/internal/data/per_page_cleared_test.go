// 已清除的获权资料只返回日期，不解封也不退回其他版本。
package data

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPERPage0003Cleared 缺权项不暴露清除状态。
func TestPERPage0003Cleared(t *testing.T) {
	f := newUnsealFixture(t)
	q := f.query([]string{"name", "phone", "identity.number"}, []string{"name", "identity.number"})
	id := f.form.Fields["identity.number"].Ref
	when := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	f.db.HcmPerSecret.UpdateOneID(id).SetPurgedAt(when).ClearCipher().SetEraseState("PURGED").ExecX(f.ctx)
	tx := unsealTx(t, f.db)
	dates, err := q.ExcludeCleared(f.ctx, tx)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"identity.number": "2026-11-02"}, dates)
	require.Equal(t, []string{"name"}, q.Allowed)
	values, err := (EntryUnseal{f.repo}).Read(f.ctx, tx, q)
	require.NoError(t, err)
	require.NotContains(t, values, "identity.number")
}
