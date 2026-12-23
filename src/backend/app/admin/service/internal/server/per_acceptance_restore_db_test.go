//go:build perlive && linux

// 本文件只负责恢复目标校验及所有表、主键、内容、序列和业务计数器的只读核账。
package server_test

import (
	"database/sql"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	// 标准库分别承担只读事务、标识转义和隔离路径校验。
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
)

// perRestoreSchemaPattern 只接受 perLabDB 生成的随机模式。
var perRestoreSchemaPattern = regexp.MustCompile(`^per_[a-z2-7]{26}$`)

// perRestoreDataPattern 固定恢复集群目录及八位字母数字随机段。
var perRestoreDataPattern = regexp.MustCompile(`^/dev/shm/per126275-0023restore\.[A-Za-z0-9]{8}/db$`)

// perRestoreSnapshot 仅保留摘要，不把业务原文带出数据库。
type perRestoreSnapshot struct {
	schema    string                        // 已核实的随机模式
	tables    map[string]perRestoreTable    // 每表行数、主键摘要和整行内容摘要
	sequences map[string]perRestoreSequence // 每序列 last_value 与 is_called
	counters  string                        // 业务编号计数器完整行摘要
	latest    perRestoreLatest              // 同事务内命令与事件的最新提交记录
}

// perRestoreLatest 记录两类业务事实各自的恢复点，不包含业务载荷。
type perRestoreLatest struct {
	command perRestoreRecord // 最新命令标识及提交时间
	event   perRestoreRecord // 最新事件标识及提交时间
}

// perRestoreRecord 只保存计算丢失窗口所需的非敏感字段。
type perRestoreRecord struct {
	id        int64     // 按创建时间和标识降序选出的记录号
	createdAt time.Time // 数据库保存的记录创建时间
}

// perRestoreTable 是一整张表的稳定聚合读数。
type perRestoreTable struct {
	rows    int64  // 表内物理行数
	keys    string // 有序主键摘要集合的摘要
	content string // 有序完整行摘要集合的摘要
}

// perRestoreSequence 记录序列值以及是否已经取值。
type perRestoreSequence struct {
	last   int64 // 序列最近值或初始值
	called bool  // PostgreSQL is_called 原值
}

// perRestoreTableSpec 描述从系统目录批量读出的表和主键列。
type perRestoreTableSpec struct {
	name string // 物理表名
	keys string // 逗号分隔且按主键顺序排列的列名
}

// perRestoreCapture 在同一个只读可重复读事务中完成一次完整快照。
func perRestoreCapture(t *testing.T, db *sql.DB, schema string) perRestoreSnapshot {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	if got := perRestoreCurrentSchema(t, tx); got != schema || !perRestoreSchemaPattern.MatchString(schema) {
		t.Fatal("核账连接不在本次已核实的随机模式")
	}
	// 四类读数均为固定或一次性 UNION ALL 查询，不在循环中访问数据库。
	tables := perRestoreReadTables(t, tx, schema)
	sequences := perRestoreReadSequences(t, tx, schema)
	counters := perRestoreReadCounters(t, tx)
	latest := perRestoreReadLatest(t, tx)
	return perRestoreSnapshot{schema: schema, tables: tables, sequences: sequences, counters: counters, latest: latest}
}

// perRestoreLatestSQL 同事务各取命令和事件最新一条，空表不会产生结果。
const perRestoreLatestSQL = `SELECT c.id,c.created_at,e.id,e.created_at
FROM (SELECT id,created_at FROM hcm_command ORDER BY created_at DESC,id DESC LIMIT 1) c
CROSS JOIN (SELECT id,created_at FROM hcm_event ORDER BY created_at DESC,id DESC LIMIT 1) e`

// perRestoreReadLatest 读取两个恢复点，并明确要求合成场景两类记录均非空。
func perRestoreReadLatest(t *testing.T, tx *sql.Tx) perRestoreLatest {
	t.Helper()
	var latest perRestoreLatest
	err := tx.QueryRowContext(t.Context(), perRestoreLatestSQL).Scan(
		&latest.command.id, &latest.command.createdAt, &latest.event.id, &latest.event.createdAt)
	if err == sql.ErrNoRows {
		t.Fatal("合成恢复场景的命令和事件必须非空")
	}
	ensure(t, err)
	return latest
}

// perRestoreCurrentSchema 从数据库实测当前搜索路径的首个有效模式。
func perRestoreCurrentSchema(t *testing.T, tx *sql.Tx) string {
	t.Helper()
	var schema string
	ensure(t, tx.QueryRowContext(t.Context(), "SELECT current_schema()").Scan(&schema))
	return schema
}

// perRestoreTableCatalogSQL 一次取得全部普通表及其有序主键列。
const perRestoreTableCatalogSQL = `SELECT c.relname,COALESCE((
SELECT string_agg(a.attname,',' ORDER BY k.ord)
FROM pg_index i CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY k(attnum,ord)
JOIN pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.attnum
WHERE i.indrelid=c.oid AND i.indisprimary),'')
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relkind='r' ORDER BY c.relname`

// perRestoreTableSpecs 只读取目录，不在后续循环中逐表查询。
func perRestoreTableSpecs(t *testing.T, tx *sql.Tx) []perRestoreTableSpec {
	t.Helper()
	rows, err := tx.QueryContext(t.Context(), perRestoreTableCatalogSQL)
	ensure(t, err)
	defer cleanup.Finish(rows.Close)
	var specs []perRestoreTableSpec
	// 目录结果集只在内存中累计表与主键元数据。
	for rows.Next() {
		var spec perRestoreTableSpec
		ensure(t, rows.Scan(&spec.name, &spec.keys))
		specs = append(specs, spec)
	}
	ensure(t, rows.Err())
	if len(specs) == 0 {
		t.Fatal("随机模式没有可核账表")
	}
	return specs
}

// perRestoreTableQuery 一次性构造全表 UNION ALL，所有标识符和字面量均转义。
func perRestoreTableQuery(schema string, specs []perRestoreTableSpec) string {
	parts := make([]string, 0, len(specs))
	// 这里只拼接已由 pq 转义的 SQL 片段，不执行循环查询。
	for _, spec := range specs {
		parts = append(parts, perRestoreTablePart(schema, spec))
	}
	return strings.Join(parts, " UNION ALL ")
}

// perRestoreTablePart 同时聚合行数、主键集合和完整行内容。
func perRestoreTablePart(schema string, spec perRestoreTableSpec) string {
	table := pq.QuoteIdentifier(schema) + "." + pq.QuoteIdentifier(spec.name)
	pk := "''"
	if spec.keys != "" {
		pk = "md5(ROW(" + perRestoreColumns(spec.keys) + ")::text)"
	}
	// 空表使用固定空摘要，非空表按行摘要排序消除物理顺序差异。
	return fmt.Sprintf(`SELECT %s AS name,count(*) AS row_count,
COALESCE(md5(string_agg(content,'' ORDER BY content)),'') AS content,
COALESCE(md5(string_agg(pk,'' ORDER BY pk)),'') AS keys
FROM (SELECT md5(to_jsonb(src)::text) AS content,%s AS pk FROM %s src) facts`,
		pq.QuoteLiteral(spec.name), pk, table)
}

// perRestoreColumns 将目录返回的主键列逐列安全引用。
func perRestoreColumns(keys string) string {
	columns := strings.Split(keys, ",")
	// 仅做内存标识符处理，不访问数据库。
	for i, column := range columns {
		columns[i] = "src." + pq.QuoteIdentifier(column)
	}
	return strings.Join(columns, ",")
}

// perRestoreReadTables 执行唯一一条全表内容查询并收集摘要。
func perRestoreReadTables(t *testing.T, tx *sql.Tx, schema string) map[string]perRestoreTable {
	t.Helper()
	query := perRestoreTableQuery(schema, perRestoreTableSpecs(t, tx))
	rows, err := tx.QueryContext(t.Context(), query)
	ensure(t, err)
	defer cleanup.Finish(rows.Close)
	out := make(map[string]perRestoreTable)
	// 每张表只读取批量查询返回的一行聚合摘要。
	for rows.Next() {
		var name string
		var row perRestoreTable
		ensure(t, rows.Scan(&name, &row.rows, &row.content, &row.keys))
		out[name] = row
	}
	ensure(t, rows.Err())
	return out
}

// perRestoreReadSequences 一次取得目录并以 UNION ALL 读取所有序列状态。
func perRestoreReadSequences(t *testing.T, tx *sql.Tx, schema string) map[string]perRestoreSequence {
	t.Helper()
	rows, err := tx.QueryContext(t.Context(), perRestoreSequenceCatalogSQL)
	ensure(t, err)
	names := perRestoreSequenceNames(t, rows)
	query := perRestoreSequenceQuery(schema, names)
	out := make(map[string]perRestoreSequence, len(names))
	// 没有序列时保留空集合，本场景随后会要求实际序列数非零。
	if query == "" {
		return out
	}
	perRestoreScanSequences(t, tx, query, out)
	if len(out) == 0 {
		t.Fatal("随机模式没有可核账序列")
	}
	return out
}

// perRestoreSequenceCatalogSQL 只列当前随机模式内的序列。
const perRestoreSequenceCatalogSQL = `SELECT c.relname FROM pg_class c
JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relkind='S' ORDER BY c.relname`

// perRestoreSequenceNames 在关闭目录结果集后返回全部序列名。
func perRestoreSequenceNames(t *testing.T, rows *sql.Rows) []string {
	t.Helper()
	defer cleanup.Finish(rows.Close)
	var names []string
	for rows.Next() {
		var name string
		ensure(t, rows.Scan(&name))
		names = append(names, name)
	}
	ensure(t, rows.Err())
	return names
}

// perRestoreSequenceQuery 一次构造所有序列的 UNION ALL 查询。
func perRestoreSequenceQuery(schema string, names []string) string {
	parts := make([]string, 0, len(names))
	// 标识符和名称字面量分别使用 PostgreSQL 安全引用。
	for _, name := range names {
		table := pq.QuoteIdentifier(schema) + "." + pq.QuoteIdentifier(name)
		parts = append(parts, "SELECT "+pq.QuoteLiteral(name)+",last_value,is_called FROM "+table)
	}
	return strings.Join(parts, " UNION ALL ")
}

// perRestoreScanSequences 执行一次批量序列查询，不逐个序列访问数据库。
func perRestoreScanSequences(t *testing.T, tx *sql.Tx, query string, out map[string]perRestoreSequence) {
	t.Helper()
	rows, err := tx.QueryContext(t.Context(), query)
	ensure(t, err)
	defer cleanup.Finish(rows.Close)
	for rows.Next() {
		var name string
		var sequence perRestoreSequence
		ensure(t, rows.Scan(&name, &sequence.last, &sequence.called))
		out[name] = sequence
	}
	ensure(t, rows.Err())
}

// perRestoreReadCounters 单独汇总业务计数器，避免被一般表核对掩盖。
func perRestoreReadCounters(t *testing.T, tx *sql.Tx) string {
	t.Helper()
	const query = `SELECT COALESCE(md5(string_agg(md5(to_jsonb(src)::text),'' ORDER BY md5(to_jsonb(src)::text))),'') FROM hcm_per_counter src`
	var digest string
	ensure(t, tx.QueryRowContext(t.Context(), query).Scan(&digest))
	return digest
}

// perRestoreCompare 要求模式、表、序列、业务计数器及最新记录完全一致。
func perRestoreCompare(t *testing.T, before, after perRestoreSnapshot) {
	t.Helper()
	if before.schema != after.schema || !maps.Equal(before.tables, after.tables) {
		t.Fatal("恢复前后模式、表行数、主键或内容不一致")
	}
	if !maps.Equal(before.sequences, after.sequences) {
		t.Fatal("恢复前后序列值或 is_called 不一致")
	}
	if before.counters != after.counters {
		t.Fatal("恢复前后业务计数器摘要不一致")
	}
	perRestoreCompareLatest(t, before.latest, after.latest)
}

// perRestoreCompareLatest 按标识和实际时刻比较，避免时区表示造成误判。
func perRestoreCompareLatest(t *testing.T, before, after perRestoreLatest) {
	t.Helper()
	commands := before.command.id == after.command.id && before.command.createdAt.Equal(after.command.createdAt)
	events := before.event.id == after.event.id && before.event.createdAt.Equal(after.event.createdAt)
	if !commands || !events {
		t.Fatal("恢复前后最新命令或事件标识、时间不一致")
	}
}

// perRestorePrepareTarget 校验独立恢复库后，仅在目标库设置角色搜索路径。
func perRestorePrepareTarget(t *testing.T, source *sql.DB, schema string) string {
	t.Helper()
	raw := perRestoreTargetDSN(t)
	db, err := sql.Open("postgres", raw)
	ensure(t, err)
	defer cleanup.Finish(db.Close)
	perRestoreTargetIdentity(t, db)
	perRestoreTargetEmpty(t, db, schema)
	perRestoreDistinct(t, source, db)
	perRestoreSetSearchPath(t, db, schema)
	return raw
}

// perRestoreTargetDSN 固定恢复库、回环端口和角色，密码只要求非空且不回显。
func perRestoreTargetDSN(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("PER_LAB_RESTORE_DSN")
	u, err := url.Parse(raw)
	valid := err == nil && u.Scheme == "postgres" && u.Host == "127.0.0.1:45491"
	valid = valid && u.Path == "/plat_dev" && u.RawQuery == "sslmode=disable"
	if !valid || !perLabCredentials(u.User) || u.Opaque != "" || u.RawPath != "" || u.Fragment != "" {
		t.Fatal("PER_LAB_RESTORE_DSN 不是核准的独立恢复库地址")
	}
	return raw
}

// perRestoreTargetIdentity 严格核对数据目录、库名和登录角色。
func perRestoreTargetIdentity(t *testing.T, db *sql.DB) {
	t.Helper()
	var directory, database, user string
	const query = "SELECT current_setting('data_directory'),current_database(),current_user"
	ensure(t, db.QueryRowContext(t.Context(), query).Scan(&directory, &database, &user))
	want := os.Getenv("PER_LAB_RESTORE_DATA")
	if directory != want || filepath.Clean(directory) != directory || !perRestoreDataPattern.MatchString(directory) {
		t.Fatal("恢复库数据目录不符合固定隔离目录")
	}
	if database != "plat_dev" || user != "perlab" {
		t.Fatal("恢复库名称或角色不符")
	}
}

// perRestoreTargetEmpty 要求公共模式无表、目标无同名模式且扩展位于 public。
func perRestoreTargetEmpty(t *testing.T, db *sql.DB, schema string) {
	t.Helper()
	const query = `SELECT NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public'),
NOT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1),
EXISTS(SELECT 1 FROM pg_extension WHERE extname='btree_gist' AND extnamespace='public'::regnamespace)`
	var publicEmpty, schemaAbsent, extension bool
	ensure(t, db.QueryRowContext(t.Context(), query, schema).Scan(&publicEmpty, &schemaAbsent, &extension))
	if !publicEmpty || !schemaAbsent || !extension {
		t.Fatal("恢复库公共模式、目标模式或 btree_gist 前置条件不符")
	}
}

// perRestoreDistinct 用集群标识和地址共同确认源与目标完全不同。
func perRestoreDistinct(t *testing.T, source, target *sql.DB) {
	t.Helper()
	var sourceID, targetID uint64
	const query = "SELECT system_identifier FROM pg_control_system()"
	ensure(t, source.QueryRowContext(t.Context(), query).Scan(&sourceID))
	ensure(t, target.QueryRowContext(t.Context(), query).Scan(&targetID))
	if sourceID == targetID || perLabDSN(t) == perRestoreTargetDSN(t) {
		t.Fatal("源库与恢复库不是完全不同的独立实例")
	}
}

// perRestoreSetSearchPath 只对恢复库的 perlab 角色设置原随机模式及 public。
func perRestoreSetSearchPath(t *testing.T, db *sql.DB, schema string) {
	t.Helper()
	quoted := pq.QuoteIdentifier(schema)
	_, err := db.ExecContext(t.Context(), "ALTER ROLE perlab IN DATABASE plat_dev SET search_path TO "+quoted+",public")
	ensure(t, err)
}

// perRestoreTargetSnapshot 以新连接读取恢复库，验证角色搜索路径已经生效。
func perRestoreTargetSnapshot(t *testing.T, raw, schema string) perRestoreSnapshot {
	t.Helper()
	db, err := sql.Open("postgres", raw)
	ensure(t, err)
	defer cleanup.Finish(db.Close)
	snapshot := perRestoreCapture(t, db, schema)
	return snapshot
}
