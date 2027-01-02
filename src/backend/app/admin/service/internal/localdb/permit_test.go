// 演练只在测试自建的随机模式里进行，持久库必须拒绝。
package localdb

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// rehearsalRoles 返回实例里演练用的临时停用账号数量。
func rehearsalRoles(t *testing.T, d *Database) int {
	t.Helper()
	var n int
	require.NoError(t, d.db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_roles WHERE rolname LIKE 'rehearse\_%'`).Scan(&n))
	return n
}

// TestDatabaseRehearse 演练依次得到四个阶段的真实结构，不留下临时账号。
func TestDatabaseRehearse(t *testing.T) {
	base := perInstallFixture(t)
	d, err := OpenTest(t.Context(), os.Getenv("PLAT_TEST_DSN"))
	require.NoError(t, err)
	defer d.Close()
	count := rehearsalRoles(t, base)
	r, err := d.RehearsePER(t.Context())
	require.NoError(t, err)
	// 中间结构只完成建表，还不是任何已登记的版本。
	require.Equal(t, [4]string{"EMPTY", "PARTIAL", "0010", "0011"}, [4]string{r.Empty.Stage, r.Created.Stage, r.Installed.Stage, r.Guarded.Stage})
	require.Equal(t, migrations.PERGuardFingerprint(), r.Guarded.Fingerprint)
	require.Equal(t, perRead(t, d).Fingerprint, r.Guarded.Fingerprint)
	require.Equal(t, perRead(t, base).Fingerprint, r.Empty.Fingerprint)
	require.Equal(t, count, rehearsalRoles(t, base))
	// 已经装过的模式不能再演练一次。
	_, err = d.RehearsePER(t.Context())
	require.ErrorIs(t, err, errRehearse)
}

// TestDatabaseRehearsePersistent 持久库不能当演练库，拒绝前没有写入。
func TestDatabaseRehearsePersistent(t *testing.T) {
	d := perInstallFixture(t)
	_, err := d.RehearsePER(t.Context())
	require.ErrorIs(t, err, errRehearse)
	assertPEREmpty(t, d)
}
