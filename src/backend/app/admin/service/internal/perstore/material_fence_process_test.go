// 跨进程核对分块互斥，子进程与父进程共享同一合成材料根。
package perstore

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPER0057SweepFileLock 持锁时另一进程无法进入，释放后同一路径可以再次取得互斥。
func TestPER0057SweepFileLock(t *testing.T) {
	const child = "PER_SWEEP_FENCE_TEST_CHILD"
	if mode := os.Getenv(child); mode != "" {
		checkSweepChild57(t, mode)
		return
	}
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	exe, err := os.Executable()
	require.NoError(t, err)
	// 父进程持锁直至第一次子进程检查结束，不用睡眠猜测先后。
	run := func(mode string) {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestPER0057SweepFileLock$")
		cmd.Env = append(os.Environ(), child+"="+mode)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	err = WithMaterialParts(t.Context(), 1, func(context.Context) error { run("held"); return nil })
	require.NoError(t, err)
	run("released")
}

// checkSweepChild57 从独立进程重开锁文件，核实等锁超时不能调用受保护回调。
func checkSweepChild57(t *testing.T, mode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	entered := false
	err := WithMaterialParts(ctx, 1, func(context.Context) error {
		entered = true
		return nil
	})
	// 区分父进程仍持锁和父进程已经释放两种结果。
	if mode == "held" {
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.False(t, entered)
		return
	}
	require.NoError(t, err)
	require.True(t, entered)
}
