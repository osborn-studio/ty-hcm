// 模板须来自双人核准的当期版本，旧版和其他范围不能用于新批。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// signedTemplate57 用已生成的实际列去申请签认，保留真实规则的门店和时区。
func signedTemplate57(t *testing.T, a *approvalEnv) directory.PolicyCommand {
	t.Helper()
	draft := configDraft11(t, a)
	var spec object
	ensure(t, json.Unmarshal(draft.Draft.Spec, &spec))
	// 预发号码只用来构造测试工作表，不写入配置。
	raw, err := perfile.HireLayout.Template([]string{"0001"})
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(t, err)
	spec["columns"] = sheets[0].Rows[0]
	draft.Draft.Spec, err = json.Marshal(spec)
	ensure(t, err)
	return draft
}

// TestPER0057ApprovedTemplate 读实际核准版本，拒绝混用、待核、越店和过期。
func TestPER0057ApprovedTemplate(t *testing.T) {
	a, maker, checker := policyActors11(t)
	draft := signedTemplate57(t, a)
	draft.Draft.Until = "2028-03-01"
	q := perstore.Lookup{Tenant: a.book.TenantID, Book: a.book.ID, Day: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), Key: draft.Draft.Key, Store: "4001"}
	id := configTwice11(t, maker, draft)
	// 仅准备尚未核准。
	check := func(layout perfile.ImportLayout, ok bool) {
		t.Helper()
		rule, err := perstore.LoadImportTemplate(viewer.NewSystemViewerContext(t.Context()), a.db.Client, q, layout)
		if (err == nil) != ok || ok && (rule.ID != id || rule.Revision == "" || rule.Company != "co1") || !ok && rule.ID != 0 {
			t.Fatal("签认范围", ok, err)
		}
	}
	check(perfile.HireLayout, false)
	configTwice11(t, checker, policyDecision11(t, a, id, 0))
	check(perfile.HireLayout, true)
	check(perfile.OpeningLayout, false)
	// 同一份核准版仍须逐次限定门店和日期。
	q.Store = "4002"
	check(perfile.HireLayout, false)
	q.Store, q.Day = "4001", q.Day.AddDate(0, 0, 1)
	check(perfile.HireLayout, false)
}
