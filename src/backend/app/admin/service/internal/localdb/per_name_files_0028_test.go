// 任务原件清单沿用逐件核看的实时来源，不签发读取凭据或泄漏其他候选。
package localdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0028NameFiles 只列当前候选和本人新证；撤权、错候选、旧代均不能读清单。
func TestPER0028NameFiles(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	a := f.nameAccess28(q, s)
	var files []per.Original
	err := f.write(func(tx *ent.Tx) error {
		var err error
		files, err = a.Files(f.ctx, tx)
		return err
	})
	require.NoError(t, err)
	fresh, err := data.DocketOriginals(f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx))
	require.NoError(t, err)
	// 新证在前，候选独立副本另列且不与其他候选混用。
	require.Len(t, files, len(fresh.Files)+1)
	require.Equal(t, id, files[len(files)-1].ID)
	// 清单不是展示，不得写授准、返回和核看日志。
	require.Zero(t, f.db.Client.HcmPerViewLog.Query().CountX(f.ctx))
	f.rejectNameFiles28(t, a)
}

// rejectNameFiles28 保留正常原单和资产，只改变当前请求的权限与任务定位。
func (f entryGuard) rejectNameFiles28(t *testing.T, a directory.NameOriginals) {
	t.Helper()
	changes := []func(*directory.NameOriginals){
		func(v *directory.NameOriginals) { v.Review.Command.Generation++ },
		func(v *directory.NameOriginals) { v.Review.Command.Check.Candidate++ },
		func(v *directory.NameOriginals) { v.Review.Source.Version++ },
		func(v *directory.NameOriginals) { v.Store.Session.UserID++ },
		func(v *directory.NameOriginals) { v.Authorize = nil },
	}
	// 任一必要来源无效时不返回部分清单。
	for _, change := range changes {
		alt := a
		change(&alt)
		err := f.write(func(tx *ent.Tx) error {
			files, err := alt.Files(context.Background(), tx)
			require.Empty(t, files)
			return err
		})
		require.Error(t, err)
	}
}
