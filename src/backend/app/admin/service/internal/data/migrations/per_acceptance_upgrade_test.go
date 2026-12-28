// B1 随机副本通过可逆冲突验收人事迁移的原子失败、恢复与重复应用。
package migrations

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// TestPERAcceptanceUpgrade 验证真实 Ent 升级遇冲突整笔回滚，移除冲突后可重复恢复。
func TestPERAcceptanceUpgrade(t *testing.T) {
	db := legacyPeopleDB(t)
	checkOK(t, migrate.NewSchema(entsql.OpenDB(dialect.Postgres, db)).Create(t.Context()))
	verifyPriorPeople(t, db)
	// 同名普通索引只制造可逆冲突，不修改任何业务行或既有表结构。
	mustExec(t, db, `CREATE INDEX ex_per_identifier_staff ON hcm_per_identifier(tenant_id)`)
	err := Apply(t.Context(), db)
	requirePERAcceptanceConflict(t, err)
	verifyPERAcceptanceRollback(t, db)
	verifyPriorPeople(t, db)
	// 仅移除本次合成冲突，再连续执行两次真实增量迁移。
	mustExec(t, db, `DROP INDEX ex_per_identifier_staff`)
	checkOK(t, Apply(t.Context(), db))
	checkOK(t, Apply(t.Context(), db))
	// 恢复不得自动认领人员，原组织绑定和稳定主键必须保留。
	checkNoClaim(t, db)
	verifyPriorPeople(t, db)
	checkBatchSchema(t, db)
	verifyPERAcceptanceRelations(t, db)
}

// requirePERAcceptanceConflict 精确核对迁移阶段、SQLSTATE 和冲突对象。
func requirePERAcceptanceConflict(t *testing.T, err error) {
	t.Helper()
	var pgErr *pq.Error
	if !errors.As(err, &pgErr) {
		t.Fatalf("迁移冲突未返回 PostgreSQL 错误: %v", err)
	}
	want := `relation "ex_per_identifier_staff" already exists`
	if pgErr.Code != "42P07" || pgErr.Message != want {
		t.Fatalf("迁移冲突错误不精确: %v", err)
	}
	// 错误链还必须明确定位到人员与号码安装阶段。
	if !strings.HasPrefix(err.Error(), "人员与号码约束: ") {
		t.Fatalf("迁移阶段不正确: %v", err)
	}
}

// verifyPERAcceptanceRollback 核对各阶段新增对象均未残留且合成冲突仍在。
func verifyPERAcceptanceRollback(t *testing.T, db *sql.DB) {
	t.Helper()
	var intact bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 NOT EXISTS(SELECT FROM pg_constraint WHERE connamespace=current_schema()::regnamespace
	  AND conname IN ('ex_per_policy_period','ck_per_person','fk_per_segment_employment','ck_per_batch'))
	 AND NOT EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ux_hcm_per_request')
	 AND EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ex_per_identifier_staff')`).Scan(&intact))
	if !intact {
		t.Fatal("迁移失败后残留部分约束、索引或丢失测试冲突")
	}
}

// verifyPERAcceptanceRelations 用系统目录核对关键约束和实际引用关系。
func verifyPERAcceptanceRelations(t *testing.T, db *sql.DB) {
	t.Helper()
	var valid bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT
	 EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='ck_per_person' AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='ex_per_identifier_staff' AND contype='x' AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_employment'::regclass AND conname='fk_per_employment_person' AND confrelid='hcm_per_person'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_org' AND confrelid='sys_org_units'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='hcm_per_item'::regclass AND conname='fk_per_item_group' AND confrelid='hcm_per_group'::regclass AND convalidated)
	 AND EXISTS(SELECT FROM pg_indexes WHERE schemaname=current_schema() AND indexname='ux_hcm_per_request')`).Scan(&valid))
	if !valid {
		t.Fatal("恢复后关键约束、实际关系或人事请求索引缺失")
	}
}

// TestPER0068Upgrade 初装与冻结版本必须收敛，失败重来不得改派旧任务或重记事件。
func TestPER0068Upgrade(t *testing.T) {
	start := time.Now()
	empty := isolatedDB(t)
	requirePER0003Inventory(t, empty, "EMPTY")
	orgInstall(t, empty)
	requirePER0003SameFingerprint(t, PERGuardFingerprint(), repeatGuard9(t, empty))
	// 旧版从未扩列的 0010 开始，而非清空现行表。
	t.Logf("空库安装及复装 %s", time.Since(start))
	start = time.Now()
	db := source68(t)
	before := inventory68(t, db, per0010TrustedFingerprint)
	t.Logf("旧库准备及盘点 %s", time.Since(start))
	upgradePERStore(t, db)
	before.compare(t, db, "兼容扩展", per0007TrustedFingerprint)
	interrupt68(t, db)
	before.compare(t, db, "提交前故障回滚", per0007TrustedFingerprint)
	checkOK(t, applyPERGuard(t.Context(), db))
	before.compare(t, db, "重新安装", PERGuardFingerprint())
	repeat68(t, db)
	before.compare(t, db, "重启重装", PERGuardFingerprint())
}

// source68 同号跨企业、原授权凭据、指定任务、命令及回执全部来自现有合成夹具。
func source68(t *testing.T) *sql.DB {
	db := priorPER0004(t)
	seedBaseOrg(t, db)
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERAudit(t, db)
	per0004OrgCase(t, db, 41)
	per0004WriteDesignated(t, db, 41)
	insertPER0004LegacyCredential(t, db)
	return db
}

// balance68 账面比较只剔除已另行逐步校验的结构指纹。
type balance68 struct {
	rows []PERTenantInventory // 每家企业的水位和摘要。
	at   time.Time            // 以上一阶段完成的单调时钟计时。
}

// inventory68 同时核对历史主键、待办、事件与人员，拒绝缺少任一类样本。
func inventory68(t *testing.T, db *sql.DB, expected string) balance68 {
	inv := captureTrial8(t, db)
	requirePER0003SameFingerprint(t, expected, inv.Fingerprint)
	const count = `SELECT (SELECT count(*) FROM hcm_per_person),
 (SELECT count(*) FROM hcm_task WHERE state='OPEN'),(SELECT count(*) FROM hcm_command),
 (SELECT count(*) FROM hcm_event e JOIN hcm_command c ON e.command_id=c.id AND e.trace_id=c.trace_id)`
	var people, tasks, commands, events int
	checkOK(t, db.QueryRowContext(t.Context(), count).Scan(&people, &tasks, &commands, &events))
	if people != 3 || tasks != 1 || commands != 3 || events != 3 || len(inv.Tenants) != 2 {
		t.Fatal("旧版人员、待办或回执不足")
	}
	t.Logf("目录 %s 人员/待办/命令/事件 %d/%d/%d/%d", inv.Fingerprint, people, tasks, commands, events)
	// 只输出合成账面摘要，禁止打印整行或凭据。
	for i, r := range inv.Tenants {
		t.Logf("企业 %d 人数 %d 水位 %d 摘要 %s", r.Tenant, r.People, r.Watermark, r.Digest)
		inv.Tenants[i].Fingerprint = ""
	}
	return balance68{inv.Tenants, time.Now()}
}

// compare 实际身份、绑定与旧凭据另行核对，兼容默认值不能改变授权。
func (b *balance68) compare(t *testing.T, db *sql.DB, step, expected string) {
	t.Helper()
	got := inventory68(t, db, expected)
	if !slices.Equal(b.rows, got.rows) {
		t.Fatal(step, "企业账面改变")
	}
	per0004RequireDesignated(t, db, 41)
	per0004RequirePoolMode(t, db, 41)
	requirePER0004LegacyCredential(t, readPER0004LegacyCredential(t, db))
	t.Logf("%s 含核对 %s", step, time.Since(b.at))
	b.at = time.Now()
}

// interrupt68 在保护事务已装入全部对象但尚未提交时制造确定的数据库错误。
func interrupt68(t *testing.T, db *sql.DB) {
	objects := rollbackObjects9(t, db)
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	checkOK(t, installGuarded(t.Context(), tx))
	// PostgreSQL 必须真实进入事务失败态，不能以空回滚替代。
	_, err = tx.ExecContext(t.Context(), "SELECT 1 / $1::integer", 0)
	var problem *pq.Error
	if !errors.As(err, &problem) || problem.Code != "22012" {
		t.Fatal("未到达预期中断点")
	}
	checkOK(t, tx.Rollback())
	if rollbackObjects9(t, db) != objects {
		t.Fatal("失败后原索引或触发器被替换")
	}
}

// repeat68 同一安装重试，再模拟进程重启重装，并核对不可重建的索引身份。
func repeat68(t *testing.T, db *sql.DB) {
	seat, secret := seatIndex6(t, db), secretIndexID(t, db)
	requirePER0003SameFingerprint(t, PERGuardFingerprint(), repeatGuard9(t, db))
	if seat != seatIndex6(t, db) || secret != secretIndexID(t, db) {
		t.Fatal("重装替换了已核准索引")
	}
}

// TestPER0068Daily 逐日独立复算闰月交接和名额，重装前后收条与授权来源一致。
func TestPER0068Daily(t *testing.T) {
	start := time.Now()
	db := perAccessDB(t)
	seedWorkChain8(t, db)
	linkDaily68(t, db)
	checkOK(t, execPER0004(t, db, perInsertSeat, 51, 1, 1, 1, "S1", "Q1", "U1", "O1", "A", "1", "HELD", "2028-02-01", "2028-03-01"))
	before := daily68(t, db)
	t.Logf("源链及逐日盘点 %s", time.Since(start))
	// 现有证据链只作隔离目录重装回归，不构成真实停写许可。
	start = time.Now()
	checkOK(t, applyPERGuard(t.Context(), db))
	repeat68(t, db)
	after := daily68(t, db)
	if !slices.Equal(before, after) {
		t.Fatal("重装后逐日事实变化")
	}
	t.Logf("恢复目录并比对逐日账 %s", time.Since(start))
}

// days68 逐日将主职段匹配至当天岗位编制，同一名额只按有效单位计一次。
const days68 = `WITH days AS (
 SELECT DATE '2028-02-01'+n AS day FROM generate_series(0,28) AS n
), facts AS (
 SELECT d.day,s.id,s.employment_id,s.fte,c.limit_count,count(h.id) AS used
 FROM days d JOIN hcm_per_segment s ON s.tenant_id=1 AND s.kind='PRIMARY' AND s.replaced_by IS NULL
 AND daterange(s.valid_from,s.valid_until,'[)') @> d.day
 JOIN hcm_per_capacity c ON c.tenant_id=s.tenant_id AND c.org_id=s.org_id AND c.position_key=s.position_key
 AND c.quota_key=s.quota_key AND c.superseded_by IS NULL AND daterange(c.valid_from,c.valid_until,'[)') @> d.day
 LEFT JOIN hcm_per_seat h ON h.tenant_id=s.tenant_id AND h.quota_key=s.quota_key AND h.state IN ('HELD','USED')
 AND h.superseded_by IS NULL AND daterange(h.valid_from,h.valid_until,'[)') @> d.day
 GROUP BY d.day,s.id,c.limit_count
)
SELECT count(*),count(DISTINCT day),sum(fte::numeric),sum(limit_count-used),
 bool_and(employment_id=31 AND fte::numeric=1 AND used=1 AND
 (id,limit_count)=(CASE WHEN day<DATE '2028-02-16' THEN 41 ELSE 42 END,CASE WHEN day<DATE '2028-02-16' THEN 3 ELSE 2 END))
 FROM facts`

// daily68 既逐日校验，也对账企业摘要、真实来源链与交接回执。
func daily68(t *testing.T, db *sql.DB) []PERTenantInventory {
	t.Helper()
	requireWorkGaps8(t, db, 1, nil)
	requireWorkGaps8(t, db, 2, nil)
	var rows, days, fte, available int
	var match bool
	checkOK(t, db.QueryRowContext(t.Context(), days68).Scan(&rows, &days, &fte, &available, &match))
	if rows != 29 || days != 29 || fte != 29 || available != 44 || !match {
		t.Fatal("交接日人数、份额或余量不符")
	}
	// 指纹在安装时独立断言。
	inv := captureTrial8(t, db)
	t.Logf("企业 1 逐日样本总人日/份额/余量 %d/%d/%d", rows, fte, available)
	for i, row := range inv.Tenants {
		t.Logf("企业 %d 企业摘要 %s", row.Tenant, row.Digest)
		inv.Tenants[i].Fingerprint = ""
	}
	return inv.Tenants
}

// linkDaily68 补齐 0008 只读样本在安装保护时必须具备的核定修订与岗位版本。
func linkDaily68(t *testing.T, db *sql.DB) {
	per0004OrgCase(t, db, 901)
	mustExec(t, db, `INSERT INTO sys_users(id,tenant_id,username) VALUES(3,1,'owner');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(1,1,3)`)
	mustExec(t, db, `INSERT INTO sys_positions(id,tenant_id,name,code,org_unit_id) VALUES
 (11,1,'甲岗','P11',11),(12,1,'乙岗','P12',12)`)
	// 两段都由相应生效日的同一组织版本覆盖。
	mustExec(t, db, `INSERT INTO hcm_org_version
 (id,tenant_id,org_id,kind,name,code,status,valid_from,valid_until,effective_at,approval_id,actor_id,evidence) VALUES
 (11,1,11,'STORE','甲店','A','ON','2028-02-01','2028-03-01','2028-01-31 16:00Z','daily11',1,'approved'),
 (12,1,12,'STORE','乙店','B','ON','2028-02-01','2028-03-01','2028-01-31 16:00Z','daily12',1,'approved')`)
}
