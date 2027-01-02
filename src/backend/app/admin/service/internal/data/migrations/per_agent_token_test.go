// 令牌表只随保护阶段安装。旧版保护库须经签名许可升级，不能被认成新结构。
package migrations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
)

// priorAgentGuard 按上一版的顺序装出没有令牌表的保护库，保留一家有人员的企业。
func priorAgentGuard(t *testing.T) *sql.DB {
	t.Helper()
	db := priorProtection(t)
	prior := []string{incrementGuardDDL, releaseGuardDDL, relationGuardDDL, monthGuardDDL, recutGuardDDL, relationReturnDDL, seatReviewDDL, cardOwnerDDL}
	mustExec(t, db, perInstallSQL(strings.Join(prior, "\n")))
	requireStoredBodies9(t, db, perRelationReturnFingerprint)
	// 真实的旧库在当时安装时已留下验收记录，升级不会再写一次。
	mustExec(t, db, `INSERT INTO hcm_event(tenant_id,trace_id,actor_key,object_key,event_code,outcome,details)
 SELECT id,gen_random_uuid()::text,'PER_INSTALL','0011','PER_GRANTS_VERIFIED','COMPLETED','{}' FROM unnest(ARRAY[1,2]) AS t(id)`)
	return db
}

// agentPermit 以当前账面和一个临时停用账号构造许可。只在本用例的随机模式里有效。
func agentPermit(t *testing.T, db *sql.DB, before PERInventory) PERPermit {
	t.Helper()
	role := "agent_" + strings.ToLower(rand.Text())
	mustExec(t, db, "CREATE ROLE "+pq.QuoteIdentifier(role)+" NOLOGIN")
	t.Cleanup(func() {
		_, err := db.ExecContext(context.WithoutCancel(t.Context()), "DROP ROLE "+pq.QuoteIdentifier(role))
		checkOK(t, err)
	})
	p := PERPermit{Before: before, Restored: before, Expires: time.Now().Add(time.Minute).Unix(),
		Created: before.Fingerprint, Installed: PERGuardFingerprint(), Fence: PERFence{Retired: []string{role}, Version: "0011", Frozen: true}}
	// 库名、模式和安装者都取实际值。
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT current_database(),current_schema(),session_user").Scan(&p.Database, &p.Schema, &p.Fence.Installer))
	return p
}

// agentTableExists 只查当前模式里有没有令牌表。
func agentTableExists(t *testing.T, db *sql.DB) bool {
	t.Helper()
	var found bool
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT to_regclass(current_schema()||'.hcm_agent_token') IS NOT NULL").Scan(&found))
	return found
}

// TestAgentTokenInstall 兼容阶段不建表，保护阶段才建，重复安装不变。
func TestAgentTokenInstall(t *testing.T) {
	db := orgDB(t)
	requireStoredBodies9(t, db, per0007TrustedFingerprint)
	if agentTableExists(t, db) {
		t.Fatal("兼容阶段提前建了令牌表")
	}
	checkOK(t, applyPERGuard(t.Context(), db))
	current := guardFingerprint9(t, db)
	if !agentTableExists(t, db) || current != PERGuardFingerprint() || current == perRelationReturnFingerprint {
		t.Fatal("保护阶段没有装出新结构", current)
	}
	// 重复安装和重启都不改变目录。
	repeatGuard9(t, db)
	requireStoredBodies9(t, db, current)
}

// TestAgentTokenUpgrade 上一版保护库只能凭许可升级，企业账面不变。
func TestAgentTokenUpgrade(t *testing.T) {
	db := priorAgentGuard(t)
	before := requirePER0003Inventory(t, db, "0011")
	if before.Fingerprint == PERGuardFingerprint() || agentTableExists(t, db) {
		t.Fatal("旧版保护库被认成新结构")
	}
	// 没有许可时保持原样。
	if err := PreparePER(t.Context(), db, PERPermit{}, func() error { return errPERGate }); !errors.Is(err, errPERGate) || agentTableExists(t, db) {
		t.Fatal("没有许可仍然升级", err)
	}
	original, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	// 许可锁定原账面，安装后逐企业相同。
	checkOK(t, PreparePER(t.Context(), db, agentPermit(t, db, original), func() error { return errPERGate }))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	checkAgentTenants(t, db, original)
}

// checkAgentTenants 升级以后逐企业核对账面，只有结构指纹不同。
func checkAgentTenants(t *testing.T, db *sql.DB, original PERInventory) {
	t.Helper()
	upgraded, err := CapturePER(t.Context(), db)
	checkOK(t, err)
	for i := range original.Tenants {
		original.Tenants[i].Fingerprint = PERGuardFingerprint()
	}
	if len(original.Tenants) == 0 || !slices.Equal(original.Tenants, upgraded.Tenants) {
		t.Fatal("升级改变了企业账面")
	}
}

// agentCatalog 取出令牌表的列、主键、索引和序列，不含手写约束。
func agentCatalog(t *testing.T, db *sql.DB) []string {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	checkOK(t, err)
	defer func() { checkOK(t, tx.Rollback()) }()
	rows, err := readPERCatalog(t.Context(), tx)
	checkOK(t, err)
	return slices.DeleteFunc(rows, func(row string) bool {
		return !strings.Contains(row, "hcm_agent_token") || strings.HasPrefix(row, "constraint|") && !strings.Contains(row, "pkey")
	})
}

// TestAgentTokenModel 手写脚本和 Ent 模型建出的表必须同构，防止两边各改一处。
func TestAgentTokenModel(t *testing.T) {
	guarded := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), guarded))
	model := isolatedDB(t)
	tables, err := schema.CopyTables(migrate.Tables)
	checkOK(t, err)
	// 其他表不在本用例范围内。
	tables = slices.DeleteFunc(tables, func(table *schema.Table) bool { return table.Name != "hcm_agent_token" })
	if len(tables) != 1 {
		t.Fatal("模型里没有令牌表")
	}
	checkOK(t, migrate.Create(t.Context(), migrate.NewSchema(entsql.OpenDB(dialect.Postgres, model)), tables))
	want, got := agentCatalog(t, model), agentCatalog(t, guarded)
	if len(want) < 20 || !slices.Equal(want, got) {
		t.Fatalf("两边不同\n模型 %s\n脚本 %s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// agentInsert 只用虚构摘要，各列可以逐项改坏。
const agentInsert = `INSERT INTO hcm_agent_token(tenant_id,user_id,membership_id,account_epoch,credential_mark,book_id,
 token_digest,device_name,channel,scopes,created_at,expires_at,revoked_at,revoked_by)
 VALUES(1,$1,1,1,repeat('a',64),$2,$3,'模拟电脑',$4,$5::jsonb,'2027-01-01T00:00:00Z',$6::timestamptz,$7::timestamptz,$8)`

// agentRow 一行待写入的令牌，零值表示空。
type agentRow struct {
	user    int64  // 账号
	book    any    // 账套，可空
	digest  string // 虚构摘要
	channel string // 自报来源
	scopes  string // 范围
	expires string // 到期
	revoked any    // 撤销时刻
	by      any    // 撤销人
}

// args 与建行语句的参数次序一致。
func (r agentRow) args() []any {
	return []any{r.user, r.book, r.digest, r.channel, r.scopes, r.expires, r.revoked, r.by}
}

// TestAgentTokenRules 数据库自己拒绝越界的令牌，不只靠程序检查。
func TestAgentTokenRules(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	mustExec(t, db, `INSERT INTO hcm_account_epoch(user_id) VALUES(901);
 INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) VALUES(901,1,'AGENT','模拟账套','UTC'),(902,2,'AGENT','别家账套','UTC')`)
	good := agentRow{user: 901, digest: strings.Repeat("1", 64), channel: "cli", scopes: `["profile:self"]`, expires: "2027-03-31"}
	checkOK(t, execPER0004(t, db, agentInsert, good.args()...))
	second := good
	second.digest, second.book, second.scopes = strings.Repeat("2", 64), 901, `["todo:self","org:read"]`
	checkOK(t, execPER0004(t, db, agentInsert, second.args()...))
	// 正好九十天可以写入，数据库时区有夏令时也一样。
	longest := good
	longest.digest, longest.expires = strings.Repeat("4", 64), "2027-04-01T00:00:00Z"
	mustExec(t, db, "SET TIME ZONE 'America/Los_Angeles'")
	checkOK(t, execPER0004(t, db, agentInsert, longest.args()...))
	checkAgentSpoils(t, db, good)
}

// checkAgentSpoils 改坏的每一条都写不进去。
func checkAgentSpoils(t *testing.T, db *sql.DB, good agentRow) {
	t.Helper()
	for name, spoil := range agentSpoils(good) {
		t.Run(name, func(t *testing.T) {
			row := good
			row.digest = strings.Repeat("3", 64)
			spoil(&row)
			if execPER0004(t, db, agentInsert, row.args()...) == nil {
				t.Fatal("越界的令牌写进去了")
			}
		})
	}
}

// agentSpoils 每条只改坏一处。
func agentSpoils(good agentRow) map[string]func(*agentRow) {
	return map[string]func(*agentRow){
		"重复摘要":   func(r *agentRow) { r.digest = good.digest },
		"不认识的范围": func(r *agentRow) { r.scopes = `["payroll:read"]` },
		"没有范围":   func(r *agentRow) { r.scopes = `[]` },
		"范围不是清单": func(r *agentRow) { r.scopes = `"profile:self"` },
		"待办没选账套": func(r *agentRow) { r.scopes = `["todo:self"]` },
		"账套不存在":  func(r *agentRow) { r.book = 999999 },
		"别家的账套":  func(r *agentRow) { r.book = 902 },
		// 以下是期限、来源和撤销三类。
		"超过九十天":    func(r *agentRow) { r.expires = "2027-04-02" },
		"到期早于建立":   func(r *agentRow) { r.expires = "2026-12-31" },
		"来源不认识":    func(r *agentRow) { r.channel = "web" },
		"账号没有代次":   func(r *agentRow) { r.user = 999999 },
		"撤销没有撤销人":  func(r *agentRow) { r.revoked = "2027-01-02" },
		"没撤销却有撤销人": func(r *agentRow) { r.by = 901 },
	}
}

// TestAgentTokenLedger 各代保护库都要核对全部账面，新表只在新结构里计入。
func TestAgentTokenLedger(t *testing.T) {
	for _, fp := range []string{perMultiOriginFingerprint, perCardOwnerFingerprint, perRelationReturnFingerprint, PERGuardFingerprint()} {
		query := perLedgerQuery(fp)
		if !strings.Contains(query, "hcm_per_delivery") || !strings.Contains(query, "hcm_per_profile") {
			t.Fatal("少读了保护库的账面", fp)
		}
		if strings.Contains(query, "hcm_agent_token") != (fp == PERGuardFingerprint()) {
			t.Fatal("令牌表的读取范围不对", fp)
		}
	}
}
