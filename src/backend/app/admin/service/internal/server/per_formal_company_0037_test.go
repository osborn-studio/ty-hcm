// 两家雇主在同一账套和门店分别配置岗位、编制、责任、工资、工号和审批。
package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
)

// formalCompany0037 核准岗位与发号次序按公司隔离，启用名单的原工号不消耗序列。
type formalCompany0037 struct {
	post     int64  // 当前岗位正式版本
	position string // 真实岗位代号
	prefix   string // 发布的工号前缀
	issued   int    // 已从本号段实发的数量
}

// secondCompany0037 第二家公司的独立双核，不复用第一家公司的岗位、容量和待遇。
func (x *formal0037) secondCompany0037(t *testing.T) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	seedMatrix12(t, x.approvalEnv, "co2")
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(ctx)
	pos := db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post2").SetName("合成店员乙").SetStatus("ON").SaveX(ctx)
	x.secondPolicy0037(t, "APPROVAL", "POST", object{"orgVersionId": org, "positionKey": "post2", "employerKey": "co2", "departmentId": 4001, "quotaKey": "quota2", "positionId": pos.ID, "locationKey": "S1", "rosterRevision": 1})
	post := db.HcmPerPostVersion.Query().Where(hcmperpostversion.CompanyKey("co2")).OnlyIDX(ctx)
	x.secondPolicy0037(t, "APPROVAL", "CAPACITY", object{"positionKey": "post2", "postId": post, "quotaKey": "quota2", "rosterRevision": 1, "limit": 4})
	// 工号、工资组和审批都以实际雇主独立发布。
	x.secondPolicy0037(t, "NUMBER", "STAFF", object{"seriesKey": "staff-no-co2", "prefix": "NT", "width": 5, "start": 1, "maxEvidence": "max-c"})
	x.secondPolicy0037(t, "APPROVAL", "DUTY", dutyBody44("co2"))
	x.secondPolicy0037(t, "APPROVAL", "PAYROLL", object{"group": "pay2", "payor": "co2", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	x.secondRoute0037(t)
	x.companies["co2"] = &formalCompany0037{post: post, position: "post2", prefix: "NT"}
}

// secondPolicy0037 通用配置目录共用，只改本公司业务归属及规则键。
func (x *formal0037) secondPolicy0037(t *testing.T, kind, subtype string, spec object) {
	t.Helper()
	d := x.publication11(t, kind, subtype, spec)
	spec["companyKey"] = "co2"
	body, err := json.Marshal(spec)
	ensure(t, err)
	d.Draft.Spec, d.Draft.From = body, min(x.day, x.today0037())
	d.Draft.Key += "-co2"
	// 工号和责任规则按核准的业务键读取。
	switch subtype {
	case "STAFF":
		d.Draft.Key = "staff-no-co2"
	case "DUTY":
		d.Draft.Key = "duty-co2"
	}
	t.Log("第二家公司双人发布", subtype)
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
}

// secondRoute0037 用同一门店独立雇主的规则键，发单时不能借第一家公司的规则。
func (x *formal0037) secondRoute0037(t *testing.T) {
	t.Helper()
	d := routeDraft11(t, x.approvalEnv, object{"mode": "PERSON", "personKey": "m2"})
	var spec object
	ensure(t, json.Unmarshal(d.Draft.Spec, &spec))
	spec["companyKey"] = "co2"
	body, err := json.Marshal(spec)
	ensure(t, err)
	source, err := json.Marshal([]string{"co2", "4001"})
	ensure(t, err)
	d.Draft.Key = fmt.Sprintf("PER-%x", sha256.Sum256(source))[:52]
	d.Draft.Spec, d.Draft.From = body, min(x.day, x.today0037())
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
}
