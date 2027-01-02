// 登记了部署库以后不能再做本机引导，核对时不连接数据库。
package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestInitDeployed 设置了部署目标时直接拒绝，只有标记或都没有时不由此处拦截。
func TestInitDeployed(t *testing.T) {
	// 连接串留空，任何走到连接一步的命令都会因目标无效而失败。
	t.Setenv("PLAT_DSN", "")
	t.Setenv("PLAT_DB_MARK", "")
	t.Setenv("PLAT_DB_TARGET", "db:5432/hrm_trial")
	err := run(t.Context(), []string{"init-local"})
	require.ErrorIs(t, err, errInitDeployed)
	require.NotContains(t, err.Error(), "hrm_trial")
	// 其他命令不受这条限制，仍由连接规则判断。
	for _, args := range [][]string{nil, {"recover-admin"}} {
		err = run(t.Context(), args)
		require.Error(t, err)
		require.NotErrorIs(t, err, errInitDeployed)
	}
	// 没有登记部署库时沿用原流程。
	t.Setenv("PLAT_DB_TARGET", "")
	err = run(t.Context(), []string{"init-local"})
	require.Error(t, err)
	require.NotErrorIs(t, err, errInitDeployed)
}
