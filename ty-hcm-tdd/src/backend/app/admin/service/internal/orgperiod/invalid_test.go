// 输入格式、同日唯一树和归属约束分别返回明确错误。
package orgperiod

import (
	"strings"
	"testing"
)

// change 为指定用例产生独立节点，不改变其他用例的样本。
func change(n Node, mutate func(*Node)) Node {
	mutate(&n)
	return n
}

// TestInvalidNode 旧目录的 0 版本允许核准，业务日和名称仍按正式规则验证。
func TestInvalidNode(t *testing.T) {
	tests := map[string]func(*Node){
		"空编号":  func(n *Node) { n.ID = 0 },
		"负版本":  func(n *Node) { n.Version = -1 },
		"无名称":  func(n *Node) { n.Name = " " },
		"超长名称": func(n *Node) { n.Name = strings.Repeat("店", 121) },
		"超长编码": func(n *Node) { n.Code = strings.Repeat("零", 65) },
		"空编码":  func(n *Node) { n.Code = "" },
		// 组织状态和业务分类仅允许已经接通的枚举值。
		"状态":    func(n *Node) { n.Status = "PENDING" },
		"未知分类":  func(n *Node) { n.Kind = "NODE" },
		"缺少品牌键": func(n *Node) { n.Kind = "BRAND" },
		// 起止日期按公历严格校验。
		"空起始":   func(n *Node) { n.From = "" },
		"非法日期":  func(n *Node) { n.From = "2027-02-29" },
		"不规范格式": func(n *Node) { n.From = "2027-1-1" },
		"无效截止":  func(n *Node) { n.Until = "2028-05-45" },
		"空区间":   func(n *Node) { n.Until = n.From },
	}
	checkInvalid(t, tests)
}

// checkInvalid 查询与完整时间线都要拒绝格式错误。
func checkInvalid(t *testing.T, tests map[string]func(*Node)) {
	t.Helper()
	// 每次只修改一个字段，分别核对两种调用路径。
	for title, alter := range tests {
		t.Run(title, func(t *testing.T) {
			rows := []Node{unit(1, 0, "GROUP", ""), change(unit(2, 1, "STORE", ""), alter)}
			expect(t, Validate(rows, 1), ErrInvalid)
			_, err := At(rows, 1, "2028-02-01")
			expect(t, err, ErrInvalid)
		})
	}
}

// TestInvalidScope 根编号、观察日及缺失组织的业务错误不能混淆。
func TestInvalidScope(t *testing.T) {
	rows := group()
	expect(t, Validate(rows, 0), ErrInvalid)
	expect(t, Validate(nil, 1), ErrInvalid)
	_, err := At(rows, 0, "2028-01-01")
	expect(t, err, ErrInvalid)
	_, err = At(rows, 1, "2028-02-30")
	expect(t, err, ErrInvalid)
	_, err = At(rows, 1, "2027-12-31")
	expect(t, err, ErrNotFound)
	// 路径输入按相同错误模型处理。
	_, err = Path(nil, 0)
	expect(t, err, ErrInvalid)
	_, err = Path(nil, 8)
	expect(t, err, ErrNotFound)
}

// TestParentRules 不能跳过所属公司或向不同品牌、单体公司挂接品牌节点。
func TestParentRules(t *testing.T) {
	rows := append(group(), unit(30, 1, "COMPANY", ""), unit(31, 2, "COMPANY", "A"), unit(32, 1, "DEPARTMENT", ""))
	expect(t, Validate(append(rows, unit(33, 30, "STORE", ""), unit(34, 31, "STORE", "A")), 1), nil)
	cases := []Node{
		unit(33, 1, "COMPANY", "A"), unit(33, 2, "COMPANY", "B"), unit(33, 2, "COMPANY", ""),
		unit(33, 1, "STORE", "A"), unit(33, 2, "STORE", "B"), unit(33, 2, "STORE", ""),
		unit(33, 30, "STORE", "A"), unit(33, 31, "STORE", "B"), unit(33, 32, "STORE", ""),
		unit(33, 2, "BRAND", "C"), unit(33, 32, "STALL", ""), unit(33, 2, "STALL", ""), unit(33, 10, "STORE", "A"),
	}
	// 每条无效关系独立核验，不受其他非法样本影响。
	for _, bad := range cases {
		if err := Validate(append(rows, bad), 1); err != ErrConflict {
			t.Fatalf("错误挂接 %+v 得到 %v", bad, err)
		}
	}
	expect(t, Validate([]Node{unit(1, 0, "SINGLE", ""), unit(2, 1, "BRAND", "A")}, 1), ErrConflict)
}

// TestOneTree 同一分段只允许唯一根、唯一编码、同级唯一名称及完整路径。
func TestOneTree(t *testing.T) {
	rows := group()
	cases := []Node{unit(40, 0, "GROUP", ""), unit(40, 1, "SINGLE", ""), unit(40, 40, "DEPARTMENT", ""),
		unit(40, 89, "STORE", ""), unit(10, 2, "STORE", "A"),
		change(unit(40, 3, "STORE", "B"), func(n *Node) { n.Code = "0010" }),
		change(unit(40, 2, "STORE", "A"), func(n *Node) { n.Name = "门店0" }),
	}
	// 组织视图不能接受重叠编号、孤立节点或冲突名称。
	for _, bad := range cases {
		expect(t, Validate(append(rows, bad), 1), ErrConflict)
		_, err := At(append(rows, bad), 1, "2028-01-01")
		expect(t, err, ErrConflict)
	}
	expect(t, Validate(rows, 9), ErrConflict)
}

// TestBrokenPath 断链、错号或循环关系不能返回看似完整的历史路径。
func TestBrokenPath(t *testing.T) {
	a, b := unit(30, 31, "DEPARTMENT", ""), unit(31, 30, "DEPARTMENT", "")
	expect(t, Validate(append(group(), a, b), 1), ErrConflict)
	// Path 也必须抵御被调用方意外破坏的视图。
	for _, view := range []map[uint32]Node{{30: a, 31: b}, {30: a}, {30: b}} {
		_, err := Path(view, 30)
		expect(t, err, ErrConflict)
	}
}
