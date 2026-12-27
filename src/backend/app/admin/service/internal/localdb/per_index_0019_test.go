// 按真实许可入口核对 0019 查版索引：新装、旧目录升级和重装均同名同义，查询计划命中该索引。
package localdb

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// indexDefinition19 匹配三列固定顺序的普通 B-tree 索引；模式名随随机模式变化，可以省略。
var indexDefinition19 = regexp.MustCompile(`^CREATE INDEX ix_per_secret_key_version ON (?:\S+\.)?hcm_per_secret USING btree \(tenant_id, item, key_version\)$`)

// indexRow19 一条候选索引的对象号和完整定义。
type indexRow19 struct {
	OID        int64  // 索引对象号
	Definition string // pg_get_indexdef 的规范文本
}

// secretIndex19 返回可用的查版索引；缺失、唯一、带谓词或表达式时视为没有。
func secretIndex19(t *testing.T, d *Database) indexRow19 {
	t.Helper()
	// 就绪且有效才代表可以供查询使用，谓词和表达式为空才表示定义只由三列组成。
	const q = `SELECT i.indexrelid::bigint, pg_get_indexdef(i.indexrelid) FROM pg_index i
 JOIN pg_class c ON c.oid=i.indexrelid
 WHERE i.indrelid='hcm_per_secret'::regclass AND c.relname='ix_per_secret_key_version'
 AND NOT i.indisunique AND i.indisready AND i.indisvalid AND i.indislive
 AND i.indpred IS NULL AND i.indexprs IS NULL AND i.indnatts=3 AND i.indnkeyatts=3`
	var row indexRow19
	if err := d.db.QueryRowContext(t.Context(), q).Scan(&row.OID, &row.Definition); err != nil || !indexDefinition19.MatchString(row.Definition) {
		return indexRow19{}
	}
	return row
}

// secretIndexCount19 统计资料表上的索引个数，用来发现重复建立或丢弃。
func secretIndexCount19(t *testing.T, d *Database) int {
	t.Helper()
	var n int
	// 只读取系统目录，不触碰业务行。
	if err := d.db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_index WHERE indrelid='hcm_per_secret'::regclass`).Scan(&n); err != nil {
		t.Fatal("读取索引个数失败")
	}
	return n
}

// staged19 经真实许可入口先把兼容目录装到 0010，返回尚未切换保护的库和后续复用的许可。
func staged19(t *testing.T) (*Database, migrations.PERPermit) {
	t.Helper()
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if d.Prepare(t.Context()) != nil {
		t.Fatal("兼容目录安装失败")
	}
	return d, p
}

// captured19 按当前实际目录签发切换许可：冻结清单和起点摘要都取实测值，目标固定为登记值。
func captured19(t *testing.T, d *Database, p migrations.PERPermit) error {
	t.Helper()
	p.Before = perRead(t, d)
	p.Restored, p.Created = p.Before, p.Before.Fingerprint
	return target19(t, d, p)
}

// declared19 按部署方认定完好的目录签发重装许可：结构摘要声明为登记目标，企业账面仍取实测值。
func declared19(t *testing.T, d *Database, p migrations.PERPermit) error {
	t.Helper()
	p.Before = perRead(t, d)
	p.Before.Stage, p.Before.Fingerprint = "0011", migrations.PERGuardFingerprint()
	p.Restored, p.Created = p.Before, p.Before.Fingerprint
	return target19(t, d, p)
}

// target19 目标只能是登记值，随后经正式入口执行。
func target19(t *testing.T, d *Database, p migrations.PERPermit) error {
	t.Helper()
	p.Installed, p.Fence.Version = migrations.PERGuardFingerprint(), "0011"
	signPERPermit(t, p)
	return d.Prepare(t.Context())
}

// installed19 正式安装后阶段为 0011、指纹等于登记目标，并返回可用的查版索引。
func installed19(t *testing.T, d *Database) indexRow19 {
	t.Helper()
	v, row := perRead(t, d), secretIndex19(t, d)
	if v.Stage != "0011" || v.Fingerprint != migrations.PERGuardFingerprint() || row.OID == 0 {
		t.Fatalf("安装目录不符 stage=%s index=%d", v.Stage, row.OID)
	}
	return row
}

// TestPER0019IndexFresh 新装空库：兼容目录不得提前建索引，正式切换后索引同名同义且指纹为登记目标。
func TestPER0019IndexFresh(t *testing.T) {
	d, p := staged19(t)
	if secretIndex19(t, d).OID != 0 || perRead(t, d).Stage != "0010" {
		t.Fatal("兼容目录提前建立查版索引或阶段不符")
	}
	if err := captured19(t, d, p); err != nil {
		t.Fatal("新装切换失败", err)
	}
	installed19(t, d)
}

// legacy19 旧密文两种版号各十件，逐件带用途引用；命令 5 属于原单 4 的受控来源。
const legacy19 = `INSERT INTO hcm_per_secret (id,tenant_id,uid,item,case_id,command_id,cipher,key_version,digest,marker,created_at,version,updated_at)
 SELECT n,1,'legacy-'||n,'ID',4,5,decode(repeat('ab',16),'hex'),(1+(n-1)/10)::int4,md5(n::text)||md5(n::text),md5(n::text),
 '2026-01-01T00:00:00Z',1,'2026-01-01T00:00:00Z' FROM generate_series(1,20) n;
 INSERT INTO hcm_per_retention (id,tenant_id,secret_id,book_id,case_id,scope_key,from_at,state,subject_key,company_key,created_at,version,updated_at)
 SELECT n,1,n,1,4,'legacy-'||n,'2026-01-01T00:00:00Z','OPEN','synthetic','company','2026-01-01T00:00:00Z',1,'2026-01-01T00:00:00Z'
 FROM generate_series(1,20) n`

// reader19 让快照既可在连接池上也可在事务内执行。
type reader19 interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// secretSnapshot19 汇总旧密文及用途引用的定位、版号和摘要，升级前后必须逐字相同。
func secretSnapshot19(t *testing.T, q reader19) string {
	t.Helper()
	const snapshot = `SELECT (SELECT string_agg(format('%s|%s|%s|%s|%s|%s',id,tenant_id,uid,item,key_version,digest),';' ORDER BY id) FROM hcm_per_secret)
 || '//' || (SELECT string_agg(format('%s|%s|%s|%s|%s|%s',id,tenant_id,secret_id,book_id,case_id,scope_key),';' ORDER BY id) FROM hcm_per_retention)`
	var out string
	// 空快照说明夹具没有生效，不能拿来证明数据保留。
	if err := q.QueryRowContext(t.Context(), snapshot).Scan(&out); err != nil || out == "//" {
		t.Fatal("读取旧密文快照失败")
	}
	return out
}

// TestPER0019IndexUpgrade 已验收的兼容目录带合成旧密文升级：数据、版号和用途引用不变，增量建出索引。
func TestPER0019IndexUpgrade(t *testing.T) {
	d, p := staged19(t)
	if _, err := d.db.ExecContext(t.Context(), materialBase); err != nil {
		t.Fatal("合成来源建立失败", err)
	}
	if _, err := d.db.ExecContext(t.Context(), legacy19); err != nil {
		t.Fatal("合成旧密文建立失败", err)
	}
	// 在升级前后对同一组材料定位与用途逐一比对。
	before := secretSnapshot19(t, d.db)
	if secretIndex19(t, d).OID != 0 {
		t.Fatal("升级前已有查版索引，夹具不成立")
	}
	if err := captured19(t, d, p); err != nil {
		t.Fatal("带数据的旧目录升级失败", err)
	}
	installed19(t, d)
	if secretSnapshot19(t, d.db) != before {
		t.Fatal("升级改变了旧密文、版号或用途引用")
	}
}

// TestPER0019IndexReinstall 重装幂等：不重建索引、指纹不变；同名异义的索引必须被拒绝且不被跳过。
func TestPER0019IndexReinstall(t *testing.T) {
	d, p := staged19(t)
	if err := captured19(t, d, p); err != nil {
		t.Fatal("首次安装失败", err)
	}
	first, count := installed19(t, d), secretIndexCount19(t, d)
	// 同版重装走同一条入口，索引脚本使用 IF NOT EXISTS，不得因此重建。
	if err := declared19(t, d, p); err != nil {
		t.Fatal("重装失败", err)
	}
	if again := installed19(t, d); again.OID != first.OID || secretIndexCount19(t, d) != count {
		t.Fatal("重装重建或重复建立了查版索引")
	}
	rejectAliased19(t, d, p)
}

// aliasedIndex19 定位列序被调换的同名索引，返回其对象号。
const aliasedIndex19 = `SELECT indexrelid::bigint FROM pg_index
 WHERE indrelid='hcm_per_secret'::regclass AND NOT indisunique
 AND pg_get_indexdef(indexrelid) LIKE '%(tenant_id, key_version, item)%'`

// rejectAliased19 同名但列序不同的索引不能借 IF NOT EXISTS 蒙混过关，拒绝后保持原样。
func rejectAliased19(t *testing.T, d *Database, p migrations.PERPermit) {
	t.Helper()
	const alias = `DROP INDEX ix_per_secret_key_version;
 CREATE INDEX ix_per_secret_key_version ON hcm_per_secret(tenant_id,key_version,item)`
	if _, err := d.db.ExecContext(t.Context(), alias); err != nil {
		t.Fatal("替换同名索引失败", err)
	}
	var wrong, kept int64
	if err := d.db.QueryRowContext(t.Context(), aliasedIndex19).Scan(&wrong); err != nil || wrong == 0 {
		t.Fatal("未能定位同名异义索引")
	}
	// 目录已偏离登记目标，即使许可按完好目录签发也必须拒绝，不能当作索引已存在。
	if declared19(t, d, p) == nil {
		t.Fatal("同名异义索引未被拒绝")
	}
	if err := d.db.QueryRowContext(t.Context(), aliasedIndex19).Scan(&kept); err != nil || kept != wrong || secretIndex19(t, d).OID != 0 {
		t.Fatal("拒绝时改动或替换了同名异义索引")
	}
}

// planSample19 与此前对照相同的规模：100 个企业各 500 行，其中 400 行证件、100 行工资，证件里 100 行已是新版，全部回滚。
const planSample19 = `INSERT INTO hcm_tenant_guard(tenant_id) SELECT n FROM generate_series(1,100) n;
 INSERT INTO hcm_book(id,tenant_id,code,name,time_zone) SELECT n,n,'B'||n,'合成','UTC' FROM generate_series(1,100) n;
 INSERT INTO hcm_command(id,tenant_id,book_id,actor_key,action_code,object_key,request_key,request_digest,trace_id,outcome,result_ref)
 SELECT n,n,n,'synthetic','PER_ENTRY','case-'||n,'request-'||n,repeat('b',64),'trace-'||n,'COMPLETED','test' FROM generate_series(1,100) n;
 INSERT INTO hcm_per_secret (id,tenant_id,uid,item,command_id,cipher,digest,key_version,created_at,version,updated_at)
 SELECT n,1+(n-1)%100,'plan-'||n,CASE WHEN (n-1)%500<400 THEN 'ID' ELSE 'SALARY' END,1+(n-1)%100,
 decode(repeat('ab',16),'hex'),md5(n::text)||md5(n::text),(CASE WHEN (n-1)%500<10 THEN 2 ELSE 1 END)::int4,
 '2026-01-01T00:00:00Z',1,'2026-01-01T00:00:00Z' FROM generate_series(1,50000) n;
 ANALYZE hcm_per_secret`

// planQuery19 一条计划探针；keyVersion 为真表示该写法必须由查版索引按三列定位。
type planQuery19 struct {
	name       string // 场景名
	sql        string // 探针语句
	keyVersion bool   // 是否必须走查版索引
}

// planQueries19 对应写入前查更高版，以及退钥时统计少数版和多数版存量的真实写法。
var planQueries19 = []planQuery19{
	{"查更高版", `EXPLAIN (ANALYZE, BUFFERS) SELECT id FROM hcm_per_secret WHERE tenant_id=1 AND item='ID' AND key_version>1 LIMIT 1`, true},
	{"统计少数版", `EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM hcm_per_secret WHERE tenant_id=1 AND item='ID' AND key_version=2`, true},
	{"统计多数版", `EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM hcm_per_secret WHERE tenant_id=1 AND item='ID' AND key_version=1`, false},
}

// keyVersionScan19 只认以查版索引定位的扫描节点。
var keyVersionScan19 = regexp.MustCompile(`(Index Scan using|Index Only Scan using|Bitmap Index Scan on) ix_per_secret_key_version`)

// usesKeyVersion19 计划必须以查版索引定位，且索引条件同时包含企业、用途和版号三列。
func usesKeyVersion19(plan string) bool {
	var cond string
	for _, line := range strings.Split(plan, "\n") {
		// 首个索引条件属于实际选择的访问路径。
		if cond == "" && strings.Contains(line, "Index Cond:") {
			cond = line
		}
	}
	return keyVersionScan19.MatchString(plan) && strings.Contains(cond, "tenant_id = 1") && strings.Contains(cond, "item") && strings.Contains(cond, "key_version")
}

// explain19 执行计划探针并把全部行交给日志，便于复核耗时和缓冲命中。
func explain19(t *testing.T, tx *sql.Tx, q string) string {
	t.Helper()
	rows, err := tx.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatal("执行计划失败", err)
	}
	defer cleanup.Finish(rows.Close)
	// 保留完整执行计划以核对三列索引条件和实际行数。
	var lines []string
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			t.Fatal("读取计划失败", err)
		}
		lines = append(lines, line)
	}
	if err = rows.Err(); err != nil {
		t.Fatal("读取计划失败", err)
	}
	return strings.Join(lines, "\n")
}

// TestPER0019IndexPlan 与分线对照相同样本下，写入前查更高版和退钥统计少数版都按三列走查版索引。
func TestPER0019IndexPlan(t *testing.T) {
	d, p := staged19(t)
	if err := captured19(t, d, p); err != nil {
		t.Fatal("安装失败", err)
	}
	installed19(t, d)
	tx, err := d.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal("无法开始探针事务", err)
	}
	defer cleanup.Finish(tx.Rollback)
	if _, err = tx.ExecContext(t.Context(), planSample19); err != nil {
		t.Fatal("合成计划样本失败", err)
	}
	verifyPlans19(t, tx)
}

// verifyPlans19 样本规模先核实，统计类的计划才有对照意义。
func verifyPlans19(t *testing.T, tx *sql.Tx) {
	t.Helper()
	for _, want := range []planCount19{{2, 100}, {1, 300}} {
		if n := countVersion19(t, tx, want.version); n != want.rows {
			t.Fatalf("样本版号 %d 应有 %d 行，实际 %d 行", want.version, want.rows, n)
		}
	}
	for _, q := range planQueries19 {
		plan := explain19(t, tx, q.sql)
		t.Logf("%s\n%s", q.name, plan)
		if q.keyVersion && !usesKeyVersion19(plan) {
			t.Fatal("查询没有按企业、用途和版号走查版索引", q.name)
		}
	}
}

// planCount19 企业 1 的证件密文中某一版号应有的行数。
type planCount19 struct {
	version int32 // 密钥版号
	rows    int   // 该版号的行数
}

// countVersion19 按企业和用途统计某一版号的行数，与退钥存量统计的筛选条件相同。
func countVersion19(t *testing.T, tx *sql.Tx, version int32) int {
	t.Helper()
	var n int
	// 只数合成样本，不读取密文。
	const q = `SELECT count(*) FROM hcm_per_secret WHERE tenant_id=1 AND item='ID' AND key_version=$1`
	if err := tx.QueryRowContext(t.Context(), q, version).Scan(&n); err != nil {
		t.Fatal("统计样本失败", err)
	}
	return n
}
