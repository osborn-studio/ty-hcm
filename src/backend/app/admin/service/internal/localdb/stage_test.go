// 数据库一步的失败要能分清是地址、连接、标记还是连接数，报错不带连接信息。
package localdb

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/startstage"
)

// stageCase 是一次连接后核对的假应答和预期代号。
type stageCase struct {
	name string           // 用例名
	fake *fakeDatabase    // 假驱动的应答
	pool string           // 连接数配置
	want startstage.Stage // 预期代号
}

// stageCases 每种原因一例，登记的库名固定为 hrm_trial，标记固定为 trial。
var stageCases = []stageCase{
	{"连接失败", &fakeDatabase{err: errors.New("dial db:5432 synthetic")}, "", startstage.DBConnect},
	{"库名不同", &fakeDatabase{row: []driver.Value{"hrm_other", int64(90), "trial"}}, "", startstage.DBTarget},
	{"标记不同", &fakeDatabase{row: []driver.Value{"hrm_trial", int64(90), "production"}}, "", startstage.DBMark},
	{"连接数超限", &fakeDatabase{row: []driver.Value{"hrm_trial", int64(90), "trial"}}, "31", startstage.DBPool},
	{"连接数写错", &fakeDatabase{row: []driver.Value{"hrm_trial", int64(90), "trial"}}, "many", startstage.DBPool},
}

// TestStageDatabase 连接后的四种失败各有代号，驱动错误的原文不外传。
func TestStageDatabase(t *testing.T) {
	for _, c := range stageCases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("PLAT_DB_MAX_OPEN_CONNS", c.pool)
			db := sql.OpenDB(c.fake)
			defer func() { require.NoError(t, db.Close()) }()
			err := configurePool(t.Context(), db, "/hrm_trial", "trial")
			require.Error(t, err)
			require.Equal(t, c.want, startstage.Of(err))
			require.NotContains(t, err.Error(), "synthetic")
		})
	}
}

// TestStageTarget 连接前就拒绝的目标都归为 DB_TARGET，登记正确但连不上时归为 DB_CONNECT。
func TestStageTarget(t *testing.T) {
	addr, count := countDials(t)
	raw := "postgres://hrm_app:synthetic@" + addr + "/hrm_trial?sslmode=disable"
	for _, c := range [][2]string{{"", ""}, {addr + "/hrm_trial", ""}, {addr + "/hrm_other", "trial"}} {
		require.Equal(t, startstage.DBTarget, startstage.Of(openRegistered(t, raw, c[0], c[1])), c)
	}
	require.Zero(t, count.Load())
	// 假端口不是数据库，登记正确后会真的去连。
	require.Equal(t, startstage.DBConnect, startstage.Of(openRegistered(t, raw, addr+"/hrm_trial", "trial")))
}
