//go:build perload

// 仅显式启用 0069 时，使用独立随机模式验证极小样本与测量工具。
package localdb

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPER0069Scale 核对正式参数，只对小样本执行生成。
func TestPER0069Scale(t *testing.T) {
	s := loadScale69(true)
	if s.people != 10000 || s.stores != 100 || s.people*s.spans != 50000 || s.hires != 10000 {
		t.Fatal("正式规模不符")
	}
	s = loadScale69(false)
	if s.people != 6 || s.stores != 3 || s.spans != 5 || s.hires != 6 {
		t.Fatal("误用大样本")
	}
}

// TestPER0069Rows 真实安装 0011 后提交一次，读回每店人数与逐人连续五段。
func TestPER0069Rows(t *testing.T) {
	d := install69(t)
	s := loadScale69(false)
	if err := s.seed(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	verifyTotals69(t, d)
	if err := s.verify(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	// 同一模式再次执行必须拒绝。
	if err := s.seed(t.Context(), d); err == nil {
		t.Fatal("重复写入已有数据的模式")
	}
}

// verifyTotals69 提交后以单独读查询核对实体数量。
func verifyTotals69(t *testing.T, d *Database) {
	t.Helper()
	var stores, people, work, spans, active int
	err := d.db.QueryRowContext(t.Context(), `SELECT
	(SELECT count(*) FROM sys_org_units),(SELECT count(*) FROM hcm_per_person),
	(SELECT count(*) FROM hcm_per_employment),count(*),count(*) FILTER(WHERE valid_until IS NULL)
	FROM hcm_per_segment`).Scan(&stores, &people, &work, &spans, &active)
	if err != nil || stores != 3 || people != 6 || work != 6 || spans != 30 || active != 6 {
		t.Fatal(err, stores, people, work, spans, active)
	}
}

// TestPER0069File 真实新人模板、物理行和登记号均合法，按店均匀分布。
func TestPER0069File(t *testing.T) {
	raw, err := loadScale69(false).workbook()
	if err != nil || len(raw) > perfile.MaxFile {
		t.Fatal(err)
	}
	rows, err := perfile.HireLayout.Check(raw)
	if err != nil || len(rows) != 6 {
		t.Fatal("工作簿行数", err)
	}
	checkRows69(t, rows)
}

// checkRows69 不接受空编号、数值型编号或失衡分布。
func checkRows69(t *testing.T, rows []perfile.Row) {
	t.Helper()
	reg, stores := map[string]bool{}, map[string]int{}
	for _, r := range rows {
		key := r.Values["入职登记号"]
		if len(r.Issues) != 0 || reg[key] || key == "" || key[0] != '0' {
			t.Fatal("登记或字段错误", r.Line)
		}
		reg[key] = true
		stores[r.Values["门店"]]++
	}
	// 隔离样本恰有三个店。
	if len(stores) != 3 || stores["SYN-1"] != 2 || stores["SYN-2"] != 2 || stores["SYN-3"] != 2 {
		t.Fatal("门店缺失或分布错误")
	}
}

// TestPER0069Probes 测量时使用真实工作簿和名册投影，不能以空读或错误页通过。
func TestPER0069Probes(t *testing.T) {
	p, raw := prepare69(t, loadScale69(false))
	ctx := t.Context()
	if p.list(ctx, 0) != nil || p.detail(ctx, 5) != nil || p.preflight(ctx, raw) != nil {
		t.Fatal("有效业务结果被拒绝")
	}
	// 导入总数、登记或门店不符均不可达标。
	bad := invalidFile69(t, raw)
	if p.preflight(ctx, bad) == nil || p.preflight(ctx, nil) == nil {
		t.Fatal("错误文件通过")
	}
	if p.detail(ctx, 99) == nil {
		t.Fatal("查无此人通过")
	}
}

// invalidFile69 工作簿格式仍合法，但实际登记不属于本次。
func invalidFile69(t *testing.T, raw []byte) []byte {
	t.Helper()
	v, e := perfile.ReadWorkbook(raw)
	if e != nil {
		t.Fatal(e)
	}
	v[0].Rows[2][0] = "0000012345"
	bad, e := perfile.Workbook(v)
	if e != nil {
		t.Fatal(e)
	}
	return bad
}

// prepare69 装配已提交的合成表和同源新人文件。
func prepare69(t *testing.T, s scale69) (probe69, []byte) {
	t.Helper()
	d := install69(t)
	if err := s.seed(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	// 一次性建立本随机模式的查询统计，避免刚装载的万行表被误估为单行。
	const stats = `ANALYZE hcm_per_person, hcm_per_employment, hcm_per_segment,
		hcm_per_identifier, hcm_per_term, hcm_per_registration, sys_org_units`
	if _, err := d.db.ExecContext(t.Context(), stats); err != nil {
		t.Fatal(err)
	}
	if err := s.verify(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	// 工作簿用相同配置独立生成。
	raw, err := s.workbook()
	if err != nil {
		t.Fatal(err)
	}
	return probe69{d: d, s: s}, raw
}

// TestPER0069Statistics 装载后立即预热，不能等后台统计碰巧赶上第一轮读取。
func TestPER0069Statistics(t *testing.T) {
	p, _ := prepare69(t, loadScale69(false))
	const sql = `SELECT count(DISTINCT tablename) FROM pg_stats
	WHERE schemaname=current_schema() AND tablename IN
	('hcm_per_person','hcm_per_employment','hcm_per_segment','hcm_per_identifier',
	'hcm_per_term','hcm_per_registration','sys_org_units')`
	var tables int
	if err := p.d.db.QueryRowContext(t.Context(), sql).Scan(&tables); err != nil || tables != 7 {
		t.Fatal("预检与读取缺少合成数据统计", tables, err)
	}
}
