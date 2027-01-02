// 用真实子进程模拟断电和并发。子进程直接退出，不做任何收尾。
package service

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/pkg/entgo/viewer"
)

// 子进程的输入和退出码。
const (
	ledgerMode   = "PER_LEDGER_TEST_MODE"   // 在哪一步退出
	ledgerSchema = "PER_LEDGER_TEST_SCHEMA" // 本例随机模式名
	ledgerDir    = "PER_LEDGER_TEST_DIR"    // 记录目录
	ledgerCrash  = 7                        // 模拟断电的退出码
)

// child 启动一个子进程，返回退出码和输出。
func (c *ledgerCase) child(t *testing.T, mode string) (int, string) {
	t.Helper()
	cmd := c.command(t, mode)
	out, err := cmd.CombinedOutput()
	if err != nil {
		require.IsType(t, &exec.ExitError{}, err)
	}
	return cmd.ProcessState.ExitCode(), string(out)
}

// command 子进程与父进程使用同一个随机模式、记录目录、材料目录和密钥文件。
func (c *ledgerCase) command(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	schema, err := c.db.HcmBook.Query().Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(c.ctx)
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestLedgerChild$", "-test.v")
	cmd.Env = append(os.Environ(), ledgerMode+"="+mode, ledgerSchema+"="+schema, ledgerDir+"="+c.dir)
	return cmd
}

// childDB 连接父进程的随机模式。
func childDB(t *testing.T) *ent.Client {
	t.Helper()
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", os.Getenv(ledgerSchema)+",public")
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	db.SetMaxOpenConns(4)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return client
}

// TestLedgerChild 只由父进程启动，按指定步骤退出。
func TestLedgerChild(t *testing.T) {
	mode := os.Getenv(ledgerMode)
	if mode == "" {
		t.Skip("仅供子进程使用")
	}
	ctx, db, keys := viewer.NewSystemViewerContext(t.Context()), childDB(t), data.InstalledPersonnelKeys()
	store, err := purgelog.Open(os.Getenv(ledgerDir))
	require.NoError(t, err)
	deps := DuePurgeDeps{At: purgeDueAt, Journal: crashJournal{data.NewPurgeLedger(store, keys), mode}, WithLock: perstore.WithPurgeObject,
		Objects: crashObjects{perstore.PurgeObjects{Refused: perstore.PurgeClosed}, mode}}
	n, err := RunDuePurgesWith(ctx, db, keys, deps)
	require.NoError(t, err)
	t.Logf("done=%d;", n)
}

// crashJournal 在记录写完后退出，或在数据库提交后、补记结论前退出。
type crashJournal struct {
	*data.PurgeLedger        // 正式记录
	mode              string // 退出步骤
}

// Append 先完成正式写入，再按步骤退出。
func (j crashJournal) Append(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) (int64, error) {
	n, err := j.PurgeLedger.Append(ctx, tx, e)
	if err == nil && j.mode == "written-"+e.Stage {
		os.Exit(ledgerCrash)
	}
	if err == nil && j.mode == "committed-"+e.Stage {
		// 后登记的钩子更靠近真实提交，提交成功后立即退出，不给补记的机会。
		tx.OnCommit(func(next ent.Committer) ent.Committer {
			return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
				if next.Commit(ctx, tx) == nil {
					os.Exit(ledgerCrash)
				}
				return data.ErrPurgePending
			})
		})
	}
	return n, err
}

// crashObjects 在删除文件之前或之后退出。
type crashObjects struct {
	perstore.PurgeObjects        // 正式删除和查证
	mode                  string // 退出步骤
}

// Erase 删除前退出时文件还在，删除后退出时库里还没有回执。
func (o crashObjects) Erase(ctx context.Context, order per.PurgeOrder) (per.PurgeResult, error) {
	if o.mode == "before-erase" {
		os.Exit(ledgerCrash)
	}
	result, err := o.PurgeObjects.Erase(ctx, order)
	if o.mode == "after-erase" {
		os.Exit(ledgerCrash)
	}
	return result, err
}

// TestLedgerCrashBeforeCommit 文件已写、库没提交时断电。重启后退回未定事件再办完，不跳号。
func TestLedgerCrashBeforeCommit(t *testing.T) {
	for stage, state := range map[string]string{"SEALED": "OPEN", "PURGED": "SEALED"} {
		t.Run(stage, func(t *testing.T) {
			c := newLedgerCase(t)
			code, out := c.child(t, "written-"+stage)
			require.Equal(t, ledgerCrash, code, out)
			require.Equal(t, state, c.row56().EraseState)
			require.NotEmpty(t, *c.row56().Cipher)
			c.requirePending(t, stage)
			// 新进程按库内事实判定后继续。
			n, err := c.run(purgeDueAt)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			c.assertPurged56(t)
			require.Equal(t, []string{"SEALED", "PURGED"}, c.stages(t))
		})
	}
}

// requirePending 记录里恰有一条未定事件，证明确实停在两步之间。
func (c *ledgerCase) requirePending(t *testing.T, stage string) {
	t.Helper()
	l, err := c.store.Lock(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, l.Pending(), 1)
	require.Equal(t, stage, l.Pending()[0].Stage)
	require.NoError(t, l.Close())
}

// TestLedgerCrashAfterCommit 库已提交、结论没来得及补记时断电。重启后认定已生效，不重复清除。
func TestLedgerCrashAfterCommit(t *testing.T) {
	for stage, want := range map[string]int{"SEALED": 1, "PURGED": 0} {
		t.Run(stage, func(t *testing.T) {
			c := newLedgerCase(t)
			code, out := c.child(t, "committed-"+stage)
			require.Equal(t, ledgerCrash, code, out)
			require.Equal(t, stage, c.row56().EraseState)
			c.requirePending(t, stage)
			// 封底已生效的继续清除，清除已生效的不再计数。
			n, err := c.run(purgeDueAt)
			require.NoError(t, err)
			require.Equal(t, want, n)
			c.assertPurged56(t)
			c.settled(t)
			require.Equal(t, []string{"SEALED", "PURGED"}, c.stages(t))
		})
	}
}

// settled 没有待办资料时，遗留事件由核对命令补上结论。
func (c *ledgerCase) settled(t *testing.T) {
	t.Helper()
	status, err := data.NewPurgeLedger(c.store, c.keys).Status(c.ctx, c.db, 1)
	require.NoError(t, err)
	require.Zero(t, status.Alive)
	require.EqualValues(t, 3, status.Water)
}

// TestLedgerCrashBeforeErase 库已登记要删、外置文件还没删时断电。重启后先证明旧请求已终止，再重新核对并删除。
func TestLedgerCrashBeforeErase(t *testing.T) {
	c := newLedgerCase(t)
	path := c.external(t)
	code, out := c.child(t, "before-erase")
	require.Equal(t, ledgerCrash, code, out)
	require.FileExists(t, path)
	require.Equal(t, "DELETING", c.row56().EraseState)
	// 第一轮只封止旧请求，不能直接补发删除。
	_, err := c.run(purgeDueAt)
	require.Error(t, err)
	require.Equal(t, "SEALED", c.row56().EraseState)
	require.FileExists(t, path)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NoFileExists(t, path)
	c.assertPurged56(t)
	require.Equal(t, []string{"SEALED", "DELETING", "REFUSED", "DELETING", "PURGED"}, c.stages(t))
}

// TestLedgerCrashAfterErase 文件已删、库没有回执时断电。重启后查证文件确已不在，只补回执。
func TestLedgerCrashAfterErase(t *testing.T) {
	c := newLedgerCase(t)
	path := c.external(t)
	code, out := c.child(t, "after-erase")
	require.Equal(t, ledgerCrash, code, out)
	require.NoFileExists(t, path)
	require.Equal(t, "DELETING", c.row56().EraseState)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	c.assertPurged56(t)
	require.Equal(t, []string{"SEALED", "DELETING", "PURGED"}, c.stages(t))
}

// TestLedgerTwoProcesses 两个进程同时执行，合计只清除一次，记录里只有一套事件。
func TestLedgerTwoProcesses(t *testing.T) {
	c := newLedgerCase(t)
	path := c.external(t)
	var outs [2]strings.Builder
	var list [2]*exec.Cmd
	for i := range list {
		list[i] = c.command(t, "normal")
		list[i].Stdout, list[i].Stderr = &outs[i], &outs[i]
		require.NoError(t, list[i].Start())
	}
	// 等两边都退出后合计件数。
	total := 0
	for i, cmd := range list {
		require.NoError(t, cmd.Wait(), outs[i].String())
		total += childCount(t, outs[i].String())
	}
	// 两边都正常结束，但只有一边真正清除。
	require.Equal(t, 1, total)
	require.NoFileExists(t, path)
	c.assertPurged56(t)
	require.Equal(t, []string{"SEALED", "DELETING", "PURGED"}, c.stages(t))
}

// childCount 取出子进程报告的清除件数。
func childCount(t *testing.T, out string) int {
	t.Helper()
	_, rest, ok := strings.Cut(out, "done=")
	require.True(t, ok, out)
	text, _, ok := strings.Cut(rest, ";")
	require.True(t, ok, out)
	n, err := strconv.Atoi(text)
	require.NoError(t, err)
	return n
}
