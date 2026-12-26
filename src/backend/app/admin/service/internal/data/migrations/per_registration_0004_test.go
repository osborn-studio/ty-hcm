// 登记、本人入口与发行历史：无正式人员时也保持企业隔离、代次唯一和反查能力。
package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// 三类业务写入固定使用绑定参数，不拼接数据值。
const (
	per0004RegistrationInsert = `INSERT INTO hcm_per_registration
 (id,tenant_id,reg_key,subject_key,issue_book_id,issuer_member,scope_digest,case_id,state)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`
	per0004EntryInsert = `INSERT INTO hcm_per_entry_access
 (id,tenant_id,book_id,case_id,registration_id,user_id,member_id,epoch,dedicated,state)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`
	per0004ActivationInsert = `INSERT INTO hcm_per_activation
 (id,tenant_id,user_id,credential_id,epoch,issue_no,kind,command_id,operator_id,expires_at) VALUES `
	// 联查登记、入口和凭据代次，不需要人员绑定。
	per0004EntryReadback = `SELECT r.reg_key,r.state,e.epoch,e.state,e.binding_id IS NULL,a.version,c.issue_no,c.issue_epoch
 FROM hcm_per_registration r
 JOIN hcm_per_entry_access e ON e.tenant_id=r.tenant_id AND e.registration_id=r.id
 JOIN hcm_account_epoch a ON a.user_id=e.user_id
 JOIN sys_user_credentials c ON c.tenant_id=e.tenant_id AND c.user_id=e.user_id
 WHERE r.tenant_id=$1 AND r.id=$2 AND e.book_id=$3 AND e.state=$4
 AND NOT EXISTS (SELECT FROM hcm_person_binding b WHERE b.user_id=e.user_id)`
)

// TestPER0004RegistrationEntryActivation 登记按企业隔离，无正式人员也可升代并保留发行历史。
func TestPER0004RegistrationEntryActivation(t *testing.T) {
	db := orgDB(t)
	seedPER0004Registration(t, db)
	seedPER0004RegistrationCases(t, db)
	credentialID := newPER0004RegistrationCredential(t, db)
	requirePER0004RegistrationScope(t, db)
	writePER0004InitialEntry(t, db, credentialID)
	upgradePER0004Entry(t, db, credentialID)
	requirePER0004LiveEntry(t, db)
	requirePER0004EntryReadback(t, db)
	requirePER0004ActivationHistory(t, db, credentialID)
	requirePER0004RegistrationIndexes(t, db)
}

// seedPER0004Registration 准备两个独立企业及各自成员，不创建人员或人员绑定。
func seedPER0004Registration(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, "INSERT INTO hcm_tenant_guard(tenant_id) VALUES ($1),($2)", 1, 2))
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_book(id,tenant_id,code,name,time_zone)
 VALUES ($1,$2,$3,$4,$5),($6,$7,$8,$9,$10)`, 1, 1, "A", "甲", "UTC", 2, 2, "A", "乙", "UTC"))
	checkOK(t, execPER0004(t, db, `INSERT INTO sys_users(id,tenant_id,username,status)
 VALUES ($1,$2,$3,$4),($5,$6,$7,$8)`, 1, 1, "pending-user", "DISABLED", 2, 2, "other-user", "NORMAL"))
	checkOK(t, execPER0004(t, db, `INSERT INTO sys_memberships(id,tenant_id,user_id)
 VALUES ($1,$2,$3),($4,$5,$6)`, 11, 1, 1, 21, 2, 2))
	checkOK(t, execPER0004(t, db, "INSERT INTO hcm_account_epoch(user_id) VALUES ($1),($2)", 1, 2))
}

// seedPER0004RegistrationCases 准备登记原单及激活命令的完整合成归属。
func seedPER0004RegistrationCases(t *testing.T, db *sql.DB) {
	t.Helper()
	seedPER0004Owners(t, db)
	// 原单与首修订延迟互引，同一条语句写入两方。经办人不借用待激活账号。
	checkOK(t, execPER0004(t, db, `WITH cases AS (
 INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 VALUES ($1,$2,$3,$4,$5,$6),($7,$8,$9,$10,$11,$12)
 RETURNING id,tenant_id,book_id)
 INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload)
 SELECT id,tenant_id,book_id,id,1,tenant_id+30,tenant_id+30,'entry','v1','{}' FROM cases`,
		100, 1, 1, "PER", "case-a", "company-a", 200, 2, 2, "PER", "case-b", "company-b"))
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,
 request_key,request_digest,trace_id,outcome,result_ref) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		100, 1, 1, "actor:1", "PER_ENTRY", "case-a", "request-a", strings.Repeat("b", 64), "trace-a", "COMPLETED", "reg-a"))
}

// newPER0004RegistrationCredential 建立待激活主凭据并登记首次发行序号和代次。
func newPER0004RegistrationCredential(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var id int64
	err := db.QueryRowContext(t.Context(), `INSERT INTO sys_user_credentials
 (tenant_id,user_id,identifier,is_primary,status,issue_no,issue_epoch)
 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, 1, 1, "pending-user", true, "UNVERIFIED", 1, 1).Scan(&id)
	checkOK(t, err)
	return id
}

// requirePER0004RegistrationScope 同企业登记号拒绝重复，另一企业可独立使用同号。
func requirePER0004RegistrationScope(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0004RegistrationInsert,
		10, 1, "REG-SHARED", "subject-a", 1, 11, strings.Repeat("a", 64), 100, "VERIFIED"))
	err := execPER0004(t, db, per0004RegistrationInsert,
		11, 1, "REG-SHARED", "subject-other", 1, 11, strings.Repeat("c", 64), 100, "VERIFIED")
	requirePER0004SQLState(t, err, "23505")
	checkOK(t, execPER0004(t, db, per0004RegistrationInsert,
		20, 2, "REG-SHARED", "subject-b", 2, 21, strings.Repeat("d", 64), 200, "VERIFIED"))
}

// writePER0004InitialEntry 从未绑定人员的登记建立第一代本人入口和发行事件。
func writePER0004InitialEntry(t *testing.T, db *sql.DB, credentialID int64) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0004EntryInsert, 100, 1, 1, 100, 10, 1, 11, 1, true, "PENDING"))
	checkOK(t, execPER0004(t, db, per0004ActivationInsert+`($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		110, 1, 1, credentialID, 1, 1, "ISSUED", 100, 1, "2099-01-01T00:00:00Z"))
}

// upgradePER0004Entry 失效旧入口、提升账号及凭据代次，并追加撤销和新发行历史。
func upgradePER0004Entry(t *testing.T, db *sql.DB, credentialID int64) {
	t.Helper()
	checkOK(t, execPER0004(t, db, "UPDATE hcm_per_entry_access SET state=$1,version=version+1 WHERE id=$2 AND state=$3",
		"INVALID", 100, "PENDING"))
	checkOK(t, execPER0004(t, db, "UPDATE hcm_account_epoch SET version=$1 WHERE user_id=$2 AND version=$3", 2, 1, 1))
	checkOK(t, execPER0004(t, db, `UPDATE sys_user_credentials SET issue_no=$1,issue_epoch=$2,status=$3
 WHERE id=$4`, 2, 2, "ENABLED", credentialID))
	checkOK(t, execPER0004(t, db, per0004EntryInsert, 101, 1, 1, 100, 10, 1, 11, 2, true, "WRITABLE"))
	checkOK(t, execPER0004(t, db, per0004ActivationInsert+`($1,$2,$3,$4,$5,$6,$7,$8,$9,$10),
 ($11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`, 111, 1, 1, credentialID, 1, 1, "REVOKED", 100, 1, "2099-01-01T00:00:00Z",
		112, 1, 1, credentialID, 2, 2, "ISSUED", 100, 1, "2099-01-01T00:00:00Z"))
}

// requirePER0004LiveEntry 不同代次也不能绕过每单唯一未失效入口。
func requirePER0004LiveEntry(t *testing.T, db *sql.DB) {
	t.Helper()
	err := execPER0004(t, db, per0004EntryInsert, 102, 1, 1, 100, 10, 1, 11, 3, true, "WRITABLE")
	requirePER0004SQLState(t, err, "23505")
}

// requirePER0004EntryReadback 注册到当前本人入口可按原单回查，且全程没有正式人员绑定。
func requirePER0004EntryReadback(t *testing.T, db *sql.DB) {
	t.Helper()
	var regKey, regState, entryState string
	var epoch, accountVersion, issueNo, issueEpoch int64
	var noBinding bool
	err := db.QueryRowContext(t.Context(), per0004EntryReadback, 1, 10, 1, "WRITABLE").
		Scan(&regKey, &regState, &epoch, &entryState, &noBinding, &accountVersion, &issueNo, &issueEpoch)
	checkOK(t, err)
	if regKey != "REG-SHARED" || regState != "VERIFIED" || entryState != "WRITABLE" || !noBinding ||
		epoch != 2 || accountVersion != 2 || issueNo != 2 || issueEpoch != 2 {
		t.Fatal("登记、本人入口、账号代次或凭据发行代次无法按原单一致回查")
	}
}

// requirePER0004ActivationHistory 发行、撤销和再发行只追加，顺序及代次完整保留。
func requirePER0004ActivationHistory(t *testing.T, db *sql.DB, credentialID int64) {
	t.Helper()
	duplicateErr := execPER0004(t, db, per0004ActivationInsert+`($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		113, 1, 1, credentialID, 2, 2, "ISSUED", 100, 1, "2099-01-01T00:00:00Z")
	requirePER0004SQLState(t, duplicateErr, "23505")
	var history string
	err := db.QueryRowContext(t.Context(), `SELECT string_agg(issue_no||':'||kind||':'||epoch,',' ORDER BY id)
 FROM hcm_per_activation WHERE tenant_id=$1 AND credential_id=$2`, 1, credentialID).Scan(&history)
	checkOK(t, err)
	if history != "1:ISSUED:1,1:REVOKED:1,2:ISSUED:2" {
		t.Fatal("发行历史缺少原发行、撤销或新代次事件")
	}
}

// requirePER0004RegistrationIndexes 三表反查索引必须保留企业前缀和设计列顺序。
func requirePER0004RegistrationIndexes(t *testing.T, db *sql.DB) {
	t.Helper()
	var registration, entry, activation int
	err := db.QueryRowContext(t.Context(), `SELECT
 count(*) FILTER (WHERE indexname=$1 AND indexdef LIKE $2),
 count(*) FILTER (WHERE indexname=$3 AND indexdef LIKE $4),
 count(*) FILTER (WHERE indexname=$5 AND indexdef LIKE $6)
 FROM pg_indexes WHERE schemaname=current_schema() AND indexname IN ($1,$3,$5)`,
		"ix_per_registration_subject", "%(tenant_id, subject_key, state)%",
		"ix_per_entry_access_user", "%(tenant_id, book_id, user_id, state, expires_at)%",
		"ix_per_activation_user", "%(tenant_id, user_id, epoch)%").Scan(&registration, &entry, &activation)
	checkOK(t, err)
	// 禁止缺少或重复任一反查。
	if registration != 1 || entry != 1 || activation != 1 {
		t.Fatal("登记主体、本人入口或发行历史的反查索引缺失或列顺序错误")
	}
}

// execPER0004 执行绑定参数的合成写入，并保留数据库错误供约束断言。
func execPER0004(t *testing.T, db *sql.DB, query string, args ...any) error {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	return err
}

// requirePER0004SQLState 只接受目标约束错误，避免把缺表或连接故障误判为通过。
func requirePER0004SQLState(t *testing.T, err error, want string) {
	t.Helper()
	var code interface{ SQLState() string }
	if !errors.As(err, &code) || code.SQLState() != want {
		t.Fatalf("期望 SQLSTATE %s，得到 %v", want, err)
	}
}

// seedPER0004Owners 仅给原单经办人建立独立绑定，两个待办理人仍未建档。
func seedPER0004Owners(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO sys_users(id,tenant_id,username) VALUES (31,1,'hr-a'),(32,2,'hr-b');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(31,1,31),(32,2,32);
 INSERT INTO hcm_account_epoch(user_id) VALUES(31),(32);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
 VALUES(31,31,'hr-a','a','2026-01-01'),(32,32,'hr-b','b','2026-01-01')`)
}
