//go:build perload

// 0069 演练从合成库读到 0061 和 0062 投影，不替代真实会话验收。
package localdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// probe69 无权访问本次随机模式之外的员工。
type probe69 struct {
	d *Database // 本次临时库
	s scale69   // 校验所需样本规模
}

// day69 四段历史结束，第五段开始，适合验证单日去重。
const day69 = "2028-02-29"

// errProbe69 只报告失败类别，不回显业务字段。
var errProbe69 = errors.New("合成数据与测量结果不符")

// coverage69 逐人复核半开区间的连续性和每店分布。
const coverage69 = `WITH cuts AS (
 SELECT employment_id,org_id,valid_from,valid_until,
 lead(valid_from) OVER(PARTITION BY employment_id ORDER BY valid_from) AS following
 FROM hcm_per_segment WHERE tenant_id=1 AND kind='PRIMARY' AND replaced_by IS NULL
), works AS (
 SELECT employment_id,org_id FROM cuts GROUP BY employment_id,org_id
 HAVING count(*)=$1 AND min(valid_from)=date '2028-02-29'-400
 AND bool_and(valid_until IS NOT DISTINCT FROM following)
 AND count(*) FILTER(WHERE valid_from=date '2028-02-29' AND valid_until IS NULL)=1
), stores AS (
 SELECT org_id FROM works GROUP BY org_id HAVING count(*)=$2
)
SELECT (SELECT count(*) FROM stores),(SELECT count(*) FROM works),(SELECT count(*) FROM cuts),
 (SELECT count(*) FROM hcm_per_registration),(SELECT count(*) FROM hcm_per_person)`

// verify 正式规模和小样本运行同一核对。
func (s scale69) verify(ctx context.Context, d *Database) error {
	var stores, work, spans, reg, people int
	if err := d.db.QueryRowContext(ctx, coverage69, s.spans, s.people/s.stores).Scan(&stores, &work, &spans, &reg, &people); err != nil {
		return err
	}
	if stores != s.stores || work != s.people || spans != s.spans*s.people || reg != s.hires || people != s.people {
		return errProbe69
	}
	return nil
}

// current69 批量读取当日工作、工号及正式状态，合成库不含其他身份。
const current69 = `SELECT s.id,p.person_key,e.employment_no,s.segment_no,e.hired_on::text,s.valid_from::text,
 p.display_name,i.value_key,s.worksite_key,s.position_key,e.employer_key,s.pay_group,t.value_key
 FROM hcm_per_segment s JOIN hcm_per_employment e ON e.tenant_id=s.tenant_id AND e.id=s.employment_id
 JOIN hcm_per_person p ON p.tenant_id=e.tenant_id AND p.id=e.person_id
 JOIN hcm_per_identifier i ON i.tenant_id=p.tenant_id AND i.person_id=p.id AND i.kind='STAFF' AND i.namespace=e.employer_key
 JOIN hcm_per_term t ON t.tenant_id=e.tenant_id AND t.employment_id=e.id AND t.axis='STATUS' AND t.replaced_by IS NULL
 WHERE s.tenant_id=1 AND s.kind='PRIMARY' AND s.replaced_by IS NULL AND s.valid_from<=$1
 AND (s.valid_until IS NULL OR s.valid_until>$1) AND t.valid_from<=$1 AND i.valid_from<=$1
 AND (t.valid_until IS NULL OR t.valid_until>$1) AND (i.valid_until IS NULL OR i.valid_until>$1)`

// project69 保留文本工号及业务日，不按系统时区转换日期。
func project69(row interface{ Scan(...any) error }) (per.DailyWork, error) {
	w := per.DailyWork{Kind: "PRIMARY", CompanyID: 1}
	var name, staff, store, position, company, pay, status string
	err := row.Scan(&w.ID, &w.Root, &w.Job, &w.Segment, &w.Entry, &w.From, &name, &staff, &store, &position, &company, &pay, &status)
	w.Fields = map[string]string{"name": name, "staffNo": staff, "store": store, "position": position, "company": company, "payGroup": pay, "status": status, "date": w.Entry}
	return w, err
}

// store69 一次查询装配整店可见事实。
func store69(rows *sql.Rows) ([]per.DailyWork, error) {
	defer cleanup.Finish(rows.Close)
	var list []per.DailyWork
	for rows.Next() {
		w, e := project69(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

// list 每次核对门店、条数、快照和人员数，不能仅判断查询未报错。
func (p probe69) list(ctx context.Context, n int) error {
	store := n % p.s.stores
	rows, e := p.d.db.QueryContext(ctx, current69+" AND s.org_id=$2", day69, 4001+store)
	if e != nil {
		return e
	}
	all, e := store69(rows)
	if e != nil {
		return e
	}
	b := directory.RosterBasis{Today: day69, Principal: "SYN", Scope: "SYN", Epoch: "1", Watermark: "1", Works: all}
	// 从生产投影读第一页。
	q := per.DailyQuery{Day: day69, Size: 20, Filters: map[string]string{"store": fmt.Sprintf("SYN-%d", store+1)}}
	page, e := b.Page(q)
	want := p.s.people / p.s.stores
	if e != nil || page.Total != want || page.Jobs != want || page.Segments != want || len(page.Items) != min(20, want) || page.Snapshot == "" {
		return errProbe69
	}
	return nil
}

// detail 按指定雇佣读当日投影并比对完整文本工号，不能以另一人的响应顶替。
func (p probe69) detail(ctx context.Context, n int) error {
	target := directory.DetailTarget{DetailScope: directory.DetailScope{Employment: int64(n + 1), Company: 1}, Day: day69}
	q := directory.DetailRequest{Target: target, Principal: "SYN", Return: per.DailyQuery{Day: day69}}
	v, e := q.Read(func(k directory.DetailTarget) (directory.DetailBasis, error) {
		w, err := project69(p.d.db.QueryRowContext(ctx, current69+" AND e.id=$2", day69, k.Employment))
		return directory.DetailBasis{Target: k, Principal: q.Principal, Today: day69, Current: true, Work: w}, err
	})
	if e != nil || v.Fields["staffNo"] != fmt.Sprintf("%08d", n+1) {
		return errProbe69
	}
	return nil
}
