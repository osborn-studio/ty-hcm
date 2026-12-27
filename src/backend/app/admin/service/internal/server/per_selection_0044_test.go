// 新办只接收经办人可选的业务字段，停止以迁移来源号建立新单。
package server_test

import (
	"net/http"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"

	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0044SelectGrade 没有旧职级来源时仍能按 HR 选择的职级建单。
func TestPER0044SelectGrade(t *testing.T) {
	a := moveSetup44(t)
	a.allowPeriod(t, "", "")
	q := a.moveInput44(t, 0)
	// 切换前后均拒绝用旧版本号为新办单代填目标。
	q["kind"], q["targetKey"], q["targetVersion"] = "GRADE", "term-old", "1"
	a.reader.call(t, movePath44, q, 400)
	delete(q, "targetKey")
	delete(q, "targetVersion")
	q["target"] = object{"grade": "rank-3", "payor": "company"}
	a.reader.call(t, movePath44, q, 400)
	q["target"] = object{"grade": "rank-3"}
	a.reader.call(t, movePath44, q, 200)
	a.checkMove44(t)
}

// choice44 经办请求不包含任何算薪主体或外部批准号。
func choice44(target object) object {
	kind := "INTERNAL"
	if target["company"] != "co1" {
		kind = "CROSS_COMPANY"
	}
	dept := target["departmentId"]
	if dept == nil {
		dept = target["store"]
	}
	// 免占必须明示，未选原因时不发送空字符串。
	reason, free := target["exemptReason"].(string)
	v := object{"company": target["company"], "objectId": target["object"], "position": target["position"], "departmentId": dept,
		"relation": target["relation"], "payGroup": target["payGroup"], "occupy": !free, "transferType": kind}
	if reason != "" {
		v["exemptReason"] = reason
	}
	return v
}

// duty44 责任版和岗位分别核准，不写入预制的人员、申请或占位。
func (a *transferEnv) duty44(t *testing.T, target object) {
	t.Helper()
	company := target["company"].(string)
	spec := dutyBody44(company)
	s := &salary47{termEnv: a.termEnv}
	s.publication11(t, "APPROVAL", "DUTY", spec)
	spec["group"], spec["payor"], spec["currency"] = target["payGroup"], target["payor"], target["currency"]
	spec["companyKey"], spec["worksite"] = company, target["worksite"]
	// 同店样本已由调用方核准实际岗位。
	if target["store"] == "4002" {
		spec["orgScope"] = []int64{4002}
		if company == "co2" {
			receiving0033(t, a)
		} else {
			a.post44(t, company, 4002)
		}
	}
	if target["status"] != nil {
		spec["status"] = target["status"]
	}
	s.approvedPayroll47(t, "duty-config", spec, a.day)
}

// sealedReason44 确认本单新写原因确属于本人，并回查密文，不能以申请中的其他号替代。
func (a *arrivalTeam48) sealedReason44(t *testing.T) int64 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	person := db.HcmPerPerson.Query().OnlyX(ctx)
	r := db.HcmPerSecret.Query().Where(k.Item("EXEMPT_REASON"), k.PersonID(person.ID)).Order(ent.Desc(k.FieldID)).FirstX(ctx)
	if r.Cipher == nil || r.KeyVersion != a.reason.Version() {
		t.Fatal("免占原因没有按当前用途密封")
	}
	// 对比本次经办人的输入，禁止沿用原岗位免占依据。
	ref := per.SecretRef{Tenant: 1, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	raw, err := a.reason.Open(ref, *r.Cipher)
	ensure(t, err)
	defer clear(raw)
	if string(raw) != "合成劳务免占依据" {
		t.Fatal("错误沿用旧原因")
	}
	return r.ID
}

// moveAfterCut44 使用 0018 重启后的服务与登录身份，仅为本次测试套用同一企业的合成密封设施。
func moveAfterCut44(t *testing.T, accounts ...*fixture) *data.PersonnelKeys {
	t.Helper()
	keys := moveVault47(t)
	for _, f := range accounts {
		next := f.http
		f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(perstore.WithEnterpriseVault(r.Context(), keys)))
		})
	}
	return keys
}
