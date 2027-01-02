// 正式记录文件接入定时清除后的删除、保留、残缺和首次启用，资料全部为合成内容。
package service

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/purgelog"
)

// ledgerCase 一件到期的证件照片，接正式记录文件和材料目录。
type ledgerCase struct {
	*dueFixture56                 // 合成离职和资料
	dir           string          // 记录目录
	store         *purgelog.Store // 正式记录文件
}

// newLedgerCase 建好资料后首次启用记录文件。
func newLedgerCase(t *testing.T) *ledgerCase {
	t.Helper()
	f := dueFacts56(t)
	f.ledgerKeys(t)
	f.write56(t)
	dir := filepath.Join(t.TempDir(), "journal")
	require.NoError(t, os.Mkdir(dir, 0700))
	material := filepath.Join(t.TempDir(), "material")
	require.NoError(t, os.Mkdir(material, 0700))
	t.Setenv("PLAT_PER_MATERIAL_DIR", material)
	store, err := purgelog.Open(dir)
	require.NoError(t, err)
	// 首次启用须在库内还没有任何清除痕迹时进行。
	created, err := data.RegisterPurgeLedger(f.ctx, f.db, store, 1)
	require.NoError(t, err)
	require.True(t, created)
	return &ledgerCase{dueFixture56: f, dir: dir, store: store}
}

// ledgerKeys 照片和证件号码各用一把合成密钥，按正式文件装入，子进程可以读到同一份。
func (f *dueFixture56) ledgerKeys(t *testing.T) {
	t.Helper()
	var match [32]byte
	rand.Read(match[:])
	var rows []dueKeyRow56
	var keys []data.SecretKey
	for _, item := range []string{"ASSET", "ID"} {
		k := envelope.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows, keys = append(rows, dueKeyRow56{Item: item, EnvelopeKeys: k}), append(keys, data.SecretKey{Item: item, Keys: k})
	}
	// 直接写入资料时也用同样的密钥。
	f.installKeys(t, rows)
	ring, err := data.NewSecretKeys(keys)
	require.NoError(t, err)
	f.store.Keys = ring
}

// installKeys 写成正式密钥文件再读回，写入和清除使用同一份登记。
func (f *dueFixture56) installKeys(t *testing.T, rows []dueKeyRow56) {
	t.Helper()
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "keys.json")
	require.NoError(t, os.WriteFile(path, body, 0600))
	t.Setenv("PLAT_PER_KEYS_FILE", path)
	f.keys, err = data.LoadPersonnelKeys(path)
	require.NoError(t, err)
}

// deps 与正式启动相同的依赖，每次都新建，相当于重启。
func (c *ledgerCase) deps(at time.Time) DuePurgeDeps {
	return DuePurgeDeps{At: at, Journal: data.NewPurgeLedger(c.store, c.keys), WithLock: perstore.WithPurgeObject,
		Objects: perstore.PurgeObjects{Refused: perstore.PurgeClosed}}
}

// run 执行一轮正式清除。
func (c *ledgerCase) run(at time.Time) (int, error) {
	return RunDuePurgesWith(c.ctx, c.db, c.keys, c.deps(at))
}

// stages 按次序列出已生效的阶段。
func (c *ledgerCase) stages(t *testing.T) []string {
	t.Helper()
	l, err := c.store.Lock(t.Context(), 1)
	require.NoError(t, err)
	defer func() { require.NoError(t, l.Close()) }()
	require.Empty(t, l.Pending())
	var out []string
	for i, e := range l.Active() {
		// 有效事件的水位从二开始，不跳号。
		require.EqualValues(t, i+2, e.Through)
		out = append(out, e.Stage)
	}
	return out
}

// assertKept 原件仍在且没有封闭。
func (c *ledgerCase) assertKept(t *testing.T) {
	t.Helper()
	row := c.row56()
	require.Equal(t, "OPEN", row.EraseState)
	require.Nil(t, row.PurgedAt)
	require.True(t, len(*row.Cipher) > 0 || row.ObjectKey != nil)
}

// external 把库内密文移到材料目录，模拟外置文件。
func (c *ledgerCase) external(t *testing.T) string {
	t.Helper()
	key := rand.Text()
	body := *c.row56().Cipher
	path := filepath.Join(os.Getenv("PLAT_PER_MATERIAL_DIR"), key)
	require.NoError(t, os.WriteFile(path, body, 0600))
	c.db.HcmPerSecret.UpdateOneID(c.ref.ID).ClearCipher().SetObjectKey(key).ExecX(c.ctx)
	c.db.HcmPerAsset.Update().SetSizeBytes(int64(len(body))).ExecX(c.ctx)
	return path
}

// TestLedgerPurge 到期后密文真的没了，再次执行只回读原回执。
func TestLedgerPurge(t *testing.T) {
	c := newLedgerCase(t)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	c.assertPurged56(t)
	require.Equal(t, []string{"SEALED", "PURGED"}, c.stages(t))
	// 再次读取明确返回已清除，不再删除第二次。
	row := c.row56()
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: c.db, Keys: c.keys, Tenant: 1, At: purgeDueAt, Journal: data.NewPurgeLedger(c.store, c.keys)})
	order, err := repo.Prepare(c.ctx, per.PurgeKey{Tenant: 1, ID: row.ID, UID: row.UID, Item: row.Item, Epoch: row.EraseEpoch})
	require.NoError(t, err)
	require.Equal(t, per.PurgeDone, order.Action)
	require.True(t, order.Replay)
	n, err = c.run(purgeDueAt)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Len(t, c.stages(t), 2)
}

// TestLedgerObjectPurge 外置文件删除后才登记已清除。
func TestLedgerObjectPurge(t *testing.T) {
	c := newLedgerCase(t)
	path := c.external(t)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NoFileExists(t, path)
	c.assertPurged56(t)
	require.Equal(t, []string{"SEALED", "DELETING", "PURGED"}, c.stages(t))
}

// TestLedgerObjectChanged 文件内容和登记不符时不删，保持待核。
func TestLedgerObjectChanged(t *testing.T) {
	c := newLedgerCase(t)
	path := c.external(t)
	require.NoError(t, os.WriteFile(path, []byte("other"), 0600))
	n, err := c.run(purgeDueAt)
	require.Error(t, err)
	require.Zero(t, n)
	require.FileExists(t, path)
	require.NotNil(t, c.row56().ObjectKey)
}

// TestLedgerKeeps 没到期、有暂缓、还有别的有效用途时都不删。
func TestLedgerKeeps(t *testing.T) {
	t.Run("没到期", func(t *testing.T) {
		c := newLedgerCase(t)
		n, err := c.run(purgeDueLast.AddDate(0, 5, 0))
		require.NoError(t, err)
		require.Zero(t, n)
		c.assertKept(t)
		require.Empty(t, c.stages(t))
	})
	t.Run("有暂缓", func(t *testing.T) {
		c := newLedgerCase(t)
		c.hold(t)
		// 期限已到，只因争议没有办结而保留。
		n, err := c.run(purgeDueAt)
		require.NoError(t, err)
		require.Zero(t, n)
		c.assertKept(t)
		require.Empty(t, c.stages(t))
	})
}

// TestLedgerKeepsOtherUse 同一人的到期照片照常清除，证件号码因另一份工作仍在用而保留。
func TestLedgerKeepsOtherUse(t *testing.T) {
	c := newLedgerCase(t)
	id := c.otherJob(t)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	c.assertPurged56(t)
	c.ref = id
	c.assertKept(t)
	// 到期的用途已撤回，在用的用途不动。
	for job, state := range map[int64]string{31: "CLOSED", 32: "OPEN"} {
		got := c.db.HcmPerRetention.Query().Where(hcmperretention.SecretID(id.ID), hcmperretention.EmploymentID(job)).OnlyX(c.ctx)
		require.Equal(t, state, got.State)
	}
}

// hold 登记一项没有办结的争议并挂在本用途上。
func (c *ledgerCase) hold(t *testing.T) {
	t.Helper()
	rev := c.db.HcmPerExitCurrent.Query().OnlyX(c.ctx).RevisionID
	item := c.db.HcmPerFollowup.Create().SetTenantID(1).SetBookID(2).SetCaseID(6).SetRevisionID(rev).SetEmploymentID(31).SetEpisodeKey("episode").
		SetCompanyKey("synthetic").SetSubjectKey("subject").SetKind("DISPUTE").SetRouting("MANUAL").SetStatus("VERIFY").SetEdition(1).
		SetOwnerMember(3).SetItemKey("item").SetProofRef("synthetic").SetOriginLineKey("line").SetFromDay(purgeDueLast).SaveX(c.ctx)
	use := c.db.HcmPerRetention.Query().Where(hcmperretention.SecretID(c.ref.ID)).OnlyX(c.ctx)
	c.db.HcmPerHold.Create().SetTenantID(1).SetRetentionID(use.ID).SetFollowupID(item.ID).SetReasonCode("DISPUTE").ExecX(c.ctx)
}

// otherJob 写入一份证件号码，已结束的工作和另一公司的在职工作都在使用。
func (c *ledgerCase) otherJob(t *testing.T) data.SecretRef {
	t.Helper()
	rev := c.db.HcmPerEmployment.GetX(c.ctx, 31).RevisionID
	c.db.HcmPerEmployment.Create().SetID(32).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetEmploymentNo("job-32").
		SetPersonID(11).SetEmployerKey("other").SetRelationKind("LABOR").SetRelationProof("proof").SetLastEventID(1).
		SetValidFrom(purgeDueLast.AddDate(-1, 0, 0)).SetEpisodeKey("episode-32").ExecX(c.ctx)
	tx, err := c.db.Tx(c.ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	use := data.SecretUse{Tenant: 1, Book: 2, Command: c.cmd, Case: 4, Person: 11, Subject: "subject", Company: "synthetic", Scope: "number"}
	ref, err := c.store56().Write(c.ctx, tx, data.SecretWrite{Use: use, Item: "ID", Kind: "PASSPORT", Plain: []byte("SYN1234567890")})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	c.db.HcmPerRetention.Update().Where(hcmperretention.SecretID(ref.ID)).SetEmploymentID(31).ExecX(c.ctx)
	// 第二份用途来自仍然在职的工作。
	c.db.HcmPerRetention.Create().SetTenantID(1).SetBookID(2).SetSecretID(ref.ID).SetScopeKey("number-other").SetFromAt(time.Now().UTC()).
		SetState("OPEN").SetSubjectKey("subject").SetCompanyKey("other").SetEmploymentID(32).ExecX(c.ctx)
	return ref
}

// store56 原夹具的资料写入方，与记录目录同名字段区分。
func (c *ledgerCase) store56() data.SecretRepo { return c.dueFixture56.store }

// TestLedgerFirstUse 首次启用只有一次，丢失后不能当成首次重建。
func TestLedgerFirstUse(t *testing.T) {
	c := newLedgerCase(t)
	created, err := data.RegisterPurgeLedger(c.ctx, c.db, c.store, 1)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, 1, c.db.HcmEvent.Query().Where(hcmevent.EventCode("PER_PURGE_JOURNAL")).CountX(c.ctx))
	// 两个文件都没了，库内登记仍能说明曾经启用过。
	c.wipe(t)
	_, err = data.RegisterPurgeLedger(c.ctx, c.db, c.store, 1)
	require.ErrorIs(t, err, purgelog.ErrLost)
	require.Empty(t, c.files(t, "journal"))
	_, err = c.run(purgeDueAt)
	require.ErrorIs(t, err, data.ErrPurgePending)
	c.assertKept(t)
}

// TestLedgerFirstUseHistory 库内已有清除痕迹却没有记录文件，不能新建。
func TestLedgerFirstUseHistory(t *testing.T) {
	c := newLedgerCase(t)
	_, err := c.run(purgeDueAt)
	require.NoError(t, err)
	c.wipe(t)
	// 登记行也被旧数据盖掉时，仍由清除痕迹识别。
	c.db.HcmEvent.Delete().Where(hcmevent.EventCode("PER_PURGE_JOURNAL")).ExecX(c.ctx)
	_, err = data.RegisterPurgeLedger(c.ctx, c.db, c.store, 1)
	require.ErrorIs(t, err, purgelog.ErrLost)
}

// TestLedgerOtherDatabase 换成另一套部署的记录文件时停下。
func TestLedgerOtherDatabase(t *testing.T) {
	c := newLedgerCase(t)
	c.wipe(t)
	l, err := c.store.Create(t.Context(), 1)
	require.NoError(t, err)
	require.NoError(t, l.Close())
	_, err = c.run(purgeDueAt)
	require.ErrorIs(t, err, data.ErrPurgePending)
	c.assertKept(t)
}

// files 列出指定后缀的文件。
func (c *ledgerCase) files(t *testing.T, kind string) []string {
	t.Helper()
	out, err := filepath.Glob(filepath.Join(c.dir, "tenant-1."+kind))
	require.NoError(t, err)
	return out
}

// wipe 删除记录和尾标，模拟目录丢失。
func (c *ledgerCase) wipe(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"journal", "head"} {
		require.NoError(t, os.Remove(filepath.Join(c.dir, "tenant-1."+kind)))
	}
}

// scrap 写入一条随后回滚的事件，让记录有可供破坏的中间行。
func (c *ledgerCase) scrap(t *testing.T) {
	t.Helper()
	l, err := c.store.Lock(t.Context(), 1)
	require.NoError(t, err)
	require.NoError(t, l.Append(purgelog.Event{ID: 999, UID: "SYNTHETIC", Item: "ASSET", Epoch: 1, Version: 2, Stage: "SEALED", Part: 1, Total: 1, Through: 2}))
	require.NoError(t, l.Void())
	require.NoError(t, l.Close())
}

// edit 改写记录文件的文本。
func (c *ledgerCase) edit(t *testing.T, change func(string) string) {
	t.Helper()
	path := filepath.Join(c.dir, "tenant-1.journal")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	next := change(string(raw))
	require.NotEqual(t, string(raw), next)
	require.NoError(t, os.WriteFile(path, []byte(next), 0600))
}

// TestLedgerBroken 记录不可写、半条、缺号、改动或丢失时，不删并返回待处理。
func TestLedgerBroken(t *testing.T) {
	for name, damage := range ledgerDamages() {
		t.Run(name, func(t *testing.T) {
			c := newLedgerCase(t)
			c.scrap(t)
			damage(t, c)
			n, err := c.run(purgeDueAt)
			require.ErrorIs(t, err, data.ErrPurgePending)
			require.Zero(t, n)
			c.assertKept(t)
		})
	}
}

// ledgerDamages 逐种破坏记录文件的方法。
func ledgerDamages() map[string]func(*testing.T, *ledgerCase) {
	return map[string]func(*testing.T, *ledgerCase){
		"半条": func(t *testing.T, c *ledgerCase) { c.edit(t, func(s string) string { return s + `{"no":4` }) },
		"缺号": func(t *testing.T, c *ledgerCase) {
			c.edit(t, func(s string) string { rows := strings.SplitAfter(s, "\n"); return rows[0] + rows[2] })
		},
		"改动": func(t *testing.T, c *ledgerCase) {
			c.edit(t, func(s string) string { return strings.Replace(s, `"id":999`, `"id":998`, 1) })
		},
		"丢失": func(t *testing.T, c *ledgerCase) {
			require.NoError(t, os.Remove(filepath.Join(c.dir, "tenant-1.journal")))
		},
		// 整个目录消失与单个文件丢失同样处理。
		"目录不见": func(t *testing.T, c *ledgerCase) { require.NoError(t, os.RemoveAll(c.dir)) },
		"不可写": func(t *testing.T, c *ledgerCase) {
			require.NoError(t, os.Chmod(c.dir, 0500))
			t.Cleanup(func() { _ = os.Chmod(c.dir, 0700) })
		},
	}
}

// TestLedgerWritableAgain 目录恢复可写后，未定的一条按库内事实退回，再正常清除。
func TestLedgerWritableAgain(t *testing.T) {
	c := newLedgerCase(t)
	require.NoError(t, os.Chmod(c.dir, 0500))
	_, err := c.run(purgeDueAt)
	require.NoError(t, os.Chmod(c.dir, 0700))
	require.ErrorIs(t, err, data.ErrPurgePending)
	c.assertKept(t)
	n, err := c.run(purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, []string{"SEALED", "PURGED"}, c.stages(t))
}

// failCommit 让数据库提交失败，模拟事务回滚而文件已写。
type failCommit struct {
	*data.PurgeLedger        // 正式记录
	stage             string // 在哪个阶段失败
}

// Append 写入记录后撤掉本次数据库事务。
func (j failCommit) Append(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) (int64, error) {
	n, err := j.PurgeLedger.Append(ctx, tx, e)
	if err == nil && e.Stage == j.stage {
		return 0, errors.New("合成数据库故障")
	}
	return n, err
}

// TestLedgerRollback 数据库回滚时记录补一条退回，重试不跳号。
func TestLedgerRollback(t *testing.T) {
	for _, stage := range []string{"SEALED", "PURGED"} {
		t.Run(stage, func(t *testing.T) {
			c := newLedgerCase(t)
			deps := c.deps(purgeDueAt)
			deps.Journal = failCommit{data.NewPurgeLedger(c.store, c.keys), stage}
			_, err := RunDuePurgesWith(c.ctx, c.db, c.keys, deps)
			require.ErrorIs(t, err, data.ErrPurgePending)
			require.Equal(t, 1, c.db.HcmPerSecret.Query().Where(hcmpersecret.CipherNotNil()).CountX(c.ctx))
			// 故障消失后重试，退回的事件不计入。
			n, err := c.run(purgeDueAt)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			c.assertPurged56(t)
			require.Equal(t, []string{"SEALED", "PURGED"}, c.stages(t))
		})
	}
}
