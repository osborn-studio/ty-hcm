//go:build perlive && linux

// 本文件组织真实停服、恢复、重登、原号回查及重新启用写入的验收场景。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"maps"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// perRestoreRun 保存本次演练的隔离连接、原指令、冻结快照和计时边界。
type perRestoreRun struct {
	a        *approvalEnv             // 复用名册、入职及独立审批夹具
	spec     object                   // 已核准的入职事实和到岗日
	pending  object                   // 已生效但客户端未收到结果的原始指令
	source   *sql.DB                  // perFaultDB 核实过的源随机模式连接
	schema   string                   // 本轮源与目标共用的随机模式名
	target   string                   // 已严格校验的独立恢复库地址
	lab      *perLabService           // 本次场景拥有的真实服务进程
	stale    perRestoreSessions       // 停服前三个身份的旧会话
	before   perRestoreSnapshot       // 原库冻结后的完整数据库摘要
	restored perRestoreSnapshot       // 恢复库重新启用业务写前的完整数据库摘要
	files    perRestoreRecoveredFiles // 独立恢复材料目录及文件数
	// RPO 使用快照内数据库时间，backupMS 与 RTO 仍使用同一单调时钟。
	commandLoss time.Duration // 最新命令在源端与恢复端的实际时间差
	eventLoss   time.Duration // 最新事件在源端与恢复端的实际时间差
	frozen      time.Time     // 停服和 RTO 的共同起点
	backed      time.Time     // 数据库、文件备份及冻结复核均完成的时刻
}

// TestPERAcceptanceRestore 在独立恢复库完成真实备份恢复和业务重验。
func TestPERAcceptanceRestore(t *testing.T) {
	r := perRestoreNewRun(t)
	r.freeze(t)
	r.restart(t)
	r.verify(t)
}

// perRestoreNewRun 先准备业务事实和恢复目标，再记录冻结前旧会话。
func perRestoreNewRun(t *testing.T) *perRestoreRun {
	t.Helper()
	a, spec, pending := perRestoreScenario(t)
	source, schema := perFaultDB(t, a.fixture)
	target := perRestorePrepareTarget(t, source, schema)
	// 会话副本必须先于连接切换保留，进程本身来自原夹具登记。
	stale, lab := perRestoreCaptureSessions(a), perRestoreLab(t, a)
	return &perRestoreRun{a: a, spec: spec, pending: pending, source: source,
		schema: schema, target: target, stale: stale, lab: lab}
}

// perRestoreScenario 预览前授予名册，断连后确认可见并在备份前撤销。
func perRestoreScenario(t *testing.T) (*approvalEnv, object, object) {
	t.Helper()
	a := rosterFixture(t)
	// checker 授权必须先于后续审批及执行预览，避免证明失效。
	grant := perDirect(t, a.fixture, a.account, "roster")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	pending := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	// 与既有断连用例一致，后端已提交但客户端不知道结果。
	disconnectOnboard(t, a.reader, pending)
	perRestoreRevokeChecker(t, a, spec["arrivalDate"], grant)
	return a, spec, pending
}

// perRestoreRevokeChecker 实查另一 checker 的授予和撤销，保留拒写断言。
func perRestoreRevokeChecker(t *testing.T, a *approvalEnv, day any, grant object) {
	t.Helper()
	q := object{"day": day}
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	a.checker.call(t, rosterPath+"detail", target, 200)
	// 名册查阅权不能派生备注写入权。
	a.checker.call(t, rosterPath+"note", object{"target": target, "requestId": "restore-deny",
		"expectedVersion": "1", "updateMask": "note", "note": "未授权"}, 403)
	revoke := directRequest(t, a.fixture, a.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	a.checker.call(t, rosterPath+"detail", target, 403)
}

// freeze 只停止本次真实服务，再执行只读核账、备份和独立恢复。
func (r *perRestoreRun) freeze(t *testing.T) {
	t.Helper()
	r.frozen = time.Now()
	r.lab.stop(t)
	perRestorePortClosed(t, r.lab)
	archive := r.backup(t)
	r.restore(t, archive)
}

// backup 同时保全数据库和合成文件，备份期间源数据不得变化。
func (r *perRestoreRun) backup(t *testing.T) string {
	t.Helper()
	before := perRestoreCapture(t, r.source, r.schema)
	archive := perRestoreDump(t, perLabDSN(t), r.schema)
	r.files = perRestoreBackupFiles(t)
	after := perRestoreCapture(t, r.source, r.schema)
	perRestoreCompare(t, before, after)
	// 备份核对耗时计到数据库、文件及冻结复核全部完成。
	r.before, r.backed = before, time.Now()
	return archive
}

// restore 不清理或覆盖对象，恢复后立即以同一口径核账。
func (r *perRestoreRun) restore(t *testing.T, archive string) {
	t.Helper()
	perRestoreApply(t, r.target, archive)
	r.restored = perRestoreTargetSnapshot(t, r.target, r.schema)
	perRestoreCompare(t, r.before, r.restored)
}

// restart 切换新库及恢复文件，启动真实服务并使全部旧会话失效。
func (r *perRestoreRun) restart(t *testing.T) {
	t.Helper()
	t.Setenv("PLAT_DSN", r.target)
	t.Setenv("PLAT_PER_MATERIAL_DIR", r.files.material)
	t.Setenv("PLAT_PER_SOURCE_DIR", r.files.source)
	r.switchDB(t)
	r.lab.start(t)
	r.stale.check(t)
	r.relogin(t)
}

// switchDB 让后续 Ent 和 SQL 回读明确使用恢复库，不重新初始化模式。
func (r *perRestoreRun) switchDB(t *testing.T) {
	t.Helper()
	restored, err := localdb.Open(t.Context(), r.target)
	ensure(t, err)
	t.Cleanup(restored.Close)
	// 登记关系同步改向，测试清理只移除新连接对应的本实例。
	perLabRegistry.CompareAndDelete(r.a.db, r.lab)
	perLabRegistry.Store(restored, r.lab)
	r.a.db, r.a.reader.db, r.a.checker.db = restored, restored, restored
	r.a.dir = r.files.source
}

// relogin 管理员、经办人和 checker 分别通过真实登录取得新会话。
func (r *perRestoreRun) relogin(t *testing.T) {
	t.Helper()
	r.a.token = perLoginHTTP(t, r.a.fixture, r.a.login).token
	r.a.reader = perLoginHTTP(t, r.a.reader, r.a.reader.login)
	r.a.checker = perLoginHTTP(t, r.a.checker, r.a.checker.login)
}

// verify 复核身份范围、撤权、幂等回查以及恢复后的真实写入。
func (r *perRestoreRun) verify(t *testing.T) {
	t.Helper()
	r.identities(t)
	r.replay(t)
	verifyOnboard(t, r.a)
	r.write(t)
	r.report(t, time.Since(r.frozen))
}

// identities 核对本人身份、一店名册范围及 checker 撤权仍然有效。
func (r *perRestoreRun) identities(t *testing.T) {
	t.Helper()
	if r.a.call(t, "me", nil, 200)["username"] != "operator" {
		t.Fatal("恢复后的管理员本人身份不符")
	}
	if r.a.reader.call(t, "me", nil, 200)["username"] != r.a.reader.login["username"] {
		t.Fatal("恢复后的经办人本人身份不符")
	}
	if r.a.checker.call(t, "me", nil, 200)["username"] != r.a.checker.login["username"] {
		t.Fatal("恢复后的审批人本人身份不符")
	}
	// 名册行与 checker 拒绝分别证明本人范围和撤权。
	page := rosterQuery(t, r.a.reader, object{"day": r.spec["arrivalDate"]})
	checkDaily(t, r.a, page)
	denyRoster(t, r.a.checker, object{"day": r.spec["arrivalDate"]})
}

// replay 原号只回查 APPLIED，异号异义冲突且不得增加人员事实。
func (r *perRestoreRun) replay(t *testing.T) {
	t.Helper()
	got := r.a.reader.call(t, approvalPath+"change", r.pending, 200)
	if got["execution"] != "APPLIED" {
		t.Fatal("恢复后原指令没有返回已生效结果")
	}
	conflict := maps.Clone(r.pending)
	conflict["requestId"] = rand.Text()
	r.a.reader.call(t, approvalPath+"change", conflict, 409)
	// 所有计数都经恢复库 Ent 连接读取，避免误查源库。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), r.a.db.Client
	if db.HcmPerPerson.Query().CountX(ctx) != 1 || db.HcmPerEmployment.Query().CountX(ctx) != 1 ||
		db.HcmPerSegment.Query().CountX(ctx) != 1 || db.HcmPerEffect.Query().CountX(ctx) != 1 {
		t.Fatal("原号回查或异号冲突产生了重复人事事实")
	}
}

// write 重新启用一笔备注写入，并从恢复库核实持久化结果。
func (r *perRestoreRun) write(t *testing.T) {
	t.Helper()
	const note = "恢复后重新启用写入"
	in := noteInput(t, r.a, r.spec["arrivalDate"])
	in["note"] = note
	got := r.a.reader.call(t, rosterPath+"note", in, 200)
	if got["note"] != note || got["version"] != "2" {
		t.Fatal("恢复后的写入回读不符")
	}
	// 回读人员原值确保新写入确实落在恢复库。
	ctx := viewer.NewSystemViewerContext(t.Context())
	saved := r.a.db.Client.HcmPerPerson.Query().OnlyX(ctx).Note
	if saved == nil || *saved != note {
		t.Fatal("恢复后的写入未持久化到恢复库")
	}
}

// report 分开输出实测丢失窗口、备份核对耗时及完整恢复验证时长。
func (r *perRestoreRun) report(t *testing.T, rto time.Duration) {
	t.Helper()
	rpo := r.measureRPO(t)
	backup := r.backed.Sub(r.frozen)
	if backup < 0 {
		t.Fatal("备份核对计时异常")
	}
	// RPO 与 RTO 均保留原有时限校验。
	if rpo < 0 || rpo >= 24*time.Hour {
		t.Fatalf("实际 RPO 超出目标：%dms", rpo.Milliseconds())
	}
	if rto < 0 || rto >= 4*time.Hour {
		t.Fatalf("实际 RTO 超出目标：%dms", rto.Milliseconds())
	}
	r.logReport(t, backup, rto, rpo)
}

// measureRPO 分别计算命令和事件的实际恢复差值，取两者较差窗口。
func (r *perRestoreRun) measureRPO(t *testing.T) time.Duration {
	t.Helper()
	before, after := r.before.latest, r.restored.latest
	r.commandLoss = before.command.createdAt.Sub(after.command.createdAt)
	r.eventLoss = before.event.createdAt.Sub(after.event.createdAt)
	if r.commandLoss < 0 || r.eventLoss < 0 {
		t.Fatal("恢复点晚于原库最新提交时间，RPO 不得为负数")
	}
	return max(r.commandLoss, r.eventLoss)
}

// logReport 仅记录恢复点标识、时间和间隔，不输出任何业务载荷。
func (r *perRestoreRun) logReport(t *testing.T, backup, rto, rpo time.Duration) {
	t.Helper()
	before, after := r.before.latest, r.restored.latest
	t.Logf("恢复点 命令 sourceID=%d restoredID=%d sourceAt=%s restoredAt=%s lossMS=%d",
		before.command.id, after.command.id, before.command.createdAt.Format(time.RFC3339Nano),
		after.command.createdAt.Format(time.RFC3339Nano), r.commandLoss.Milliseconds())
	t.Logf("恢复点 事件 sourceID=%d restoredID=%d sourceAt=%s restoredAt=%s lossMS=%d",
		before.event.id, after.event.id, before.event.createdAt.Format(time.RFC3339Nano),
		after.event.createdAt.Format(time.RFC3339Nano), r.eventLoss.Milliseconds())
	t.Logf("恢复演练 关键表=%d 文件=%d 序列=%d RPO=%dms backupMS=%d RTO=%dms",
		len(r.before.tables), r.files.count, len(r.before.sequences), rpo.Milliseconds(), backup.Milliseconds(), rto.Milliseconds())
}

// perRestoreSessions 以值副本保留三个身份的旧令牌。
type perRestoreSessions struct {
	admin   fixture // 原管理员会话
	reader  fixture // 原经办人会话
	checker fixture // 原独立 checker 会话
}

// perRestoreCaptureSessions 在覆盖任何令牌前保存旧会话。
func perRestoreCaptureSessions(a *approvalEnv) perRestoreSessions {
	return perRestoreSessions{admin: *a.fixture, reader: *a.reader, checker: *a.checker}
}

// check 三个旧会话在恢复后的真实服务上均须返回 401。
func (s perRestoreSessions) check(t *testing.T) {
	t.Helper()
	s.admin.call(t, "me", nil, 401)
	s.reader.call(t, "me", nil, 401)
	s.checker.call(t, "me", nil, 401)
}

// perRestoreLab 只取得当前源库登记的本次真实服务。
func perRestoreLab(t *testing.T, a *approvalEnv) *perLabService {
	t.Helper()
	value, ok := perLabRegistry.Load(a.db)
	if !ok {
		t.Fatal("当前恢复场景没有登记真实服务")
	}
	lab, ok := value.(*perLabService)
	if !ok {
		t.Fatal("真实服务登记类型异常")
	}
	return lab
}
