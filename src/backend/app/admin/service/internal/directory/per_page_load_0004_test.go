// 目录和回避图已批量读入，重复核对同一门店与同一人不应复制整批无关数据。
package directory

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestPERPage0004Reuse 只扩大无关目录与人员，核对结果和单次分配量均不得改变。
func TestPERPage0004Reuse(t *testing.T) {
	small := pageReadAllocs(t, 1)
	if large := pageReadAllocs(t, 1000); large > small {
		t.Fatalf("重复核对按无关数据量分配内存，每次 %.0f 增至 %.0f 次", small, large)
	}
}

// pageReadAllocs 首轮装配不计入后续查询，回避结果仍按原单独立生成。
func pageReadAllocs(t *testing.T, n int) float64 {
	x := &workSession{}
	leaf := scopecatalog.Object{ID: "a", Kind: "STORE", Key: "4001"}
	x.team.Catalog.Items = []scopecatalog.Item{{ID: "entry", Resource: "personnel", Action: "entry", Objects: []scopecatalog.Object{leaf}}}
	h := poolParties{parties: map[int64][]string{1: {"maker"}}, edges: map[string][]string{}}
	h.link("maker", "prior")
	// 其他项目和无关身份不应影响该经办。
	for i := range n {
		id := fmt.Sprint(i)
		x.team.Catalog.Items = append(x.team.Catalog.Items, scopecatalog.Item{ID: id, Resource: "personnel", Action: id})
		h.link(id, "other")
	}
	return testing.AllocsPerRun(10, func() {
		if x.entryStore("a") != "4001" || !h.exclusions(&ent.HcmPerDocket{RootCaseID: 1}, nil)["prior"] {
			t.Fatal("门店或曾用身份没有还原")
		}
	})
}
