// 以实际 XLSX 贯通新版预检、前件、整组选取及恢复，模拟受信的批量核对接点。
package directory

import (
	"crypto/sha256"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// importFixture 企业名下两人三行，其中一人跨账套。
type importFixture struct {
	first ImportPreflight // 真实文件依据
	raw   []byte          // 未写盘的合成测试内容
	index ImportIndex     // 服务端已核实依据
}

// newImportFixture 仅第一人跨公司，两个主体姓名相同。
func newImportFixture(t *testing.T) *importFixture {
	t.Helper()
	book := openingTemplate(t)
	var err error
	// 接收账套 7 没有任何工作。
	f := &importFixture{index: ImportIndex{Tenant: 1, Receive: 7, Reviews: map[int]ImportReview{}, Facts: map[int]perfile.ImportIdentity{}, History: map[string]perselect.PriorLine{}}}
	for i, company := range []string{"甲公司", "乙公司", "丙公司"} {
		book[0].Rows = append(book[0].Rows, f.addOpening(i, company))
	}
	f.raw, err = perfile.Workbook(book)
	if err != nil {
		t.Fatal(err)
	}
	f.first = ImportPreflight{Layout: perfile.OpeningLayout, First: time.Unix(1800000000, 0), Digest: sha256.Sum256(f.raw), Revision: "核准", Scope: "范围"}
	return f
}

// openingTemplate 从实际模板读取本版的列。
func openingTemplate(t *testing.T) []perfile.Sheet {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	if err != nil {
		t.Fatal(err)
	}
	book, err := perfile.ReadWorkbook(raw)
	if err != nil {
		t.Fatal(err)
	}
	return book
}

// addOpening 造一行受控资料及完整查询的无前件结论。
func (f *importFixture) addOpening(i int, company string) []string {
	id, person := "000007", "甲"
	if i == 2 {
		id, person = "000008", "乙"
	}
	v := perfile.ImportIdentity{Subject: person, Book: int64(4 - i), StaffNo: "0008", Company: company}
	f.index.Facts[i+2] = v
	f.index.Reviews[i+2] = ImportReview{Checked: true}
	f.index.History[v.Origin(f.index.Tenant)] = perselect.PriorLine{}
	return []string{"合成乙", "+00 0012-3456", "其他", id, v.StaffNo, company, "营运", "乙店", "技工", "劳务", "月薪", "999999999.99", "合成银行", "0000 0000 0001", "2026-01-02", "正式", "2026-02-01", "", "否", "项目劳务"}
}

// plan 每次只允许整批查一次，受理前验证服务器预检快照。
func (f *importFixture) plan(t *testing.T) ImportPlan {
	t.Helper()
	calls := 0
	plan, err := f.first.Plan(f.raw, f.first.First, func(rows []perfile.Row) (ImportIndex, error) {
		calls++
		if len(rows) != 3 {
			t.Fatal("未查齐原文件")
		}
		return f.index, nil
	})
	// 前两个公司为同一人。
	if err != nil || calls != 1 || len(plan.Groups) != 2 {
		t.Fatal("预检", err)
	}
	return plan
}

// allowImports 用于模拟 0012 和前件已全部重新核准。
func allowImports(ImportPreflight, []perstore.ImportGroup) (map[int]bool, error) {
	return map[int]bool{2: true, 3: true, 4: true}, nil
}

// TestPER0058Choose 默认全收有一行失败即拒，明选另一合格组允许。
func TestPER0058Choose(t *testing.T) {
	f := newImportFixture(t)
	f.index.Reviews[3] = ImportReview{}
	plan := f.plan(t)
	req := ImportSelection{Snapshot: plan.Snapshot}
	if _, err := plan.Select(f.first.First, req, allowImports); err == nil {
		t.Fatal("默认跳过错误行")
	}
	// 仅选择明确合格的人组。
	for _, v := range plan.Groups {
		if v.State == "ELIGIBLE" {
			req.Keys = append(req.Keys, v.Key)
		}
	}
	got, err := plan.Select(f.first.First, req, allowImports)
	if err != nil || len(got) != 1 || got[0].State != "SELECTED" || got[0].Unit.Book != 2 || len(got[0].Unit.Lines) != 1 {
		t.Fatal("独立办理", err)
	}
}

// TestPER0058Revoked 一行失权整组不安排，另一人不受影响。
func TestPER0058Revoked(t *testing.T) {
	f := newImportFixture(t)
	plan := f.plan(t)
	req := ImportSelection{Snapshot: plan.Snapshot}
	calls := 0
	actual, err := plan.Select(f.first.First, req, func(_ ImportPreflight, groups []perstore.ImportGroup) (map[int]bool, error) {
		calls++
		if len(groups) != 2 {
			t.Fatal("漏查人组")
		}
		// 撤回第一人第二份工作的权限。
		return map[int]bool{2: true, 3: false, 4: true}, nil
	})
	if err != nil || calls != 1 || len(actual) != 2 {
		t.Fatal("确认", err)
	}
	checkSelected(t, actual)
}

// checkSelected 失权整组不能传递任何一行给实际受理。
func checkSelected(t *testing.T, actual []ImportChoice) {
	t.Helper()
	failed, selected := 0, 0
	for _, v := range actual {
		if v.State == "FAILED" && len(v.Unit.Lines) == 0 {
			failed++
		}
		if v.State == "SELECTED" && v.Unit.Book == 2 {
			selected++
		}
	}
	// 两组分别出结论。
	if failed != 1 || selected != 1 {
		t.Fatal("组间未隔离")
	}
}

// TestPER0058Snapshot 旧模板、依据变化和绝对到期一律拒绝确认。
func TestPER0058Snapshot(t *testing.T) {
	f := newImportFixture(t)
	p := f.plan(t)
	req := ImportSelection{Snapshot: p.Snapshot}
	at := f.first.First
	if _, err := p.Select(at, req, nil); err == nil {
		t.Fatal("跳过复核")
	}
	if _, err := p.Select(at.Add(24*time.Hour), req, allowImports); err == nil {
		t.Fatal("过期仍收")
	}
	checkPriorSnapshot(t, f, p)
}

// checkPriorSnapshot 重新载入最新规则后不得沿用原选择。
func checkPriorSnapshot(t *testing.T, f *importFixture, p ImportPlan) {
	t.Helper()
	req := ImportSelection{Snapshot: p.Snapshot}
	at := f.first.First
	f.first.Revision = "新版"
	q := f.plan(t)
	if _, err := q.Select(at, req, allowImports); err == nil {
		t.Fatal("规则变更")
	}
	p.Basis.Layout = "旧模板"
	if _, err := p.Select(at, req, allowImports); err == nil {
		t.Fatal("模板变更")
	}
}

// TestPER0058Anchor 无业务行的接收账套不能强挂组，优先实际接收账套再选最小业务账套。
func TestPER0058Anchor(t *testing.T) {
	f := newImportFixture(t)
	for _, book := range []int64{7, 4} {
		f.index.Receive = book
		p := f.plan(t)
		got, err := p.Select(f.first.First, ImportSelection{Snapshot: p.Snapshot}, allowImports)
		if err != nil || len(got) != 2 {
			t.Fatal(err)
		}
		// 两人三行都必须保留。
		for _, v := range got {
			if len(v.Unit.Lines) == 2 && v.Unit.Book != map[int64]int64{7: 3, 4: 4}[book] {
				t.Fatal("指向虚构账套")
			}
			if len(v.Unit.Lines) == 1 && v.Unit.Book != 2 {
				t.Fatal("不同人挂同账")
			}
		}
	}
}
