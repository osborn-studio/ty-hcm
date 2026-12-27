// P80 真实任命不会使负责人的管理权变成敏感资料导出资格。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"testing"
)

// refusedSteward64 确认负责人已能读取设置，再逐列请求受限资料。
func refusedSteward64(t *testing.T, srv *httptest.Server, who *fixture) {
	t.Helper()
	who.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 200)
	for _, key := range []string{"document", "bankCard", "salary", "photo"} {
		q := object{"day": "2026-12-01", "snapshot": "steward-scope"}
		out := exportPost(srv, who.token, exportCreatePath, rosterExportBody(q, []string{"staffNo", key}))
		if out.code != 400 && out.code != 403 {
			t.Fatal("负责人取得受限列", key, out.code)
		}
	}

}

// TestPER0064StewardColumns 经办、审批人分别担任负责人，逐列请求均不得生成批次。
func TestPER0064StewardColumns(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := l.db.Client
	before := db.HcmPerBatch.Query().CountX(ctx)
	srv := httptest.NewServer(l.reader.http)
	defer srv.Close()
	// 同一次实际授权变更后，重读当前字段设置，再提交禁止列。
	for _, who := range []*fixture{l.reader, l.checker} {
		refusedSteward64(t, srv, who)
	}
	if db.HcmPerBatch.Query().CountX(ctx) != before {
		t.Fatal("禁止列生成批次")
	}
}

// TestPER0064AllowedSteward 实际授予查阅、导出和本公司负责人，再以同一有效快照作正反对照。
func TestPER0064AllowedSteward(t *testing.T) {
	a, spec := rosterExportSession(t)
	stewardPool13(t, a)
	a.reader.call(t, fieldsPath13+"read", object{"companyKey": "co1"}, 200)
	q := rosterExportQuery(t, a, spec)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 固定请求前批次数，检查每一项被拒后均无签发。
	count := a.db.Client.HcmPerBatch.Query().CountX(ctx)
	for _, key := range []string{"document", "bankCard", "salary", "photo"} {
		out := exportPost(srv, a.reader.token, exportCreatePath, rosterExportBody(q, []string{"staffNo", key}))
		if out.code != 400 && out.code != 403 {
			t.Fatal("有生成权的负责人取得受限列", key, out.code)
		}
	}
	// 同一账号、同一范围可导出允许的列。
	if a.db.Client.HcmPerBatch.Query().CountX(ctx) != count {
		t.Fatal("禁止列已受理")
	}
	rosterExportCreate(t, srv, a.reader.token, q)
}
