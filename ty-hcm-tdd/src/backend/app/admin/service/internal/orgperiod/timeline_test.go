// 逐业务日核对同一批稳定组织编号的历史视图。
package orgperiod

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// unit 创建本组测试公用的期初组织版本。
func unit(id, parent uint32, kind, brand string) Node {
	return Node{
		ID: id, ParentID: parent, Kind: kind, Brand: brand,
		Code: fmt.Sprintf("%04d", id), Name: fmt.Sprintf("组织%d", id),
		From: "2028-01-01", Status: "ON",
	}
}

// group 构造两家品牌公司及各十店，同名门店依靠组织编号区分。
func group() []Node {
	rows := []Node{unit(1, 0, "GROUP", ""), unit(2, 1, "BRAND", "A"), unit(3, 1, "BRAND", "B")}
	// 同名门店分属不同上级，保留门店原始编码。
	for i := uint32(0); i < 10; i++ {
		a, b := unit(10+i, 2, "STORE", "A"), unit(20+i, 3, "STORE", "B")
		a.Name, b.Name = fmt.Sprintf("门店%d", i), fmt.Sprintf("门店%d", i)
		rows = append(rows, a, b)
	}
	return rows
}

// expect 核对对外稳定错误分类。
func expect(t *testing.T, got, want error) {
	t.Helper()
	// 对外结果允许保留底层错误链。
	if !errors.Is(got, want) {
		t.Fatalf("实际 %v，期待 %v", got, want)
	}
}

// TestGroup 两品牌各十店及总部、品牌、门店下的部门与档口允许同处一棵树。
func TestGroup(t *testing.T) {
	rows := append(group(), unit(30, 1, "DEPARTMENT", ""), unit(31, 2, "DEPARTMENT", ""),
		unit(32, 10, "DEPARTMENT", ""), unit(33, 32, "STALL", ""), unit(34, 20, "STALL", ""))
	slices.Reverse(rows)
	expect(t, Validate(rows, 1), nil)
	view, err := At(rows, 1, "2028-02-29")
	expect(t, err, nil)
	// 同名不同店均可核对，原始编码不丢前导零。
	if len(view) != 28 || view[10].Name != view[20].Name || view[10].Code != "0010" {
		t.Fatalf("跨品牌门店丢失 %+v", view)
	}
	path, err := Path(view, 33)
	expect(t, err, nil)
	// 门店部门下档口沿直属上级回到集团。
	if !slices.Equal(path, []uint32{1, 2, 10, 32, 33}) {
		t.Fatalf("门店档口路径错误 %v", path)
	}
}

// TestSingle 直营门店可直接挂到单体公司。
func TestSingle(t *testing.T) {
	rows := []Node{unit(1, 0, "SINGLE", ""), unit(2, 1, "STORE", ""), unit(3, 1, "DEPARTMENT", "")}
	expect(t, Validate(rows, 1), nil)
	view, err := At(rows, 1, "2028-01-01")
	expect(t, err, nil)
	path, err := Path(view, 2)
	expect(t, err, nil)
	// 单体与直营店间不产生品牌节点。
	if !slices.Equal(path, []uint32{1, 2}) {
		t.Fatalf("单体公司被补入层级 %v", path)
	}
}

// TestDatedMove 预约改隶切换父节点时同时改变经营品牌，子部门路径按原日回读。
func TestDatedMove(t *testing.T) {
	rows := append(group(), unit(30, 10, "DEPARTMENT", ""))
	before := &rows[3]
	before.Until = "2028-03-01"
	after := unit(10, 3, "STORE", "B")
	after.From, after.Version, after.LeaderID = before.Until, 2, 70
	rows = append(rows, after)
	expect(t, Validate(rows, 1), nil)
	// 旧、新版本交界恰逢闰年，截止日不再属于前一段。
	for date, brand := range map[string]uint32{"2028-02-29": 2, "2028-03-01": 3} {
		view, err := At(rows, 1, date)
		expect(t, err, nil)
		path, err := Path(view, 30)
		expect(t, err, nil)
		// 与上级同时切换的负责人也须按版本查询。
		if !slices.Equal(path, []uint32{1, brand, 10, 30}) || (view[10].LeaderID == 70) != (brand == 3) {
			t.Fatalf("%s 父链或负责人错误 %v", date, path)
		}
	}
}
