// 使用真实公司版和门店版验证批量导入的逐行授权。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/policy"
)

// importPermit57 模拟目录已核的整份授权，不从模板构造权限。
func importPermit57() ImportPermit {
	at := time.Unix(1800000000, 0)
	q := policy.Request{Tenant: 1, Book: 8, Member: 4, Actor: "经办", At: at, Date: "2027-01-01", Objects: []string{"门店叶"}, Group: "组"}
	fields := map[string][]string{}
	// 新人实际模板的全组字段必须同属一份授权。
	for _, k := range []string{"file", "name", "company", "store", "position", "relation", "payGroup", "salary", "date", "exemptReason"} {
		fields[k] = []string{"read", "write"}
	}
	g := policy.Grant{Tenant: 1, Book: 8, Member: 4, From: at, Until: at.Add(time.Hour), First: q.Date, Last: q.Date,
		Enabled: true, Menu: "personnel", Action: "import", State: []string{"STATELESS"}, Fields: fields, Ceiling: q.Objects, Objects: q.Objects, Groups: []string{"组"}}
	return ImportPermit{Request: q, Org: 11, Grants: []policy.Grant{g}}
}

// TestPER0057RowPermissions 独立店只看工资、跨角色拼接、显式拒绝及本人操作一律不得通过。
func TestPER0057RowPermissions(t *testing.T) {
	ctx, db := dirEntFixture(t)
	store := per.InitialFieldMatrix()
	store["handle"]["salary"] = "read"
	db.HcmPerFieldPolicy.CreateBulk(matrixRow13(db, 1, per.InitialFieldMatrix()), matrixRow13(db, 2, store).SetOrgID(10)).ExecX(ctx)
	p := importPermit57()
	// 用同一原行分别核对公司授权、独立店版及显式拒绝。
	check := func(want bool) {
		t.Helper()
		x := ImportIndex{Tenant: 1, Reviews: map[int]ImportReview{2: {Checked: true}}, Facts: map[int]perfile.ImportIdentity{2: {Subject: "本人", Company: "company", Book: 8, RegKey: "0001"}}}
		got, err := x.Restrict(ctx, db, ImportAuthority{Layout: perfile.HireLayout, Rows: map[int]ImportPermit{2: p}})
		if err != nil || got.Reviews[2].Checked != want || !x.Reviews[2].Checked {
			t.Fatal("预检核权错误", err, want)
		}
	}
	check(true)
	p.Org = 10
	check(false)
	denyImport57(check, &p)
}

// denyImport57 同一批不能借用别的范围或多条角色拼齐字段。
func denyImport57(check func(bool), p *ImportPermit) {
	*p = importPermit57()
	g := importPermit57().Grants[0]
	delete(g.Fields, "file")
	delete(p.Grants[0].Fields, "salary")
	p.Grants = append(p.Grants, g)
	check(false)
	// 拒绝优先，即使已经有整份批准。
	*p = importPermit57()
	g.Deny = true
	p.Grants = append(p.Grants, g)
	check(false)
	*p = importPermit57()
	p.Request.Actor = "本人"
	check(false)
	p.Request.Actor, p.Request.Book = "经办", 9
	check(false)
}

// TestPER0057ImportRead 写入必须能核对原值，名单不能复用新人资格或无视拒读。
func TestPER0057ImportRead(t *testing.T) {
	p := importPermit57()
	f := perfile.ImportIdentity{Subject: "本人", Company: "company", Book: 8, RegKey: "0001"}
	p.Grants[0].Fields["salary"] = []string{"write"}
	if p.permits(1, f, perfile.HireLayout) {
		t.Fatal("只写未获读权")
	}
	p = importPermit57()
	g := importPermit57().Grants[0]
	g.Deny, g.Fields = true, map[string][]string{"salary": {"read"}}
	p.Grants = append(p.Grants, g)
	if p.permits(1, f, perfile.HireLayout) {
		t.Fatal("忽略工资拒读")
	}
	// 名单的身份和卡号独立验权。
	p = importPermit57()
	f.RegKey, f.StaffNo = "", "0001"
	if p.permits(1, f, perfile.OpeningLayout) {
		t.Fatal("新人权限放行启用名单")
	}
}
