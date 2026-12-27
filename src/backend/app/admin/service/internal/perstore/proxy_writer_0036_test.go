// 发单和接手的代录引用都以当前经办绑定为准。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0036ProxyWriter 第 4 批开单带绑定类型，第 2 批接手直接保留绑定主键。
func TestPER0036ProxyWriter(t *testing.T) {
	d := &ent.HcmPerDocket{Kind: "ENTRY", FillMode: "PROXY", OwnerBindingID: 12, Form: []byte("{}")}
	for _, ref := range []string{"binding:12", "12", "binding:13", "012", "registration:12:user:12", "12 ", "binding:12:13", ""} {
		d.WriterRef = &ref
		if proxyDocket(d) != (ref == "binding:12" || ref == "12") {
			t.Fatalf("经办人引用 %q 核对错误", ref)
		}
	}
	// 零号不能作为有效的经办人身份。
	zero := "0"
	d.WriterRef, d.OwnerBindingID = &zero, 0
	if proxyDocket(d) {
		t.Fatal("缺经办绑定仍可代录")
	}
}
