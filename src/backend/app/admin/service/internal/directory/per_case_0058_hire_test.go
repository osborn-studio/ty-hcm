// 用真实新人模板从预检走到整组选择，只替换登记、账号与权限等外部核实结果。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
)

// hireIndex 两条登记同名同安排。经核实为不同人后只能各自成组。
func hireIndex() ImportIndex {
	x := ImportIndex{Tenant: 5, Receive: 7, Facts: map[int]perfile.ImportIdentity{}, Reviews: map[int]ImportReview{}, History: map[string]perselect.PriorLine{}}
	for i, key := range []string{"0001", "0002"} {
		v := perfile.ImportIdentity{Subject: "核实" + key, Company: "公司", RegKey: key, Book: int64(8 + i)}
		x.Facts[i+2] = v
		x.Reviews[i+2] = ImportReview{Checked: true, Shortage: true, NeedSupervisor: true}
		x.History[v.Origin(x.Tenant)] = perselect.PriorLine{}
	}
	return x
}

// hirePlan 复用 0057 新人原件，每次从工作簿重新解析，整批读取核实结果。
func hirePlan(t *testing.T, index ImportIndex) ImportPlan {
	t.Helper()
	p, raw := preflightFixture(t)
	calls := 0
	got, e := p.Plan(raw, p.First, func(rows []perfile.Row) (ImportIndex, error) {
		calls++
		if len(rows) != 2 || rows[0].Values["入职登记号"] != "0001" || rows[1].Values["入职登记号"] != "0002" {
			t.Fatal("登记号未按原文解析")
		}
		return index, nil
	})
	// 整批一次核权后，独立登记各产生一个稳定组。
	if e != nil || calls != 1 || got.Snapshot == "" || len(got.Groups) != 2 || got.Groups[0].Key == got.Groups[1].Key {
		t.Fatal("未分开已核新人", e)
	}
	return got
}

// TestPER0058HirePlan 提醒不阻断，新人逐人绑定实际业务账套和原登记。
func TestPER0058HirePlan(t *testing.T) {
	x := hireIndex()
	p := hirePlan(t, x)
	got, err := p.Select(p.Basis.First, ImportSelection{Snapshot: p.Snapshot}, allowImports)
	if err != nil || len(got) != 2 {
		t.Fatal("新人整批选择", err)
	}
	checkHireUnits(t, x, got)
}

// checkHireUnits 逐份检查登记号、原文件行和归属账套。
func checkHireUnits(t *testing.T, x ImportIndex, got []ImportChoice) {
	t.Helper()
	seen := map[int]bool{}
	for _, g := range got {
		u := g.Unit
		if g.State != "SELECTED" || !u.Hire || len(u.Lines) != 1 || u.Book == x.Receive {
			t.Fatal("采用了错误的受理单元")
		}
		// 接收账套无真实业务行，不得在此生成虚拟修订。
		row := u.Lines[0]
		v, ok := x.Facts[row.Row]
		if !ok || seen[row.Row] || row.Origin != v.Origin(x.Tenant) || row.Book != v.Book || row.Book != u.Book {
			t.Fatal("登记映射被替换")
		}
		seen[row.Row] = true
	}
}

// TestPER0058HireVerify 待核本人不进入办理，已受理登记在重传时回读原单。
func TestPER0058HireVerify(t *testing.T) {
	x := hireIndex()
	p := hirePlan(t, x)
	old := p.Groups[0]
	key := old.Unit.Lines[0].Origin
	h := perselect.LineHistory{Group: old.Key, Digest: old.Unit.Digest, Attempt: "原尝试", State: "ACCEPTED", Count: 1}
	x.History[key] = perselect.PriorLine{Record: h, ID: 12}
	other := p.Groups[1].Unit.Lines[0].Row
	x.Reviews[other] = ImportReview{Checked: true, VerifyPerson: true}
	// 同一工作簿新预检不得重复办理，也不能跳过核实。
	again := hirePlan(t, x)
	if again.Groups[0].State != "ACCEPTED" || again.Groups[0].Original != "原尝试" || again.Groups[0].Changed || again.Groups[1].State != "FAILED" {
		t.Fatal("重传或待核状态错误")
	}
	if got, e := again.Select(again.Basis.First, ImportSelection{Snapshot: again.Snapshot}, allowImports); e == nil || len(got) != 0 {
		t.Fatal("再次发单")
	}
}
