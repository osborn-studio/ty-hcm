// 复用正式名单入口核准、建档后，以实际办理产物验证无图原档。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0028OpeningArchive 真实启用记录按人员归属追到原单，不补写原单状态。
func TestPER0028OpeningArchive(t *testing.T) {
	x := startFormal0037(t)
	job := openFirst60(t, x)
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().OnlyX(x.ctx)
	rows := []perstore.Candidate{{ID: job.PersonID}}
	require.NoError(t, data.MarkNamePhotos(x.ctx, tx, d, rows))
	require.Equal(t, "NEVER", rows[0].Photo)
}
