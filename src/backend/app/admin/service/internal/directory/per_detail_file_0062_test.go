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

// TestPER0062BothSides 同一原单两件独立授权的身份证照片都可逐件核看。
func TestPER0062BothSides(t *testing.T) {
	q, b, front := photo62()
	back := b.Copies[len(b.Copies)-1]
	back.File = per.Original{ID: 31, Edition: 3, Secret: 78, UID: "back-uid", Scope: front.Scope, Category: "ID_BACK"}
	back.Value = "背面引用"
	b.Copies = append(b.Copies, back)
	v, err := q.Read(readDetail(b))
	if err != nil {
		t.Fatal("双面原单无法打开", err)
	}
	// 核对每一件独立的版号与用途。
	route := per.ViewRoute{Tenant: 1, Book: 2, User: 7, Binding: 9, Case: q.Target.Source.Case, Revision: q.Target.Source.Revision, Purpose: "DETAIL"}
	for _, file := range []per.Original{front, back.File} {
		req := per.ViewRequest{Route: route, Asset: file.ID, Edition: file.Edition}
		if got, e := v.OriginalFile(req); e != nil || got != file {
			t.Fatal("漏件或串版", e)
		}
		rejectFiles62(t, v, req)
	}
	checkPhotoPair62(t, q, b, v)
}

// checkPhotoPair62 鉴别同类重件和审计失效，不能借已获权的正面附带背面。
func checkPhotoPair62(t *testing.T, q DetailRequest, b DetailBasis, v DetailView) {
	t.Helper()
	last := &b.Copies[len(b.Copies)-1]
	if len(v.files) != 2 || v.Private["identity.photo"].Value != "受控引用\n背面引用" {
		t.Fatal("未呈现证件")
	}
	last.File.Category = "ID_FRONT"
	if _, err := q.Read(readDetail(b)); err == nil {
		t.Fatal("重复正面")
	}
	// 背面未审计时仍仅可查看正面。
	last.File.Category, last.Audited = "ID_BACK", false
	one, err := q.Read(readDetail(b))
	if err != nil || len(one.files) != 1 || one.files[last.File.ID].ID != 0 {
		t.Fatal("背面未单独授权", err)
	}
}

// TestPER0062CurrentSides 当前同一工作、同一生效期的两面照片可见，但不授予原单下载。
func TestPER0062CurrentSides(t *testing.T) {
	q, b := detailFixture()
	a, z := b.Copies[0], b.Copies[0]
	a.Key, a.Value = "identity.photo", "正面"
	z.Key, z.Value = "identity.photo", "背面"
	a.File = per.Original{ID: 33, Edition: 1, Secret: 80, UID: "front", Scope: "id", Category: "ID_FRONT"}
	z.File = per.Original{ID: 34, Edition: 2, Secret: 81, UID: "back", Scope: "id", Category: "ID_BACK"}
	b.Copies = append(b.Copies, a, z)
	v, err := q.Read(readDetail(b))
	if err != nil || v.Private[a.Key].Value != "正面\n背面" || len(v.files) != 0 {
		t.Fatal("当前双面证件显示或原单范围错误", err)
	}
	// 两份都覆盖今天，但生效期不同，不能拼成一套当前证件。
	b.Copies[2].From = "2026-11-01"
	if _, err = q.Read(readDetail(b)); err == nil {
		t.Fatal("不同生效期混用")
	}
}
