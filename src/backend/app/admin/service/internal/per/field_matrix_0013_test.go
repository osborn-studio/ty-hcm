// 资料权限的硬上限和初始值复用现行职责，不扩大办理动作。
package per

import "testing"

// TestPER0013CellSemantics 改含看：可改必可看。关看同步关改：隐藏的格子不能借修改动作放行，只读也不能改。
func TestPER0013CellSemantics(t *testing.T) {
	base := InitialFieldMatrix()
	// 逐列逐格核对初始值的读写关系。
	for _, column := range []string{"handle", "approvalView", "storeView", "arrivalView", "selfView"} {
		for key, right := range base[column] {
			read, edit := base.Allows(column, key, false), base.Allows(column, key, true)
			if edit && !read || right == "none" && (read || edit) || right == "read" && edit {
				t.Fatalf("%s.%s=%s 读 %v 改 %v", column, key, right, read, edit)
			}
		}
		// 任一格改为隐藏后，同格的查看和修改一并关闭，不因职责不同而保留修改。
		closed := InitialFieldMatrix()
		closed[column]["phone"] = "none"
		if closed.Allows(column, "phone", false) || closed.Allows(column, "phone", true) {
			t.Fatalf("%s 关看后仍可看或可改", column)
		}
	}
}

// TestPER0013MatrixBounds 核准初始列、可选查看及不能授予的修改。
func TestPER0013MatrixBounds(t *testing.T) {
	base := InitialFieldMatrix()
	if !base.Valid() || !base.Allows("selfConfirm", "confirmation", true) || base.Allows("storeView", "exitReason", false) {
		t.Fatal("初始矩阵错误")
	}
	// 店长可另外开看工资、证件和离职原因，但不能凭查看权代改。
	for _, field := range []string{"salary", "identity.number", "bank.photo", "exitReason"} {
		base["storeView"][field] = "read"
		if !base.Valid() || !base.Allows("storeView", field, false) || base.Allows("storeView", field, true) {
			t.Fatal(field)
		}
	}
	checkInvalid13(t)
}

// checkInvalid13 经办查验、审批和本人必需资料不能删除，越界设置拒整份。
func checkInvalid13(t *testing.T) {
	t.Helper()
	for _, cell := range [][3]string{
		{"handle", "salary", "none"}, {"handle", "identity.photo", "none"}, {"handle", "bank.number", "none"},
		{"approvalView", "salary", "none"}, {"approvalView", "identity.photo", "none"}, {"arrivalView", "position", "none"},
		{"selfView", "confirmation", "read"}, {"selfView", "phone", "none"}, {"selfView", "payGroup", "read"},
		{"selfView", "opinion", "read"}, {"storeView", "name", "write"}, {"approvalView", "name", "write"},
		{"handle", "balance", "write"}, {"handle", "arrivalDate", "write"}, {"arrivalView", "absenceReason", "writeOther"},
	} {
		m := InitialFieldMatrix()
		m[cell[0]][cell[1]] = cell[2]
		// 本人不能获授内部字段，任何人都不能修改余额。
		if m.Valid() {
			t.Fatal("不合法的设置通过", cell)
		}
	}
}
