// 按可见口径先裁剪再排序、统计和分页。
package per

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// TestPERRosterPage 隐藏行不得影响去重、空白审批行仅参与行数。
func TestPERRosterPage(t *testing.T) {
	rows := []RosterItem{{"b", "1", "p", "e2", "s2", "1"}, {"x", "2", "other", "no", "hidden", "0"}, {"a", "1", "p", "e1", "s1", "1"}, {"c", "1", "", "", "", "2"}}
	old := slices.Clone(rows)
	q := RosterQuery{Stores: map[string]bool{"1": true}, Size: 2}
	out, err := q.Select(rows)
	if err != nil || out.Total != 3 || out.People != 1 || out.Employments != 2 || out.Segments != 2 || !slices.Equal(out.Keys, []string{"a", "b"}) {
		t.Fatal("分页裁剪或统计错误", err)
	}
	// 降序不能翻转同值行的稳定键。
	q.Desc = true
	desc, err := q.Select(rows)
	if err != nil || !slices.Equal(desc.Keys, []string{"c", "a"}) || !slices.Equal(old, rows) {
		t.Fatal("降序同值不稳定或改写了原始输入")
	}
}

// TestPERRosterLimits 默认二十条，最大一百条，页码乘法不可溢出。
func TestPERRosterLimits(t *testing.T) {
	q := RosterQuery{Stores: map[string]bool{"a": true}}
	var rows []RosterItem
	for n := 0; n < 121; n++ {
		rows = append(rows, RosterItem{Key: fmt.Sprint(n), Store: "a"})
	}
	// 满页和页码上限独立验证。
	page, err := q.Select(rows)
	if err != nil || len(page.Keys) != 20 || page.Total != 121 {
		t.Fatal("默认页错误")
	}
	for _, v := range []int{-1, 101} {
		q.Size = v
		if _, err = q.Select(rows); err == nil {
			t.Fatal("页大小边界")
		}
	}
	rosterOverflow(t, q, rows)
}

// rosterOverflow 极限页码不得回绕到首页。
func rosterOverflow(t *testing.T, q RosterQuery, rows []RosterItem) {
	t.Helper()
	q.Page, q.Size = math.MaxInt, 100
	page, err := q.Select(rows)
	if err != nil || len(page.Keys) != 0 || page.Total != 121 {
		t.Fatal("页码溢出")
	}
}

// TestPERRosterInvalid 重复标识、缺失事实维度、无权限不能作为有效统计。
func TestPERRosterInvalid(t *testing.T) {
	q := RosterQuery{Stores: map[string]bool{"a": true}}
	for _, rows := range [][]RosterItem{{{Store: "a"}}, {{Key: "1", Store: "a", Person: "p"}}, {{Key: "1", Store: "a"}, {Key: "1", Store: "a"}}} {
		if _, err := q.Select(rows); err == nil {
			t.Fatal("接受不完整行")
		}
	}
	q.Stores = nil
	if _, err := q.Select(nil); err == nil {
		t.Fatal("无授权显示空名单")
	}
}
