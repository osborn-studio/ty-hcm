//go:build perlive && linux

// 本文件在专用随机模式内装配一次性数据库故障，专属序列的读数即触发凭据。
package server_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// perFaultSlowDelay 是慢写入在数据库内的停留时长，与触发器内 pg_sleep 的秒数一致。
const perFaultSlowDelay = 11 * time.Second

// perFaultFiredWaitLimit 沿用原用例确认报告中断的六秒上限。
const perFaultFiredWaitLimit = 6 * time.Second

// perFaultReportWaitLimit 从真实上传开始计时，总计十四秒后复核慢报告。
const perFaultReportWaitLimit = 14 * time.Second

// perFaultFunctionSQL 是唯一的故障函数：专属序列按触发器参数命名，取值不随事务回滚。
const perFaultFunctionSQL = `CREATE OR REPLACE FUNCTION per_fault_once() RETURNS trigger LANGUAGE plpgsql AS $fault$
DECLARE counter text := quote_ident(TG_TABLE_SCHEMA) || '.per_fault_' || TG_ARGV[0] || '_seq';
BEGIN
	-- 只在本轮随机专用模式内注入，其他模式原样放行。
	IF TG_TABLE_SCHEMA !~ '^per_' THEN RETURN NEW; END IF;
	-- 序列取值不随事务回滚，首次之后同一序列的写入均放行。
	IF nextval(counter::regclass) <> 1 THEN RETURN NEW; END IF;
	-- 慢写入只在首次报告时停留，其余模式首次写入即拒绝该行。
	IF TG_ARGV[0] = 'slow' THEN PERFORM pg_sleep(11); ELSE RAISE EXCEPTION 'per live % fault', TG_ARGV[0] USING ERRCODE = 'P0001'; END IF;
	RETURN NEW;
END $fault$`

// perFaultMountedSQL 以系统目录定位触发器所在的表，模式取连接的实测值。
const perFaultMountedSQL = "SELECT c.relname FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND t.tgname=$1 AND NOT t.tgisinternal"

// perFaultReportSQL 回读报告行的创建时刻与数据库当前时刻。
const perFaultReportSQL = "SELECT created_at,clock_timestamp() FROM hcm_per_artifact WHERE kind='REPORT'"

// perFaultBatchSQL 以一条读数汇总批次状态、已落库的报告数和租期是否届满。
const perFaultBatchSQL = "SELECT state,(SELECT count(*) FROM hcm_per_artifact WHERE kind='REPORT'),COALESCE(lease_until<clock_timestamp(),false) FROM hcm_per_batch"

// perFaultSpec 描述一种故障的专属序列、触发器和读数语句，全部是固定字面量。
type perFaultSpec struct {
	sequence string // 建立专属序列的语句
	trigger  string // 只挂在指定表指定写入上的触发器
	read     string // 回读专属序列 is_called 与 last_value 的语句
	table    string // 触发器必须挂载的唯一表
}

// perFaultSpecs 三种故障共用一个函数，各自只影响本轮随机模式内的一张表。
var perFaultSpecs = map[string]perFaultSpec{
	// 审计故障拒绝变更审计的首次写入，使业务事务整体回滚。
	"audit": {
		sequence: "CREATE SEQUENCE per_fault_audit_seq",
		trigger:  "CREATE TRIGGER per_fault_audit BEFORE INSERT ON hcm_per_change FOR EACH ROW EXECUTE FUNCTION per_fault_once('audit')",
		read:     "SELECT is_called,last_value FROM per_fault_audit_seq",
		table:    "hcm_per_change",
	},
	// 报告故障拒绝错误报告的首次写入，模拟报告提交前中断。
	"report": {
		sequence: "CREATE SEQUENCE per_fault_report_seq",
		trigger:  "CREATE TRIGGER per_fault_report BEFORE INSERT ON hcm_per_artifact FOR EACH ROW WHEN (NEW.kind='REPORT') EXECUTE FUNCTION per_fault_once('report')",
		read:     "SELECT is_called,last_value FROM per_fault_report_seq",
		table:    "hcm_per_artifact",
	},
	// 慢写入只让错误报告的首次写入停留，不拒绝。
	"slow": {
		sequence: "CREATE SEQUENCE per_fault_slow_seq",
		trigger:  "CREATE TRIGGER per_fault_slow BEFORE INSERT ON hcm_per_artifact FOR EACH ROW WHEN (NEW.kind='REPORT') EXECUTE FUNCTION per_fault_once('slow')",
		read:     "SELECT is_called,last_value FROM per_fault_slow_seq",
		table:    "hcm_per_artifact",
	},
}

// perFault 保存已装配的一次性数据库故障，连接与模式在整个用例内保持不变。
type perFault struct {
	db     *sql.DB // 与当前夹具同处本轮随机模式的原生连接
	mode   string  // audit、report 或 slow
	schema string  // 连接实测得到的本轮随机模式名
}

// perFaultArm 核对原生连接后，在当前随机模式装配指定故障，并确认专属序列尚未取值。
func perFaultArm(t *testing.T, f *fixture, mode string) *perFault {
	t.Helper()
	db, schema := perFaultDB(t, f)
	live := &perFault{db: db, mode: mode, schema: schema}
	live.install(t)
	live.mounted(t)
	// 装配后的序列必须尚未取值，之后的读数才可作为触发凭据。
	live.fresh(t)
	t.Logf("故障 %s 已装配于本轮随机模式 %s，专属序列尚未取值", mode, schema)
	return live
}

// perFaultDB 依次核对连接标识、真实服务登记、随机模式与数据目录，再返回原生连接与实测模式。
func perFaultDB(t *testing.T, f *fixture) (*sql.DB, string) {
	t.Helper()
	// 连接标识沿用本轮装配校验，并要求夹具已登记真实服务进程。
	raw := perLabDSN(t)
	perFaultWired(t, f)
	db, err := sql.Open("postgres", raw)
	ensure(t, err)
	t.Cleanup(func() { _ = db.Close() })
	// 先实测模式与数据目录，再与夹具账套交叉核对，确保不跨库装配故障。
	schema := perFaultSchema(t, db)
	perFaultSame(t, db, f)
	return db, schema
}

// perFaultWired 只允许已登记真实服务进程的夹具装配故障。
func perFaultWired(t *testing.T, f *fixture) {
	t.Helper()
	if _, ok := perLabRegistry.Load(f.db); !ok {
		t.Fatal("当前夹具未接入人员独立服务")
	}
}

// perFaultSchema 实测当前模式须为本轮随机模式，数据目录须与本轮环境值一致。
func perFaultSchema(t *testing.T, db *sql.DB) string {
	t.Helper()
	var schema string
	ensure(t, db.QueryRowContext(t.Context(), "SELECT current_schema()").Scan(&schema))
	if !strings.HasPrefix(schema, "per_") {
		t.Fatalf("当前模式 %q 不是本轮随机模式", schema)
	}
	// 数据目录、库名、角色和公共模式沿用本轮集群的既有核对。
	perLabVerifyCluster(t, db)
	return schema
}

// perFaultSame 以夹具账套的创建时刻核对原生连接与夹具读取的是同一随机模式。
func perFaultSame(t *testing.T, db *sql.DB, f *fixture) {
	t.Helper()
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	var created time.Time
	err := db.QueryRowContext(t.Context(), "SELECT created_at FROM hcm_book WHERE id=$1", book.ID).Scan(&created)
	if err != nil || !created.Equal(book.CreatedAt) {
		t.Fatal("原生连接与当前夹具不在同一随机模式", err)
	}
}

// perFaultState 是专属序列的实测读数。
type perFaultState struct {
	called bool  // 触发器是否已向专属序列取值
	last   int64 // 最近取出的序号，即触发器累计调用次数
}

// spec 返回当前模式登记的固定语句，未登记的模式直接终止。
func (p *perFault) spec(t *testing.T) perFaultSpec {
	t.Helper()
	spec, ok := perFaultSpecs[p.mode]
	if !ok {
		t.Fatalf("未登记的故障模式 %q", p.mode)
	}
	return spec
}

// install 依次建立公共函数、专属序列和触发器，均为不含外部输入的固定语句。
func (p *perFault) install(t *testing.T) {
	t.Helper()
	spec := p.spec(t)
	// 逐条执行固定语句，不经循环访问数据库。
	_, err := p.db.ExecContext(t.Context(), perFaultFunctionSQL)
	ensure(t, err)
	_, err = p.db.ExecContext(t.Context(), spec.sequence)
	ensure(t, err)
	_, err = p.db.ExecContext(t.Context(), spec.trigger)
	ensure(t, err)
}

// mounted 以系统目录确认触发器恰好挂在当前模式登记的那张表上。
func (p *perFault) mounted(t *testing.T) {
	t.Helper()
	spec, table := p.spec(t), ""
	err := p.db.QueryRowContext(t.Context(), perFaultMountedSQL, "per_fault_"+p.mode).Scan(&table)
	// 找不到触发器或挂错表都不得继续，避免故障落到其他表或其他模式。
	if err != nil || table != spec.table {
		t.Fatalf("触发器未挂在 %s 上：%v", spec.table, err)
	}
}

// read 回读专属序列的 is_called 与 last_value，均取自数据库实测。
func (p *perFault) read(t *testing.T) perFaultState {
	t.Helper()
	var state perFaultState
	ensure(t, p.db.QueryRowContext(t.Context(), p.spec(t).read).Scan(&state.called, &state.last))
	return state
}

// fresh 装配后专属序列必须尚未取值。
func (p *perFault) fresh(t *testing.T) {
	t.Helper()
	if state := p.read(t); state.called {
		t.Fatalf("专属序列在装配后已被取值 %d 次", state.last)
	}
}

// shots 要求触发器确已触发，返回累计触发次数。
func (p *perFault) shots(t *testing.T) int64 {
	t.Helper()
	state := p.read(t)
	// 未被取值说明故障并未发生，不得当作业务通过。
	if !state.called {
		t.Fatal("专属序列未被取值，数据库触发器没有触发")
	}
	return state.last
}

// once 要求触发器恰好触发一次，读数取自专属序列而非测试预设。
func (p *perFault) once(t *testing.T) bool {
	t.Helper()
	return p.shots(t) == 1
}

// settled 回查后先执行原核对，再确认专属序列没有新增取值。
func (p *perFault) settled(t *testing.T, verify func()) {
	t.Helper()
	verify()
	// 回查原尝试只能读取结果，不得再次尝试写入审计表。
	if !p.once(t) {
		t.Fatal("回查原尝试重复写入审计")
	}
}

// awaitFired 在六秒上限内等待一次，再以专属序列的真实读数判定故障。
func (p *perFault) awaitFired(t *testing.T) perFaultState {
	t.Helper()
	perFaultWait(t, perFaultFiredWaitLimit)
	return p.read(t)
}

// awaitReport 从真实上传起计算等待余额，保证十四秒后只复核一次报告。
func (p *perFault) awaitReport(t *testing.T, start time.Time) {
	t.Helper()
	remaining := perFaultReportWaitLimit - time.Since(start)
	if remaining > 0 {
		perFaultWait(t, remaining)
	}
}

// perFaultWait 使用测试上下文约束单次等待，不轮询数据库。
func perFaultWait(t *testing.T, wait time.Duration) {
	t.Helper()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	// 计时届满或测试取消都会结束等待，随后由调用方读取真实证据。
	select {
	case <-timer.C:
	case <-t.Context().Done():
		t.Fatal("有界等待被测试上下文终止", t.Context().Err())
	}
}

// report 回读报告行的创建时刻与提交可见时刻，二者均取自数据库时钟。
func (p *perFault) report(t *testing.T) (time.Duration, time.Time) {
	t.Helper()
	var created, visible time.Time
	ensure(t, p.db.QueryRowContext(t.Context(), perFaultReportSQL).Scan(&created, &visible))
	return visible.Sub(created), created
}

// unfinished 以数据库读数确认报告未落库、批次仍在预检且租期已经届满。
func (p *perFault) unfinished(t *testing.T) {
	t.Helper()
	var state string
	var reports int64
	var expired bool
	ensure(t, p.db.QueryRowContext(t.Context(), perFaultBatchSQL).Scan(&state, &reports, &expired))
	// 任一读数不符都说明中断未按预期保留，不得进入恢复。
	if state != "CHECKING" || reports != 0 || !expired {
		t.Fatalf("报告未完成或租期未届满：状态 %s 报告 %d 租期已届满 %v", state, reports, expired)
	}
}
