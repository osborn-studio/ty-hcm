//go:build perload

// 新人文件从 0057 同一模板生成，保留文本编号。
package localdb

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/service"
)

// workbook 合成不同姓名、相同岗位和工资组，按预发登记号逐行填写。
func (s scale69) workbook() ([]byte, error) {
	ids := s.registrations()
	raw, err := perfile.HireLayout.Template(ids)
	if err != nil {
		return nil, err
	}
	sheets, err := perfile.ReadWorkbook(raw)
	if err != nil {
		return nil, err
	}
	// 与真实表的门店、账套和岗位测试键对应。
	for i, id := range ids {
		shop := fmt.Sprintf("SYN-%d", i%s.stores+1)
		sheets[0].Rows[i+1] = []string{id, fmt.Sprintf("合成新人%d", i+1), "", "SYN-CO", shop, "SYN-POST",
			"兼职工", "SYN-PAY", "1032.45", "2028-02-29", "", "", "是", ""}
	}
	return perfile.Workbook(sheets)
}

// registrations 与数据库 lpad 一致，左侧零必须保留。
func (s scale69) registrations() []string {
	ids := make([]string, s.hires)
	for i := range ids {
		ids[i] = fmt.Sprintf("%010d", i+1)
	}
	return ids
}

// preflight 从文件验签到分组结束，任一行不合格、文件为空或登记错误均不给成功计时。
func (p probe69) preflight(ctx context.Context, raw []byte) error {
	first := time.Now()
	b := directory.ImportPreflight{Layout: perfile.HireLayout, Revision: "SYN", Scope: "SYN", First: first, Digest: sha256.Sum256(raw)}
	got, err := service.ReviewHires(b, raw, first, func(rows []perfile.Row) (service.HireIndex, error) {
		return p.inspect(ctx, rows)
	})
	if err != nil {
		return err
	}
	return p.accepted(ctx, got)
}

// accepted 除了预检返回成功，还要核对快照、组数和逐行结果。
func (p probe69) accepted(ctx context.Context, got service.HirePreview) error {
	notices := got.Notices()
	if len(notices) != p.s.hires || got.Snapshot() == "" {
		return errProbe69
	}
	// 有业务错误时不给预检成功计时。
	for _, n := range notices {
		if n.State != "ELIGIBLE" {
			return errProbe69
		}
	}
	return ctx.Err()
}

// registration69 只使用合成登记和预设门店。
type registration69 struct {
	key, subject, store string // 登记号、预发主体和预期店号
}

// index 整批核验仅一次查询，不按行请求数据库。
func (p probe69) index(ctx context.Context) (map[string]registration69, error) {
	const q = `SELECT r.reg_key,r.subject_key,o.code FROM hcm_per_registration r
	JOIN sys_org_units o ON o.tenant_id=r.tenant_id AND o.id=4001+(r.reg_key::int-1)%$1
	WHERE r.tenant_id=1 AND r.state='ISSUED' AND r.issue_book_id=1 AND r.case_id IS NULL`
	rows, e := p.d.db.QueryContext(ctx, q, p.s.stores)
	if e != nil {
		return nil, e
	}
	defer cleanup.Finish(rows.Close)
	// 按实际预发登记键核对。
	all := map[string]registration69{}
	for rows.Next() {
		var r registration69
		if e = rows.Scan(&r.key, &r.subject, &r.store); e != nil {
			return nil, e
		}
		all[r.key] = r
	}
	return all, rows.Err()
}

// inspect 只模拟当前合成场景的授权和新人核实结论，不作为正式身份判断。
func (p probe69) inspect(ctx context.Context, rows []perfile.Row) (service.HireIndex, error) {
	all, e := p.index(ctx)
	if e != nil || len(all) != p.s.hires || len(rows) != p.s.hires {
		return service.HireIndex{}, errProbe69
	}
	x := directory.ImportIndex{Tenant: 1, Receive: 1, Facts: map[int]perfile.ImportIdentity{}, Reviews: map[int]directory.ImportReview{}, History: map[string]perselect.PriorLine{}}
	matches := map[int]service.HireMatch{}
	// 登记按原号定位，顺序不影响。
	for _, row := range rows {
		r, ok := all[row.Values["入职登记号"]]
		if !ok || r.store != row.Values["门店"] {
			return service.HireIndex{}, errProbe69
		}
		f := perfile.ImportIdentity{RegKey: r.key, Subject: r.subject, Company: "SYN-CO", Book: 1}
		x.Facts[row.Line], x.Reviews[row.Line] = f, directory.ImportReview{Checked: true}
		x.History[f.Origin(1)] = perselect.PriorLine{}
		matches[row.Line] = service.HireMatch{Registration: r.key, Subject: r.subject, Decision: "NEW"}
	}
	return service.HireIndex{Index: x, Matches: matches}, nil
}
