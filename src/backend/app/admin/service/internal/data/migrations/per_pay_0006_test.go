// 编制额度、待遇时间线和期间闭锁沿同一任职连成一条业务链，在真实 PostgreSQL 中核对换版衔接与历史反查。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// per0006ReverseWants 关联列按企业或账套前缀反查，另含设计规定的额度键与生效时刻扫描索引。
var per0006ReverseWants = []per0004ReverseIndexExpectation{
	// 编制：公司、门店、岗位、政策和替代标记均带企业前缀。
	{table: "hcm_per_capacity", columns: "tenant_id, company_key"},
	{table: "hcm_per_capacity", columns: "tenant_id, org_id"},
	{table: "hcm_per_capacity", columns: "tenant_id, position_key"},
	{table: "hcm_per_capacity", columns: "tenant_id, policy_id"},
	{table: "hcm_per_capacity", columns: "tenant_id, superseded_by"},
	{table: "hcm_per_capacity", columns: "tenant_id, quota_key, valid_from"},
	// 待遇：所属雇佣、原单账套与修订、密封金额、政策和替代修订。
	{table: "hcm_per_pay", columns: "tenant_id, employment_id"},
	{table: "hcm_per_pay", columns: "tenant_id, pay_group"},
	{table: "hcm_per_pay", columns: "tenant_id, unit_key"},
	{table: "hcm_per_pay", columns: "tenant_id, amount_id"},
	{table: "hcm_per_pay", columns: "tenant_id, policy_id"},
	{table: "hcm_per_pay", columns: "tenant_id, replaced_by"},
	{table: "hcm_per_pay", columns: "tenant_id, origin_book_id"},
	{table: "hcm_per_pay", columns: "tenant_id, revision_id"},
	// 闭锁：公司、业务和政策带账套前缀，历史按生效时刻和编号扫描。
	{table: "hcm_per_period_lock", columns: "tenant_id, book_id, company_key"},
	{table: "hcm_per_period_lock", columns: "tenant_id, book_id, business_code"},
	{table: "hcm_per_period_lock", columns: "tenant_id, book_id, policy_id"},
	{table: "hcm_per_period_lock", columns: "tenant_id, book_id, activated_at, id"},
	{table: "hcm_per_period_lock", columns: "tenant_id, book_id, proof_key"},
}

// per0006PolicyWrite 同一企业的容量、待遇和锁定政策分别使用不同政策键。
const per0006PolicyWrite = `INSERT INTO hcm_per_policy
 (id,tenant_id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until)
 VALUES($1,1,'APPROVAL',$2,$3,$4::jsonb,$5,$6,$7,$8)`

// per0006RevisionWrite 更正修订接在同一原单首版之后，待遇换版据此留痕。
const per0006RevisionWrite = `INSERT INTO hcm_revision
 (id,tenant_id,book_id,case_id,revision_no,previous_id,owner_member_id,owner_binding_id,form_key,form_version,payload)
 VALUES(4,1,1,1,2,1,1,1,'entry','v1','{}')`

// per0006SecretWrite 工资金额只保存密封对象引用，不写入任何工资源文。
const per0006SecretWrite = `INSERT INTO hcm_per_secret(id,tenant_id,uid,item,person_id,object_key,key_version,digest)
 VALUES($1,1,$2,'SALARY',11,$3,1,$4)`

// per0006SeedPolicies 容量、待遇和锁定各用一个政策键，容量首版止于换版日。
func per0006SeedPolicies(t *testing.T, db *sql.DB) {
	t.Helper()
	digest := strings.Repeat("a", 64)
	// 同键两版按日期精确交接，其余政策长期有效。
	checkOK(t, execPER0004(t, db, per0006PolicyWrite, 61, "capacity", 1, `{"subtype":"CAPACITY"}`, "approve-61", digest, "2028-01-01", "2028-02-16"))
	checkOK(t, execPER0004(t, db, per0006PolicyWrite, 64, "capacity", 2, `{"subtype":"CAPACITY"}`, "approve-64", digest, "2028-02-16", nil))
	checkOK(t, execPER0004(t, db, per0006PolicyWrite, 62, "pay", 1, `{"subtype":"PAY"}`, "approve-62", digest, "2028-01-01", nil))
	checkOK(t, execPER0004(t, db, per0006PolicyWrite, 63, "lock", 1, `{"subtype":"LOCK"}`, "approve-63", digest, "2028-01-01", nil))
}

// per0006SeedChain 复用原单、人员与任职段夹具，再补政策、更正修订和两版金额密封记录。
func per0006SeedChain(t *testing.T, db *sql.DB) {
	t.Helper()
	seedPERRevisions(t, db)
	seedPERPeople(t, db)
	seedPERTimeline(t, db)
	per0006SeedPolicies(t, db)
	checkOK(t, execPER0004(t, db, per0006RevisionWrite))
	// 两版金额只保存密封对象引用。
	digest := strings.Repeat("a", 64)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "amount-71", "sealed-71", digest))
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 72, "amount-72", "sealed-72", digest))
}

// per0006CapacityWrite 额度版本归属企业、门店和稳定岗位，长期末段不填失效日。
const per0006CapacityWrite = `INSERT INTO hcm_per_capacity
 (id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,policy_id,valid_from,valid_until)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`

// per0006CapacitySupersede 只写一次替代标记，被替代的额度版本其余原值不动。
const per0006CapacitySupersede = `UPDATE hcm_per_capacity SET superseded_by=$1 WHERE tenant_id=1 AND id=$2`

// per0006WriteCapacity 首版被新政策替代时原行原值保留，另写全部仍有效的切片。
func per0006WriteCapacity(t *testing.T, db *sql.DB) {
	t.Helper()
	// 首版长期有效，随后由换版政策标记替代。
	checkOK(t, execPER0004(t, db, per0006CapacityWrite, 81, 1, "C1", 11, "P11", "Q1", 3, 61, "2028-02-01", nil))
	checkOK(t, execPER0004(t, db, per0006CapacitySupersede, 64, 81))
	// 前段沿用原数量与原政策，换版日起承接新政策的数量。
	checkOK(t, execPER0004(t, db, per0006CapacityWrite, 82, 1, "C1", 11, "P11", "Q1", 3, 61, "2028-02-01", "2028-02-16"))
	checkOK(t, execPER0004(t, db, per0006CapacityWrite, 83, 1, "C1", 11, "P11", "Q1", 5, 64, "2028-02-16", nil))
}

// per0006PayWrite 待遇版本引用原单修订和密封金额，不保存工资原文。
const per0006PayWrite = `INSERT INTO hcm_per_pay
 (id,tenant_id,origin_book_id,revision_id,employment_id,pay_group,currency,unit_key,amount_id,policy_id,valid_from,valid_until)
 VALUES($1,1,1,$2,31,'G1','CNY','unit-1',$3,62,$4,$5)`

// per0006PayReplace 以原单的更正修订标记被替代的待遇版本。
const per0006PayReplace = `UPDATE hcm_per_pay SET replaced_by=$1 WHERE tenant_id=1 AND id=$2`

// per0006WritePay 原待遇由更正修订替代后另写两段，换版日之后的段引用新版密封金额。
func per0006WritePay(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0006PayWrite, 91, 1, 71, "2028-02-01", nil))
	checkOK(t, execPER0004(t, db, per0006PayReplace, 4, 91))
	// 前段沿用原金额，后段自换版日起采用更正后的金额。
	checkOK(t, execPER0004(t, db, per0006PayWrite, 92, 4, 71, "2028-02-01", "2028-02-16"))
	checkOK(t, execPER0004(t, db, per0006PayWrite, 93, 4, 72, "2028-02-16", nil))
}

// per0006LockWrite 闭锁按账套、公司和业务登记，每版保留生效时刻与核准凭据。
const per0006LockWrite = `INSERT INTO hcm_per_period_lock
 (id,tenant_id,book_id,company_key,business_code,policy_id,activated_at,proof_key,valid_from)
 VALUES($1,1,1,'C1','PER',63,$2,$3,$4)`

// per0006LockRevoke 撤销只补撤销时刻，旧版闭锁留作历史。
const per0006LockRevoke = `UPDATE hcm_per_period_lock SET revoked_at=$1 WHERE tenant_id=1 AND id=$2`

// per0006WriteLock 先撤销原闭锁再换版，新闭锁自换版日起生效，旧版仅供历史回查。
func per0006WriteLock(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0006LockWrite, 101, "2028-01-20 09:00:00+00", "lock-101", "2028-02-01"))
	checkOK(t, execPER0004(t, db, per0006LockRevoke, "2028-02-10 09:00:00+00", 101))
	checkOK(t, execPER0004(t, db, per0006LockWrite, 102, "2028-02-14 09:00:00+00", "lock-102", "2028-02-16"))
}

// per0006EffectiveDay 四个观察日各自核对当时已激活且未撤销的闭锁。
const per0006EffectiveDay = `WITH wanted(d,qty,amount,locks) AS (VALUES
 ('2028-01-31'::date,0,0,0),('2028-02-05',3,71,1),('2028-02-10',3,71,0),('2028-02-20',5,72,1))
 SELECT count(*)=4 AND (SELECT count(*)=1 FROM hcm_per_period_lock WHERE tenant_id=$1 AND revoked_at IS NULL)
 FROM wanted WHERE qty=coalesce((SELECT limit_count FROM hcm_per_capacity
 WHERE tenant_id=$1 AND quota_key='Q1' AND superseded_by IS NULL AND valid_from<=d AND (valid_until IS NULL OR valid_until>d)),0)
 AND amount=coalesce((SELECT amount_id FROM hcm_per_pay WHERE tenant_id=$1 AND employment_id=31
 AND replaced_by IS NULL AND valid_from<=d AND (valid_until IS NULL OR valid_until>d)),0)
 AND locks=(SELECT count(*) FROM hcm_per_period_lock WHERE tenant_id=$1 AND book_id=1 AND company_key='C1'
 AND business_code='PER' AND valid_from<=d AND (valid_until IS NULL OR valid_until>d)
 AND tstzrange(activated_at,revoked_at,'[)') @> ((d+time '12:00') AT TIME ZONE 'UTC'))`

// per0006VerifyDays 原闭锁自二月十日起不再生效，二月十六日由新版承接。
func per0006VerifyDays(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), per0006EffectiveDay, 1).Scan(&ok))
	// 任一天的闭锁或切片偏差都阻断验收。
	if !ok {
		t.Fatal("观察日的编制、待遇或闭锁与原版本不符")
	}
}

// checkPayVersions6 保留原版与更正版的待遇单位、金额引用和准确期间。
func checkPayVersions6(t *testing.T, db *sql.DB) {
	const q = `WITH expected(id,rev,amount,start_on,end_on,successor) AS (VALUES
 (91,1,71,'2028-02-01'::date,NULL::date,4),(92,4,71,'2028-02-01','2028-02-16',NULL),
 (93,4,72,'2028-02-16',NULL,NULL))
 SELECT count(*)=3 FROM expected e JOIN hcm_per_pay p USING(id)
 WHERE p.tenant_id=$1 AND p.employment_id=31 AND p.revision_id=e.rev AND p.amount_id=e.amount
 AND p.pay_group=$2 AND p.currency=$3 AND p.unit_key=$4 AND p.policy_id=62 AND p.origin_book_id=1
 AND p.valid_from=e.start_on AND p.valid_until IS NOT DISTINCT FROM e.end_on
 AND p.replaced_by IS NOT DISTINCT FROM e.successor`
	// 同期金额引用和单位都必须一致。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, 1, "G1", "CNY", "unit-1").Scan(&ok))
	// 拒绝期间错换或单位变更。
	if !ok {
		t.Fatal("待遇换版未完整保留历史依据")
	}
}

// per0006History 替代标记、原单修订、密封金额、政策和生效时刻各自回到同一业务链的历史版本。
const per0006History = `SELECT
 (SELECT count(*) FROM hcm_per_capacity WHERE tenant_id=1 AND policy_id=61),
 (SELECT id FROM hcm_per_capacity WHERE tenant_id=1 AND superseded_by=64),
 (SELECT id FROM hcm_per_pay WHERE tenant_id=1 AND replaced_by=4),
 (SELECT count(*) FROM hcm_per_pay WHERE tenant_id=1 AND revision_id=4 AND replaced_by IS NULL),
 (SELECT id FROM hcm_per_pay WHERE tenant_id=1 AND amount_id=72),
 (SELECT count(*) FROM hcm_per_period_lock WHERE tenant_id=1 AND book_id=1 AND policy_id=63),
 (SELECT count(*) FROM hcm_per_period_lock WHERE tenant_id=1 AND book_id=1 AND company_key='C1'
  AND business_code='PER' AND revoked_at IS NOT NULL),
 (SELECT string_agg(id::text,',' ORDER BY activated_at,id) FROM hcm_per_period_lock
  WHERE tenant_id=1 AND book_id=1 AND company_key='C1' AND business_code='PER')`

// per0006VerifyHistory 被替代的编制与待遇各留一行原值，撤销的闭锁仍在历史序列之中。
func per0006VerifyHistory(t *testing.T, db *sql.DB) {
	t.Helper()
	var byPolicy, current, lockPolicy, revoked int
	var superseded, replaced, corrected sql.NullInt64
	var order sql.NullString
	checkOK(t, db.QueryRowContext(t.Context(), per0006History).Scan(
		&byPolicy, &superseded, &replaced, &current, &corrected, &lockPolicy, &revoked, &order))
	// 首版政策留下首版编制与承接前段，更正修订替代首版待遇并给出两段现行版本。
	if byPolicy != 2 || superseded.Int64 != 81 || replaced.Int64 != 91 || current != 2 ||
		corrected.Int64 != 93 || lockPolicy != 2 || revoked != 1 || order.String != "101,102" {
		t.Fatalf("历史反查 编制政策=%d 被替代编制=%d 被替代待遇=%d 现行待遇=%d 更正金额=%d 闭锁政策=%d 已撤销=%d 顺序=%s",
			byPolicy, superseded.Int64, replaced.Int64, current, corrected.Int64, lockPolicy, revoked, order.String)
	}
}

// per0006NoPolicyWrite 编制缺少核准政策。
const per0006NoPolicyWrite = `INSERT INTO hcm_per_capacity
 (id,tenant_id,company_key,org_id,position_key,quota_key,limit_count,valid_from) VALUES($1,1,'C1',11,'P11','Q1',3,$2)`

// per0006NoEmploymentWrite 待遇缺少所属雇佣。
const per0006NoEmploymentWrite = `INSERT INTO hcm_per_pay
 (id,tenant_id,origin_book_id,revision_id,pay_group,currency,unit_key,amount_id,policy_id,valid_from)
 VALUES($1,1,1,1,'G1','CNY','unit-1',$2,62,$3)`

// per0006NoBookWrite 闭锁缺少账套。
const per0006NoBookWrite = `INSERT INTO hcm_per_period_lock
 (id,tenant_id,company_key,business_code,policy_id,activated_at,proof_key,valid_from)
 VALUES($1,1,'C1','PER',63,$2,$3,$4)`

// per0006WideCurrency 币种超出三位，由列宽拒绝。
const per0006WideCurrency = `INSERT INTO hcm_per_pay
 (id,tenant_id,origin_book_id,revision_id,employment_id,pay_group,currency,unit_key,amount_id,policy_id,valid_from)
 VALUES(95,1,1,1,31,'G1','USDX','unit-1',71,62,'2028-03-01')`

// per0006Counts 三张表在企业一的留存行数。
const per0006Counts = `SELECT (SELECT count(*) FROM hcm_per_capacity WHERE tenant_id=1),
 (SELECT count(*) FROM hcm_per_pay WHERE tenant_id=1),
 (SELECT count(*) FROM hcm_per_period_lock WHERE tenant_id=1)`

// per0006RequireCounts 失败写入之后三张表仍只保留业务链写入的版本。
func per0006RequireCounts(t *testing.T, db *sql.DB) {
	t.Helper()
	var capacity, pay, lock int
	checkOK(t, db.QueryRowContext(t.Context(), per0006Counts).Scan(&capacity, &pay, &lock))
	// 编制三版、待遇三版、闭锁两版，多出的行说明反例落库。
	if capacity != 3 || pay != 3 || lock != 2 {
		t.Fatalf("留存行数 编制=%d 待遇=%d 闭锁=%d，期望 3/3/2", capacity, pay, lock)
	}
}

// per0006RejectInvalid 关联列必填、币种宽度和主键唯一由表定义直接保证，失败写入不留下记录。
func per0006RejectInvalid(t *testing.T, db *sql.DB) {
	t.Helper()
	// 缺核准政策、缺所属雇佣和缺账套分别触发非空约束。
	requirePER0004SQLState(t, execPER0004(t, db, per0006NoPolicyWrite, 85, "2028-02-01"), "23502")
	requirePER0004SQLState(t, execPER0004(t, db, per0006NoEmploymentWrite, 95, 71, "2028-02-01"), "23502")
	requirePER0004SQLState(t, execPER0004(t, db, per0006NoBookWrite, 105, "2028-02-01 09:00:00+00", "lock-105", "2028-02-01"), "23502")
	// 币种超出三位由列宽拒绝，重用已有主键不得覆盖历史版本。
	requirePER0004SQLState(t, execPER0004(t, db, per0006WideCurrency), "22001")
	requirePER0004SQLState(t, execPER0004(t, db, per0006CapacityWrite, 81, 1, "C1", 11, "P11", "Q1", 3, 61, "2028-02-01", nil), "23505")
	per0006RequireCounts(t, db)
}

// TestPER0006PayPeriod 编制与待遇沿同一任职换版，期间闭锁先撤销再重开，历史版本可反查且反例不落库。
func TestPER0006PayPeriod(t *testing.T) {
	db := orgDB(t)
	per0006SeedChain(t, db)
	// 首条新表写入先证明缺表，后续核对只在三张表存在后执行。
	per0006WriteCapacity(t, db)
	per0006WritePay(t, db)
	per0006WriteLock(t, db)
	per0006VerifyDays(t, db)
	per0006VerifyHistory(t, db)
	checkPayVersions6(t, db)
	// 反例不得改动已写入的版本。
	per0006RejectInvalid(t, db)
	requirePER0004ReverseIndexes(t, db, per0006ReverseWants)
	checkPERModelColumns(t, periodColumns6())
}
