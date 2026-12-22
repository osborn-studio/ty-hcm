// 已授权人员先过滤再分页；受理键按动作和对象隔离。
package accounts

import "testing"

// TestPeoplePage 同名按稳定键排序，不能通过零页长获取全量人员。
func TestPeoplePage(t *testing.T) {
	ps := []Person{{PersonKey: "m3", Name: "丙"}, {PersonKey: "m2", Name: "甲"}, {PersonKey: "m1", Name: "甲"}}
	page, n, err := peoplePage(ps, PeopleFilter{Page: 2, PageSize: 1, Query: "甲"})
	if err != nil || n != 2 || len(page) != 1 || page[0].PersonKey != "m2" {
		t.Fatal("同名核准人员分页错误")
	}
	if _, _, err = peoplePage(ps, PeopleFilter{PageSize: 101}); err != ErrInvalid {
		t.Fatal("未拒绝超长页")
	}
	if _, _, err = peoplePage(ps, PeopleFilter{Query: "m1", Page: 1, PageSize: 20}); err != nil {
		t.Fatal("按稳定键检索失败")
	}
	page, n, err = peoplePage(make([]Person, 30), PeopleFilter{})
	if err != nil || n != 30 || len(page) != 20 {
		t.Fatal("未限制默认页长")
	}
}
