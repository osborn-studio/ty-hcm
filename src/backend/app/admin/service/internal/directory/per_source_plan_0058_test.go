// 原件完成验签后必须在同一授权范围内选组，跨批重传不得换人或换模板。
package directory

import (
	"encoding/hex"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
	"time"
)

// intake58 模拟已核准的接收门店，业务行授权仍由真实资料矩阵决定。
func intake58(t *testing.T) (ImportIntake, []perfile.Row, ImportEvidence) {
	p, raw := preflightFixture(t)
	rows, e := p.Layout.Check(raw)
	if e != nil {
		t.Fatal(e)
	}
	plan := data.UploadPlan{Tenant: 1, Book: 8, Member: 4, Binding: 5, Actor: "经办", Edition: 6, Category: "IMPORT", Digest: hex.EncodeToString(p.Digest[:])}
	q := ImportIntake{Upload: plan, Scope: p.Scope, Lookup: perstore.Lookup{Tenant: 1, Book: 8, Store: "门店"}, Layout: p.Layout}
	// 两个独立登记对应同一接收账套，不允许按同名合并。
	x := hireIndex()
	x.Tenant, x.Receive = 1, 8
	grants := map[int]ImportPermit{}
	for i, f := range x.Facts {
		f.Book = 8
		x.Facts[i] = f
		x.History[f.Origin(1)] = perselect.PriorLine{}
		grants[i] = importPermit57()
	}
	return q, rows, ImportEvidence{Index: x, Permits: grants}
}

// TestPER0058Intake 错人、错模板、错误原件均拒绝，单行缺权只影响本组。
func TestPER0058Intake(t *testing.T) {
	ctx, db := dirEntFixture(t)
	q, rows, e := intake58(t)
	matrixRow13(db, 1, per.InitialFieldMatrix()).SetCompanyKey("公司").ExecX(ctx)
	p, err := q.basis(data.UploadTicket{ID: 2, Root: 1, First: time.Unix(1800000000, 0)}, perstore.ImportTemplateRef{ID: 6, Revision: "签认", Company: "公司"})
	if err != nil {
		t.Fatal(err)
	}
	// 只撤第二人的工资资料权限，另一登记仍可单独受理。
	delete(e.Permits[3].Grants[0].Fields, "salary")
	plan, err := p.reviewRows(ctx, db, rows, e)
	if err != nil || len(plan.Groups) != 2 || len(rows[1].Issues) == 0 {
		t.Fatal("未核逐行权限", err)
	}
	got, err := plan.Select(p.First, ImportSelection{Snapshot: plan.Snapshot, Keys: []string{e.Index.Facts[2].Origin(1)}}, allowImports)
	if err != nil || len(got) != 1 || got[0].Unit.Lines[0].Row != 2 {
		t.Fatal("未按登记号选择", err)
	}
	checkPreflightReport(t, plan.Report())
}

// TestPER0058IntakeScope 上传人的锁内身份、接收账套及模板编号不可由选组请求改写。
func TestPER0058IntakeScope(t *testing.T) {
	q, _, e := intake58(t)
	if !q.owns(e) {
		t.Fatal("拒绝同一经办")
	}
	other := e.Permits[3]
	other.Request.Actor = "另一人"
	e.Permits[3] = other
	if q.owns(e) {
		t.Fatal("跨人借权")
	}
}

// TestPER0058IntakeTemplate 变更模板、选账或上传摘要必须回到核验。
func TestPER0058IntakeTemplate(t *testing.T) {
	q, _, _ := intake58(t)
	ref := perstore.ImportTemplateRef{ID: 6, Revision: "签认", Company: "公司"}
	ticket := data.UploadTicket{ID: 1, Root: 1, First: time.Now()}

	bad := []ImportIntake{q, q, q}
	bad[0].Upload.Edition++
	bad[1].Lookup.Book++
	bad[2].Upload.Digest = "其他"
	for _, v := range bad {
		if _, err := v.basis(ticket, ref); err == nil {
			t.Fatal("串原件")
		}
	}
}
