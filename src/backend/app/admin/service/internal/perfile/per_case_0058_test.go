// 合成跨公司资料只通过已核身份合组，不读取原文比对姓名。
package perfile

import "testing"

// hireLine 号码不同，其余输入完全一致。
func hireLine(line int, reg string) (Row, ImportIdentity) {
	return Row{Tab: string(HireLayout), Line: line, Values: map[string]string{"入职登记号": reg, "公司": "甲", "姓名": "合成甲"}}, ImportIdentity{RegKey: reg, Company: "甲", Subject: "已核" + reg, Book: 2}
}

// TestPER0058Registration 不同登记号同名同安排不合并，跨企业隔离。
func TestPER0058Registration(t *testing.T) {
	a, x := hireLine(2, "0001")
	b, y := hireLine(3, "0002")
	facts := map[int]ImportIdentity{2: x, 3: y}
	groups, err := HireLayout.Bind(1, []Row{a, b}, facts)
	if err != nil || len(groups) != 2 || groups[0].Key == groups[1].Key {
		t.Fatal("姓名合并", err)
	}
	// 另一企业不能用同一登记领取原单。
	other, err := HireLayout.Bind(2, []Row{a, b}, facts)
	if err != nil || other[0].Key == groups[0].Key || x.Origin(1) == x.Origin(2) {
		t.Fatal("串企业", err)
	}
	x.RegKey = "0003"
	facts[2] = x
	if _, err = HireLayout.Bind(1, []Row{a, b}, facts); err == nil {
		t.Fatal("错行冒领登记")
	}
}

// openingLine 工号可以在不同公司重复，分组取同一已核人员。
func openingLine(line int, company string, book int64) (Row, ImportIdentity) {
	return Row{Tab: string(OpeningLayout), Line: line, Values: map[string]string{"公司": company, "原工号": "0007", "姓名": "合成甲"}}, ImportIdentity{StaffNo: "0007", Company: company, Subject: "同一人员", Book: book}
}

// TestPER0058Opening 跨公司同人一组，位置变化不影响原组及业务摘要。
func TestPER0058Opening(t *testing.T) {
	a, x := openingLine(2, "甲", 4)
	b, y := openingLine(3, "乙", 3)
	groups, err := OpeningLayout.Bind(1, []Row{a, b}, map[int]ImportIdentity{2: x, 3: y})
	if err != nil || len(groups) != 1 || len(groups[0].Rows) != 2 || x.Origin(1) == y.Origin(1) {
		t.Fatal("跨公司成组", err)
	}
	// 文件换序，结论按新物理行回绑。
	a.Line, b.Line = 3, 2
	other, err := OpeningLayout.Bind(1, []Row{b, a}, map[int]ImportIdentity{3: x, 2: y})
	if err != nil || len(other) != 1 || other[0].Key != groups[0].Key || other[0].Digest != groups[0].Digest {
		t.Fatal("换序", err)
	}
	y.Book = 6
	changed, err := OpeningLayout.Bind(1, []Row{b, a}, map[int]ImportIdentity{3: x, 2: y})
	if err != nil || changed[0].Digest == groups[0].Digest {
		t.Fatal("换账未触发核查", err)
	}
}

// TestPER0058Boundaries 未核实不能另造人，旧模板不得混入，重复物理行拒绝。
func TestPER0058Boundaries(t *testing.T) {
	a, x := openingLine(2, "甲", 4)
	f := map[int]ImportIdentity{2: x}
	for _, rows := range [][]Row{nil, {a, a}, {{Tab: "旧模板", Line: 2, Values: a.Values}}} {
		if _, err := OpeningLayout.Bind(1, rows, f); err == nil {
			t.Fatal("非法原批")
		}
	}
	x.Subject = ""
	f[2] = x
	if _, err := OpeningLayout.Bind(1, []Row{a}, f); err == nil {
		t.Fatal("身份未核")
	}
}
