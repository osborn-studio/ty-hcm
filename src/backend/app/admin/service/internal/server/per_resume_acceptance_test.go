// 0068 只操作本例 OpenTest 随机模式，使用同版本 PostgreSQL 的真实备份与恢复。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0068Cutover 旧口只能回查，服务重启仍须拒绝全部十七个旧写动作。
func TestPER0068Cutover(t *testing.T) {
	a := legacyFixture18(t)
	entries := legacyBefore18(t, a)
	a.reader.call(t, draftPath+"save", entries["drafts/save"], 200)
	run := freeze68(t, a.fixture)
	run.rejectLegacyDraft()
	cutover18(t, a)
	run.same(run.mark("仅隔离 HTTP 服务停用旧入口"))
	before := legacyCounts18(t, a.fixture)
	disabled68(t, a, entries)
	run.same(run.mark("十七旧口逐项拒绝"))
	// 重启后再次对应原单并检查单据、任务及租户版本。
	restartSwitch18(t, a)
	lookup68(t, a, entries)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("停写或回查改变账面")
	}
	run.same(run.mark("重启拒绝和原受理回查"))
}

// TestPER0068Restore 恢复早期密文后，以快照外的新撤权和到期凭证封闭、复清。
func TestPER0068Restore(t *testing.T) {
	f := records67(t)
	f.finishBatch68(t)
	f.read68(t, true)
	run := freeze68(t, f.f)
	snapshot := run.backup()
	defer clear(snapshot)
	revoked := time.Now().UTC().Truncate(time.Microsecond)
	f.revoke68(t, revoked)
	run.mark("快照后撤权")
	proof := f.purge68(t, run)
	run.mark("快照后撤权清除")
	// 恢复后的旧授权尚未核销，此时禁止直接复清。
	run.restore(snapshot)
	f.rejectEarly68(t, proof)
	run.same(run.mark("拒绝未撤权复清"))
	f.revoke68(t, revoked)
	run.mark("恢复后先补撤权")
	f.reclean68(t, run, proof)
	run.mark("复清及旧凭据拒读")
}

// run68 归档始终限当前 OpenTest 随机模式，冻结清单与密钥独立于待恢复副本。
type run68 struct {
	t      *testing.T              // 当前串行步骤。
	db     *sql.DB                 // 已复核搜索路径的独立池。
	schema string                  // 本次随机模式名。
	fence  migrations.PERFence     // 旧程序与旧消费者各有独立的停用身份。
	at     time.Time               // 单调计时起点。
	before migrations.PERInventory // 冻结账面。
	oid    int64                   // 原对象身份，证明实际重建。
}

// freeze68 旧写者、消费者和未明租约均不能通过安装检查。
func freeze68(t *testing.T, f *fixture) *run68 {
	r := &run68{t: t, at: time.Now()}
	r.db, r.schema = guardDB14(t, f)
	if !regexp.MustCompile(`^plat_[a-z2-7]+$`).MatchString(r.schema) {
		t.Fatal("测试模式无效")
	}
	r.fence = guardFence14(t, r.db, r.schema)
	r.fence.Retired = append(r.fence.Retired, guardFence14(t, r.db, r.schema).Retired...)
	r.fence.Version = "0010"
	// 先证明未冻结及在途检查有效，不能只验正例。
	f1, f2 := r.fence, r.fence
	f1.Frozen, f2.InFlight = false, 1
	if migrations.VerifyPERFence(t.Context(), r.db, f1) == nil || migrations.VerifyPERFence(t.Context(), r.db, f2) == nil {
		t.Fatal("未停写仍可升级")
	}
	ensure(t, migrations.VerifyPERFence(t.Context(), r.db, r.fence))
	r.verifyIdle()
	return r
}

// verifyIdle 等待全部在途清零后才登记冻结水位。
func (r *run68) verifyIdle() {
	r.before = r.mark("冻结与旧角色核查")
	for _, row := range r.before.Tenants {
		if row.Leases != 0 {
			r.t.Fatal("尚有租约，禁止继续")
		}
	}
}

// mark 按步骤单独输出耗时、受理和资料行数及企业摘要，永不回传原始行。
func (r *run68) mark(step string) migrations.PERInventory {
	inv, err := migrations.CapturePER(r.t.Context(), r.db)
	ensure(r.t, err)
	if len(inv.Tenants) == 0 {
		r.t.Fatal("缺少企业盘点结果")
	}
	var counts string
	const q = `SELECT json_build_array((SELECT count(*) FROM hcm_command),(SELECT count(*) FROM hcm_event),
 (SELECT count(*) FROM hcm_per_secret),(SELECT count(*) FROM hcm_per_secret WHERE cipher IS NOT NULL),
 (SELECT count(*) FROM hcm_per_retention WHERE state='OPEN'),(SELECT count(*) FROM hcm_person_binding WHERE ended_at IS NULL))::text`
	ensure(r.t, r.db.QueryRowContext(r.t.Context(), q).Scan(&counts))
	// 只将汇总账面用于恢复核对。
	r.t.Logf("%s 含核对 %s 命令/事件/资料/密文/开放用途/有效绑定 %s", step, time.Since(r.at), counts)
	for _, row := range inv.Tenants {
		r.t.Logf("企业 %d 人数 %d 摘要 %s", row.Tenant, row.People, row.Digest)
	}
	r.at = time.Now()
	return inv
}

// rejectLegacyDraft 未核的历史载荷阻断真实切换，旧口收口另用隔离进程模拟。
func (r *run68) rejectLegacyDraft() {
	trial, err := migrations.ReconcilePER(r.t.Context(), r.db, 1, r.fence)
	ensure(r.t, err)
	if trial.Gaps["IMMUTABLE"] == 0 {
		r.t.Fatal("未识别待核旧稿")
	}
	if r.activate(r.before) == nil {
		r.t.Fatal("未核旧稿绕过安装检查")
	}
	r.same(r.mark("旧稿阻断且无变更"))
}

// activate 仅在隔离模式提交测试许可，明确拒绝兼容建表回调。
func (r *run68) activate(restored migrations.PERInventory) error {
	p := migrations.PERPermit{Database: "plat_test", Schema: r.schema, Fence: r.fence, Before: r.before, Restored: restored,
		Expires: time.Now().Add(time.Minute).Unix(), Created: r.before.Fingerprint, Installed: migrations.PERGuardFingerprint()}
	p.Fence.Version = "0011"
	return migrations.PreparePER(r.t.Context(), r.db, p, func() error { r.t.Fatal("误入旧建表"); return nil })
}

// disabled68 与 0018 复用逐口三种身份断言，不重写权限判定。
func disabled68(t *testing.T, a *approvalEnv, entries map[string]object) {
	for path, q := range entries {
		actor := a.reader
		if q["change"] != nil {
			actor = a.fixture
		}
		checkDisabled18(t, "enterprise-personnel/"+path, q, [2]*fixture{a.checker, actor})
	}
}

// lookup68 原命令可回查但不能重建，拒绝换身份、异义及重新送审。
func lookup68(t *testing.T, a *approvalEnv, entries map[string]object) {
	create := entries["drafts/create"]
	lookup := object{"operation": "CreatePersonnelDraft", "draft": create}
	got := a.reader.call(t, legacyLookup18, lookup, 200)
	if got["revisionId"] == nil || got["revisionId"] != entries["drafts/preview"]["revisionId"] || got["data"] != nil {
		t.Fatal("原受理回查不符")
	}
	a.checker.call(t, legacyLookup18, lookup, 403)
	a.reader.call(t, draftPath+"create", create, 409)
	// 在新实例上复验同一原请求，不以任意冲突冒充停用。
	if a.reader.call(t, draftPath+"save", entries["drafts/save"], 409)["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("重启后旧写复活")
	}
	create["sourceKey"] = "other"
	a.reader.call(t, legacyLookup18, lookup, 404)
	save := entries["drafts/save"]
	read := object{"operation": "SavePersonnelDraft", "draft": save}
	a.reader.call(t, legacyLookup18, read, 200)
	save["data"] = object{"staffNo": "0009"}
	a.reader.call(t, legacyLookup18, read, 409)
}

// object 只取本模式内受保护表的实际目录编号。
func (r *run68) object() int64 {
	var oid int64
	ensure(r.t, r.db.QueryRowContext(r.t.Context(), `SELECT 'hcm_command'::regclass::oid::bigint`).Scan(&oid))
	return oid
}

// backup 只归档应用刚创建的模式，失败不记录 pg_dump 返回的载荷。
func (r *run68) backup() []byte {
	r.oid = r.object()
	b, err := pgTool67(r.t, "pg_dump", "-w", "-Fc", "--no-owner", "--no-privileges", "--strict-names", "--schema", r.schema).Output()
	if err != nil || len(b) == 0 {
		r.t.Fatal("隔离备份失败")
	}
	r.same(r.mark("备份后比对"))
	return b
}

// restore 验证目标和归档归属，限定模式、单事务替换；只接收本次内存归档。
func (r *run68) restore(snapshot []byte) migrations.PERInventory {
	ensure(r.t, migrations.VerifyPERFence(r.t.Context(), r.db, r.fence))
	cmd := pgTool67(r.t, "pg_restore", "-w", "--dbname=plat_test", "--no-owner", "--no-privileges", "--single-transaction", "--clean", "--if-exists", "--schema", r.schema)
	cmd.Stdin = bytes.NewReader(snapshot)
	if cmd.Run() != nil || r.oid == r.object() {
		r.t.Fatal("隔离恢复失败或未重建")
	}
	restored := r.mark("恢复并核对原账")
	r.same(restored)
	return restored
}

// same 结构版本、目录和每个企业的数据均须一致。
func (r *run68) same(got migrations.PERInventory) {
	if got.Stage != r.before.Stage || got.Fingerprint != r.before.Fingerprint || len(migrations.PERDrift(r.before, got)) != 0 {
		r.t.Fatal("恢复清单与实际账面不同")
	}
}

// TestPER0068Gate 无历史缺口的独立基线真实恢复后才允许启用保护，旧安装依据不能重用。
func TestPER0068Gate(t *testing.T) {
	f := perFixture(t)
	r := freeze68(t, f)
	snapshot := r.backup()
	defer clear(snapshot)
	restored := r.restore(snapshot)
	ensure(t, r.activate(restored))
	current := r.mark("恢复后安装保护")
	if current.Stage != "0011" || current.Fingerprint != migrations.PERGuardFingerprint() || r.activate(restored) == nil {
		t.Fatal("保护版本或旧许可复用错误")
	}
	// 旧写者和消费者均须继续禁止登录。
	ensure(t, migrations.VerifyPERFence(t.Context(), r.db, r.fence))
	r.before = current
	r.same(r.mark("拒绝旧许可后核对"))
}

// finishBatch68 归档前核销夹具内唯一在途任务，不把过期当成已处理。
func (f *recordsLab67) finishBatch68(t *testing.T) {
	ensure(t, roles.AttemptTransaction(f.ctx, f.store.DB, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnelJob(f.ctx, tx, f.batch, nil); err != nil {
			return err
		}
		return tx.HcmPerBatch.UpdateOneID(f.batch.ID).AddVersion(1).SetState("COMPLETED").SetFinishedAt(time.Now()).ClearLeaseUntil().Exec(f.ctx)
	}).Err)
}

// read68 通过资料仓储在每次读取时查库内绑定；不能用静态拒绝替代撤权。
func (f *recordsLab67) read68(t *testing.T, allowed bool) {
	f.store.Authorize = func(ctx context.Context, tx *ent.Tx, q data.SecretRead) (string, error) {
		b, err := tx.HcmPersonBinding.Get(ctx, q.Binding)
		if err != nil || b.UserID != q.User || b.EndedAt != nil {
			return "", roles.ErrForbidden
		}
		return strings.Repeat("d", 64), nil
	}
	// 仓储须同时验证解出的内容和拒读时零返回。
	raw, err := f.store.Read(f.ctx, f.id)
	defer clear(raw)
	if allowed && (err != nil || string(raw) != f.markers["ID"]) {
		t.Fatal("基线无法核读合成资料")
	}
	if !allowed && (err == nil || len(raw) != 0) {
		t.Fatal("撤权后读到旧资料")
	}
}

// revoke68 在恢复副本未开放时，先按快照外记录的同一截止时间结束原绑定。
func (f *recordsLab67) revoke68(t *testing.T, when time.Time) {
	ensure(t, roles.AttemptTransaction(f.ctx, f.store.DB, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(f.ctx, tx, f.store.Session, roles.AccountOperation{}); err != nil {
			return err
		}
		if err := tx.HcmPersonBinding.UpdateOneID(f.id.Binding).SetEndedAt(when).Exec(f.ctx); err != nil {
			return err
		}
		return tx.HcmAccountEpoch.UpdateOneID(7).AddVersion(1).Exec(f.ctx)
	}).Err)
	// 回读截止时刻并检查撤权没有跳过封闭直接删件。
	b := f.store.DB.HcmPersonBinding.GetX(f.ctx, f.id.Binding)
	row := f.store.DB.HcmPerSecret.GetX(f.ctx, f.id.Ref.ID)
	if b.EndedAt == nil || !b.EndedAt.Equal(when) || !f.hasCipher68(row.ID) || row.EraseState != "OPEN" {
		t.Fatal("撤权前后原件或授权状态不符")
	}
	f.read68(t, false)
}

// expire68 使用合成的到期核定，逐份关联本次锁定版本。
type expire68 struct{}

// Classify 不实现其他批次的人员计期规则。
func (expire68) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	result := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		result[u] = data.PurgeExpired
	}
	return result, nil
}

// rejectEarly68 恢复后未补撤权不得进入封闭或清除。
func (f *recordsLab67) rejectEarly68(t *testing.T, proof *copy68) {
	r := data.PurgeRepo{Store: f.store, Clock: expire68{}, Record: proof.record, Guard: f.guard68, Journal: proof.journalServer56}
	if _, err := r.Seal(f.ctx, f.id.Ref); err == nil || f.store.DB.HcmEvent.Query().CountX(f.ctx) != 0 {
		t.Fatal("未撤权已触发清除")
	}
}

// purge68 先封读，模拟删除回执失败，再按原代次重试两次。
func (f *recordsLab67) purge68(t *testing.T, run *run68) *copy68 {
	proof := &copy68{journalServer56: newJournalServer56(), f: f}
	r := data.PurgeRepo{Store: f.store, Clock: expire68{}, Record: proof.record, Guard: f.guard68, Journal: proof.journalServer56}
	key, err := r.Seal(f.ctx, f.id.Ref)
	ensure(t, err)
	if key.Epoch != 1 {
		t.Fatal("未封闭原件")
	}
	run.mark("封闭原件")
	f.interrupt68(t, r, key)
	run.mark("回执故障及拒读")
	f.retry68(t, r, key, false)
	return proof
}

// interrupt68 只在仓储副本中断回执，原件必须保留且不可读取。
func (f *recordsLab67) interrupt68(t *testing.T, interrupted data.PurgeRepo, key per.PurgeKey) {
	interrupted.Record = func(context.Context, *ent.Tx, data.PurgeEvent) error { return errors.New("合成回执中断") }
	if _, err := interrupted.Prepare(f.ctx, key); err == nil {
		t.Fatal("无回执仍删除")
	}
	row := f.store.DB.HcmPerSecret.GetX(f.ctx, key.ID)
	if row.EraseState != "SEALED" || !f.hasCipher68(row.ID) {
		t.Fatal("删除回滚后未保持封闭")
	}
	f.read68(t, false)
}

// retry68 回执恢复只核销一次，原凭证继续拒读。
func (f *recordsLab67) retry68(t *testing.T, r data.PurgeRepo, key per.PurgeKey, replay bool) {
	done, err := r.Prepare(f.ctx, key)
	ensure(t, err)
	again, err := r.Prepare(f.ctx, key)
	ensure(t, err)
	want := per.PurgeOrder{Key: key, Action: per.PurgeDone, Replay: replay}
	if done != want {
		t.Fatal("清除指令或首笔重放状态错误")
	}
	want.Replay = true
	if again != want {
		t.Fatal("复清重试不一致")
	}
	f.checkPurged68(t)
}

// guard68 撤权记录未补齐时，清除入口不确认恢复核查完成。
func (f *recordsLab67) guard68(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	b, err := tx.HcmPersonBinding.Get(ctx, f.id.Binding)
	if err != nil || b.EndedAt == nil || k.ID != f.id.Ref.ID || k.UID != f.id.Ref.UID {
		return per.PurgeScope{}, roles.ErrForbidden
	}
	return per.PurgeScope{Verified: true, Certificate: true, Locations: per.AllPurgeLocations}, nil
}

// receipt68 仅记录两类受控事件，同一事务失败时无独立回执。
func (f *recordsLab67) receipt68(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) error {
	if e.Key.ID != f.id.Ref.ID || e.Key.Epoch != 1 || e.Stage != "SEALED" && e.Stage != "PURGED" {
		return roles.ErrForbidden
	}
	return tx.HcmEvent.Create().SetTenantID(1).SetBookID(2).SetActorKey("synthetic").SetTraceID(rand.Text()).
		SetEventCode("PER_" + e.Stage).SetObjectKey("synthetic").SetOutcome("COMPLETED").SetDetails([]byte("{}")).Exec(ctx)
}

// checkPurged68 再验密文、回执、用途和其他仍应保留的副本。
func (f *recordsLab67) checkPurged68(t *testing.T) {
	db := f.store.DB
	row := db.HcmPerSecret.GetX(f.ctx, f.id.Ref.ID)
	if row.EraseState != "PURGED" || !db.HcmPerSecret.Query().Where(secret.ID(row.ID), secret.CipherIsNil()).ExistX(f.ctx) || row.PurgedAt == nil || row.ObjectKey != nil {
		t.Fatal("复清后仍有残件")
	}
	events := db.HcmEvent.Query().Order(ent.Asc("id")).AllX(f.ctx)
	if len(events) != 2 || events[0].EventCode != "PER_SEALED" || events[1].EventCode != "PER_PURGED" {
		t.Fatal("清除回执错误")
	}
	// 恢复和删除都不能使旧链接获权，其他手机件仍须保留。
	f.read68(t, false)
	if !f.hasCipher68(f.phone.Ref.ID) || db.HcmPerViewLog.Query().CountX(f.ctx) != 1 {
		t.Fatal("误删其他用途或产生额外查阅")
	}
	f.database()
}

// hasCipher68 直接验证库内载体，避免以可空字节的扫描指针推断实际值。
func (f *recordsLab67) hasCipher68(id int64) bool {
	return f.store.DB.HcmPerSecret.Query().Where(secret.ID(id), secret.CipherNotNil()).ExistX(f.ctx)
}
