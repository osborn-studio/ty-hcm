// 到期清除的启动接线、首次启用、核对、修复和启动守卫，资料全部为合成内容。
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/pkg/entgo/viewer"
)

// purgeCase 一件到期的证件照片和一份仍在用的证件号码。
type purgeCase struct {
	ctx  context.Context   // 系统视图
	db   *localdb.Database // 独立随机模式
	dir  string            // 记录目录
	due  int64             // 到期资料
	kept int64             // 仍有效资料
}

// purgeLog 收集日志，后台协程和测试会同时访问。
type purgeLog struct {
	mu   sync.Mutex   // 保护内容
	body bytes.Buffer // 已写日志
}

// Write 满足日志输出接口。
func (l *purgeLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.body.Write(p)
}

// String 返回目前的全部日志。
func (l *purgeLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.body.String()
}

// capturePurgeLog 本例期间收集日志，结束后还原。
func capturePurgeLog(t *testing.T) *purgeLog {
	t.Helper()
	out := &purgeLog{}
	previous := log.Writer()
	log.SetOutput(out)
	t.Cleanup(func() { log.SetOutput(previous) })
	return out
}

// newPurgeCase 建好离职事实、两份资料、密钥文件和空的记录目录。
func newPurgeCase(t *testing.T) *purgeCase {
	t.Helper()
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.NoError(t, db.Client.Schema.Create(ctx))
	enablePersonnelWrites(t)
	t.Setenv("PLAT_PER_KEYS_FILE", purgeKeyFile(t))
	c := &purgeCase{ctx: ctx, db: db, dir: filepath.Join(t.TempDir(), "journal")}
	require.NoError(t, os.Mkdir(c.dir, 0700))
	last := time.Now().UTC().Truncate(24*time.Hour).AddDate(-5, 0, 0)
	c.seedBook(last)
	c.seedJobs(last)
	c.seedExit(last)
	// 两份资料分属已结束和仍在职的工作。
	c.due = c.write(t, "ASSET", 31)
	c.kept = c.write(t, "ID", 32)
	// 照片另有不可逆标记，与正式上传一致。
	db.Client.HcmPerSecret.UpdateOneID(c.due).SetMarker(purgeDigest("irreversible")).ExecX(ctx)
	db.Client.HcmPerAsset.Create().SetTenantID(1).SetSecretID(c.due).SetCategory("ID_BOTH").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`{"category":"ID_BOTH"}`)).SetFirstAt(time.Now().UTC()).SetSizeBytes(15).ExecX(ctx)
	return c
}

// purgeKeyFile 照片和号码各用一把加密密钥，共用同一把查重密钥。
func purgeKeyFile(t *testing.T) string {
	t.Helper()
	var match [32]byte
	_, _ = rand.Read(match[:])
	var rows []wireKeyRow
	for _, item := range []string{"ASSET", "ID"} {
		k := envelope.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: match}
		_, _ = rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, wireKeyRow{Item: item, EnvelopeKeys: k})
	}
	// 与正式密钥文件同一结构和权限。
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "synthetic-keys.json")
	require.NoError(t, os.WriteFile(path, body, 0600))
	return path
}

// seedBook 企业、账套、办理规则和两张原单。
func (c *purgeCase) seedBook(last time.Time) {
	db := c.db.Client
	db.Tenant.Create().SetID(1).SetName("合成企业").SetCode("test").SetStatus("ON").ExecX(c.ctx)
	db.HcmTenantGuard.Create().SetID(1).ExecX(c.ctx)
	db.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("b2").SetName("合成账套").SetStatus("ACTIVE").SetTimeZone("Asia/Shanghai").ExecX(c.ctx)
	// 门店、决策人和自然人绑定齐备，期限判定才有完整来源。
	db.OrgUnit.Create().SetID(1).SetTenantID(1).SetCode("A").SetName("合成门店").SetStatus("ON").SetLeaderID(7).ExecX(c.ctx)
	db.User.Create().SetID(7).SetTenantID(1).SetUsername("synthetic7").SetStatus("NORMAL").ExecX(c.ctx)
	db.Membership.Create().SetID(7).SetTenantID(1).SetUserID(7).SetOrgUnitID(1).SetStatus("ACTIVE").ExecX(c.ctx)
	db.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("synthetic").SetEvidenceRef("proof").SetBoundAt(last).ExecX(c.ctx)
	db.HcmFlowRule.Create().SetTenantID(1).SetBookID(2).SetBusinessCode("PER").SetCompanyKey("synthetic").
		SetRuleKey("maintenance").SetFormKey("maintenance").SetValidFrom(last.AddDate(-1, 0, 0)).SetValidUntil(last.AddDate(1, 0, 0)).
		SetPublishedBy(7).SetPublishedAt(last).SetScopeSpec([]byte("{}")).SetNodes([]byte(`["maintenance"]`)).ExecX(c.ctx)
	for id, key := range map[int64]string{4: "entry", 6: "exit"} {
		db.HcmCase.Create().SetID(id).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey(key).SetCurrentNo(1).ExecX(c.ctx)
	}
}

// seedJobs 同一人一份已结束的工作和一份在职工作。
func (c *purgeCase) seedJobs(last time.Time) {
	db, rev := c.db.Client, c.revision(4, "entry", last)
	db.HcmPerPerson.Create().SetID(11).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetPersonKey("subject").
		SetPersonNo("0007").SetDisplayName("合成甲").SetState("ACTIVE").SetProofRef("proof").ExecX(c.ctx)
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(4).SetRootCaseID(4).SetRevisionID(rev).SetKind("ENTRY").
		SetSubjectKey("subject").SetCompanyKey("synthetic").SetPersonID(11).SetEmploymentID(31).SetOrgID(1).SetOwnerMember(3).
		SetOwnerBindingID(9).SetStage("COMPLETED").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(purgeDigest("entry")).SetForm([]byte("{}")).ExecX(c.ctx)
	// 在职工作属于另一家公司，没有结束日。
	db.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetEmploymentNo("job-31").
		SetPersonID(11).SetEmployerKey("synthetic").SetRelationKind("LABOR").SetRelationProof("proof").SetLastEventID(1).
		SetValidFrom(last.AddDate(-1, 0, 0)).SetValidUntil(last.AddDate(0, 0, 1)).SetEpisodeKey("episode").ExecX(c.ctx)
	db.HcmPerEmployment.Create().SetID(32).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetEmploymentNo("job-32").
		SetPersonID(11).SetEmployerKey("other").SetRelationKind("LABOR").SetRelationProof("proof").SetLastEventID(1).
		SetValidFrom(last.AddDate(-1, 0, 0)).SetEpisodeKey("episode-32").ExecX(c.ctx)
	db.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetSegmentNo("segment").SetEmploymentID(31).
		SetKind("PRIMARY").SetOrgID(1).SetWorksiteKey("store").SetSiteZone("Asia/Shanghai").SetPositionKey("post").SetShareKey("share").
		SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").SetPayGroup("group").SetPayorKey("synthetic").SetCurrency("CNY").
		SetProofRef("proof").SetValidFrom(last.AddDate(-1, 0, 0)).SetValidUntil(last.AddDate(0, 0, 1)).ExecX(c.ctx)
}

// seedExit 确认离职并完成停权。
func (c *purgeCase) seedExit(last time.Time) {
	db, rev := c.db.Client, c.revision(6, "exit", last)
	db.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(2).SetEmploymentID(31).SetRevisionID(rev).SetApprovalID(rev).
		SetLastDay(last).SetSubmitBindingID(9).SetState("CONFIRMED").SetCutAt(last.AddDate(0, 0, 1)).SetCutKey("cut").ExecX(c.ctx)
	db.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(rev).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("exit").SetExecutorKey("synthetic").SetHandlerCode("PER_TERM").SetEffectKey("exit").SetInputDigest(purgeDigest("exit")).
		SetDueAt(last).SetState("APPLIED").SetFinishedAt(last.AddDate(0, 0, 7)).SetReceiptKey("receipt").SetResultRef("result").ExecX(c.ctx)
}

// revision 已批准的修订。
func (c *purgeCase) revision(caseID int64, form string, last time.Time) int64 {
	return c.db.Client.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(caseID).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetFormKey(form).SetFormVersion("v1").SetPayload([]byte("{}")).SetSubjectKey("subject").SetApprovalState("APPROVED").
		SetUpdatedAt(last).SetDecidedAt(last).SetSubmittedAt(last).SetSubmitterBindingID(9).SetAcceptNo("synthetic-" + form).
		SetFlowRuleID(1).SetSnapshot([]byte("{}")).SaveX(c.ctx).ID
}

// purgeDigest 只用于合成摘要字段。
func purgeDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// write 通过正式写入登记一份资料，再把用途挂到指定工作。
func (c *purgeCase) write(t *testing.T, item string, job int64) int64 {
	t.Helper()
	cmd := c.db.Client.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("m1").SetActionCode("PER_ASSET").SetObjectKey("subject").
		SetRequestKey(rand.Text()).SetRequestDigest(purgeDigest(item)).SetTraceID("trace").SetOutcome("COMPLETED").SetResultRef("result").SaveX(c.ctx)
	tx, err := c.db.Client.Tx(c.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	use := data.SecretUse{Tenant: 1, Book: 2, Command: cmd.ID, Case: 4, Person: 11, Subject: "subject", Company: "synthetic", Scope: item}
	in := data.SecretWrite{Use: use, Item: item, Plain: []byte("synthetic-image")}
	if item == "ID" {
		in.Kind, in.Plain = "PASSPORT", []byte("SYN1234567890")
	}
	// 写入方使用已装入的同一份密钥。
	store := data.SecretRepo{DB: c.db.Client, Keys: data.InstalledPersonnelKeys().Tenant(1)}
	ref, err := store.Write(c.ctx, tx, in)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	// 用途归到对应工作，期限按该工作计算。
	c.db.Client.HcmPerRetention.Update().Where(hcmperretention.SecretID(ref.ID)).SetEmploymentID(job).ExecX(c.ctx)
	return ref.ID
}

// enable 指定记录目录并执行首次启用命令。
func (c *purgeCase) enable(t *testing.T) {
	t.Helper()
	t.Setenv("PLAT_PER_PURGE_JOURNAL_DIR", c.dir)
	t.Setenv("PLAT_PER_PURGE_JOURNAL_FIRST", "1")
	require.NoError(t, c.command(t, "per-purge-init"))
	t.Setenv("PLAT_PER_PURGE_JOURNAL_FIRST", "")
}

// command 从正式命令分发处执行。
func (c *purgeCase) command(t *testing.T, name string) error {
	t.Helper()
	// 正式入口不带系统视图，由命令自己装配。
	handled, err := dispatchMaintCommand(t.Context(), c.db, []string{name})
	if !handled {
		return context.Canceled
	}
	return err
}

// sweep 用正式启动入口跑一轮，等到条件成立后停止。
func (c *purgeCase) sweep(t *testing.T, done func() bool) {
	t.Helper()
	stop, running := startPersonnelPurge(c.db.Client)
	require.True(t, running)
	defer stop()
	require.Eventually(t, done, 20*time.Second, 50*time.Millisecond)
}

// row 读取资料行。
func (c *purgeCase) row(id int64) *ent.HcmPerSecret { return c.db.Client.HcmPerSecret.GetX(c.ctx, id) }

// purged 到期资料的密文已经不在。
func (c *purgeCase) purged() bool {
	row := c.row(c.due)
	return row.EraseState == "PURGED" && len(*row.Cipher) == 0
}

// requireUntouched 两份资料都和写入时一样。
func (c *purgeCase) requireUntouched(t *testing.T) {
	t.Helper()
	for _, id := range []int64{c.due, c.kept} {
		row := c.row(id)
		require.Equal(t, "OPEN", row.EraseState)
		require.NotEmpty(t, *row.Cipher)
		require.EqualValues(t, 1, row.Version)
	}
}

// TestPurgeDisabledLog 没有设置目录或目录不可用时，日志写明没有启用，资料不动。
func TestPurgeDisabledLog(t *testing.T) {
	c := newPurgeCase(t)
	wide := filepath.Join(t.TempDir(), "wide")
	require.NoError(t, os.Mkdir(wide, 0755))
	for _, dir := range []string{"", "relative", wide, filepath.Join(c.dir, "missing")} {
		t.Setenv("PLAT_PER_PURGE_JOURNAL_DIR", dir)
		out := capturePurgeLog(t)
		// 首轮结束后仍是待处理，不能报成功。
		c.sweep(t, func() bool { return bytes.Contains([]byte(out.String()), []byte("PER_PURGE_FAILED")) })
		require.Contains(t, out.String(), "PER_PURGE_DISABLED 到期清除没有启用")
		c.requireUntouched(t)
	}
}

// TestPurgeEnabledSweep 启用后由正式后台任务清除到期资料，仍在用的资料不动。
func TestPurgeEnabledSweep(t *testing.T) {
	c := newPurgeCase(t)
	c.enable(t)
	out := capturePurgeLog(t)
	c.sweep(t, c.purged)
	require.Contains(t, out.String(), "PER_PURGE_ENABLED")
	require.NotContains(t, out.String(), "PER_PURGE_DISABLED")
	require.Equal(t, "OPEN", c.row(c.kept).EraseState)
	require.NotEmpty(t, *c.row(c.kept).Cipher)
	require.NoError(t, c.command(t, "per-purge-check"))
}

// TestPurgeInitCommand 首次启用要明确声明，只能成功建立一次，文件丢失后不能重建。
func TestPurgeInitCommand(t *testing.T) {
	c := newPurgeCase(t)
	t.Setenv("PLAT_PER_PURGE_JOURNAL_DIR", c.dir)
	require.Error(t, c.command(t, "per-purge-init"))
	files, err := os.ReadDir(c.dir)
	require.NoError(t, err)
	require.Empty(t, files)
	c.enable(t)
	// 重复执行不改动已有记录。
	journal := filepath.Join(c.dir, "tenant-1.journal")
	before, err := os.ReadFile(journal)
	require.NoError(t, err)
	c.enable(t)
	after, err := os.ReadFile(journal)
	require.NoError(t, err)
	require.Equal(t, before, after)
	// 丢失不等于首次。
	require.NoError(t, os.Remove(journal))
	t.Setenv("PLAT_PER_PURGE_JOURNAL_FIRST", "1")
	require.ErrorIs(t, c.command(t, "per-purge-init"), purgelog.ErrLost)
	require.Error(t, c.command(t, "per-purge-check"))
}

// TestPurgeRepairCommand 半条记录先停下，由命令另存并截掉后恢复使用。
func TestPurgeRepairCommand(t *testing.T) {
	c := newPurgeCase(t)
	c.enable(t)
	f, err := os.OpenFile(filepath.Join(c.dir, "tenant-1.journal"), os.O_APPEND|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = f.WriteString(`{"no":2,"ki`)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	// 核对命令只报告，不擅自处理。
	require.ErrorIs(t, c.command(t, "per-purge-check"), purgelog.ErrTorn)
	require.NoError(t, c.command(t, "per-purge-repair"))
	saved, err := filepath.Glob(filepath.Join(c.dir, "tenant-1.torn-*"))
	require.NoError(t, err)
	require.Len(t, saved, 1)
	require.NoError(t, c.command(t, "per-purge-check"))
}

// TestPurgeCommandNames 五个命令都只接受单个名称。
func TestPurgeCommandNames(t *testing.T) {
	for _, name := range []string{"per-purge-init", "per-purge-check", "per-purge-repair", "per-purge-export", "per-purge-sign"} {
		first, err := options([]string{name})
		require.NoError(t, err)
		require.False(t, first)
		_, err = options([]string{name, "extra"})
		require.Error(t, err)
	}
}

// TestPurgeGuardOpen 没有目录、记录损坏和正常中断都不阻止启动，只有数据库变旧才阻止。
func TestPurgeGuardOpen(t *testing.T) {
	c := newPurgeCase(t)
	t.Setenv("PLAT_PER_PURGE_JOURNAL_DIR", "")
	require.NoError(t, guardPurgeLedger(t.Context(), c.db.Client))
	c.enable(t)
	require.NoError(t, guardPurgeLedger(t.Context(), c.db.Client))
	// 文件已写、库没提交的中断留下未定事件，重启后由日常任务判定。
	store, err := purgelog.Open(c.dir)
	require.NoError(t, err)
	l, err := store.Lock(c.ctx, 1)
	require.NoError(t, err)
	row := c.row(c.due)
	require.NoError(t, l.Append(purgelog.Event{ID: row.ID, UID: row.UID, Item: row.Item, Epoch: 1, Version: 2, Stage: "SEALED", Part: 1, Total: 1, Through: l.Water() + 1}))
	require.NoError(t, l.Close())
	require.NoError(t, guardPurgeLedger(t.Context(), c.db.Client))
	// 记录损坏时清除停下，其他业务照常启动。
	out := capturePurgeLog(t)
	require.NoError(t, os.Remove(filepath.Join(c.dir, "tenant-1.journal")))
	require.NoError(t, guardPurgeLedger(t.Context(), c.db.Client))
	require.Contains(t, out.String(), "PER_PURGE_UNAVAILABLE")
}
