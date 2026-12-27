// 详情中可点的原件来自原工作授权版，不把密文引用暴露给页面。
package directory

import (
	"bytes"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// photo62 当前工作和原单各取一份不同版本，页面只有原单授权。
func photo62() (DetailRequest, DetailBasis, per.Original) {
	q, b := detailFixture()
	src := b.Events[0].Source
	q.Target.Source = src
	old := originalCopies(&b, src)
	file := per.Original{ID: 30, Edition: 2, Secret: 77, UID: "opaque-uid", Scope: "scope-secret", Category: "ID_FRONT"}
	old.Key, old.Value, old.File = "identity.photo", "受控引用", file
	b.Copies = append(b.Copies, old)
	return q, b, file
}

// TestPER0062OriginalTicket 只允许实际原单的实际授权照片，不在响应透出内部密文定位。
func TestPER0062OriginalTicket(t *testing.T) {
	q, b, f := photo62()
	v, err := q.Read(readDetail(b))
	if err != nil {
		t.Fatal(err)
	}
	r := per.ViewRoute{Tenant: 1, Book: 2, User: 7, Binding: 9, Case: q.Target.Source.Case, Revision: q.Target.Source.Revision, Purpose: "DETAIL"}
	req := per.ViewRequest{Route: r, Asset: f.ID, Edition: f.Edition}
	if file, e := v.OriginalFile(req); e != nil || file != f {
		t.Fatal("原件定位错误", e)
	}
	// 页面拿到的只有展示引用，后续查阅仍须在服务端重找实际材料。
	raw, err := json.Marshal(v)
	if err != nil || bytes.Contains(raw, []byte(f.UID)) || bytes.Contains(raw, []byte(f.Scope)) {
		t.Fatal("泄露资料定位")
	}
	rejectFiles62(t, v, req)
}

// rejectFiles62 文件版、原单修订、查阅用途及受权来源都不能替换。
func rejectFiles62(t *testing.T, v DetailView, req per.ViewRequest) {
	t.Helper()
	for _, change := range []func(*per.ViewRequest){
		func(x *per.ViewRequest) { x.Edition++ }, func(x *per.ViewRequest) { x.Route.Revision++ },
		func(x *per.ViewRequest) { x.Route.Purpose = "PREVIEW" }, func(x *per.ViewRequest) { x.Asset++ },
	} {
		x := req
		change(&x)
		if _, e := v.OriginalFile(x); e == nil {
			t.Fatal("借用旧原件")
		}
	}
}

// TestPER0062OriginalScope 切公司、封闭用途、错类、现卡或未审计时不可提供旧件下载。
func TestPER0062OriginalScope(t *testing.T) {
	for _, change := range []func(*DetailCopy){
		func(x *DetailCopy) { x.Company++ }, func(x *DetailCopy) { x.Open = false },
		func(x *DetailCopy) { x.Key = "bank.photo" }, func(x *DetailCopy) { x.Current = true }, func(x *DetailCopy) { x.Audited = false },
	} {
		q, b, f := photo62()
		change(&b.Copies[len(b.Copies)-1])
		v, _ := q.Read(readDetail(b))
		r := per.ViewRoute{Tenant: 1, Book: 2, User: 7, Binding: 9, Case: q.Target.Source.Case, Revision: q.Target.Source.Revision, Purpose: "DETAIL"}
		if _, err := v.OriginalFile(per.ViewRequest{Route: r, Asset: f.ID, Edition: f.Edition}); err == nil {
			t.Fatal("越权")
		}
	}
}
