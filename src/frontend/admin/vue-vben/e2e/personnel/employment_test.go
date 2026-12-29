// 图 22～48 第二组可选环境。只通过正式授权、发布、名单提交与独立核对准备在职样本。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// employmentCatalog 交接写权与原经办授权放在同一项目中。
func employmentCatalog(rows []object) []object {
	for _, item := range rows {
		if item["action"] == "handle" {
			fields := item["profile"].(object)["fields"].(object)
			fields["handover"] = []string{"read", "write"}
			fields["exitReason"] = []string{"read"}
		}
	}
	return formalExitCatalog52(pairCatalog29(moveCatalog44(rows)))
}

// employmentSetup 建立同店、跨店和独立确认业务资格。
func employmentSetup(t *testing.T, x *formal0037, second *fixture) {
	day, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	a := &formalMove7{formal0037: x, entry: day, officer: second}
	employmentGrants(t, a)
	employmentTemplate(t, x)
	employmentStaff(t, a)
}

// employmentGrants 经办、接收、终审和生效分别使用独立人员。
func employmentGrants(t *testing.T, a *formalMove7) {
	for _, store := range []string{"a", "b"} {
		a.grant7(t, a.reader, "secondment", store)
		a.grant7(t, a.checker, "secondment_approve", store)
		a.grant7(t, a.officer, "secondment_execute", store)
	}
	a.rule7(t, "secondment", "receiver")
	// 同一家公司内的变更和离职。
	for _, action := range []string{"exit", "reschedule_exit", "cancel_exit", "pay_change", "relation_change", "regularize"} {
		a.grant7(t, a.reader, action, "a")
	}
	for _, action := range []string{"exit_approve", "term_approve", "pay_approve"} {
		a.grant7(t, a.checker, action, "a")
	}
	a.grant7(t, a.officer, "term_execute", "a")
	a.grant7(t, a.officer, "confirm_exit", "a")
	a.rule7(t, "term", "")
	a.publishExitRule52(t, "co1")
}

// employmentStaff 两份同卡不同公司档案，异动与离职分别保留独立员工。
func employmentStaff(t *testing.T, a *formalMove7) {
	a.grant7(t, a.reader, "enroll_submit", "b")
	a.grant7(t, a.checker, "enroll_check", "b")
	scope := a.transfer7()
	scope.userID, scope.day = a.maker.User.UserID, a.entry
	pairGrant29(t, scope, "b")
	for index, name := range []string{"合成归档甲", "合成归档乙", "合成异动员", "合成离职员"} {
		row := openingNameRow60(name, fmt.Sprintf("%04d", index+21), fmt.Sprintf("%06d", index+21))
		row[1] = fmt.Sprintf("138000000%02d", index+21)
		// 第二份工作归属另一家雇主及其核准的门店。
		if index == 1 {
			row[5], row[6], row[7], row[8], row[10] = "co2", "4002", "4002", "post2", "pay3"
		}
		employmentEnroll(t, a.formal0037, row)
	}
}

// employmentEnroll 每次只处理一人。预检失败只记录定位，不回显原表。
func employmentEnroll(t *testing.T, x *formal0037, row []string) {
	q := openingRequest60("rule-HISTORY", openingNameContent60(t, row))
	if row[5] == "co2" {
		q["templateKey"] = "rule-HISTORY-co2"
	}
	reply := x.reader.call(t, openingPath60+"preview", q, 200)
	if reply["state"] != "ELIGIBLE" {
		t.Fatalf("名单预检失败 %s %v", row[0], reply["state"])
	}
	q["snapshot"] = reply["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	check := openingCheck60(sent)
	check["objectId"] = q["objectId"]
	if x.checker.call(t, openingPath60+"review", check, 200)["state"] != "APPLIED" {
		t.Fatal("在职样本未生效")
	}
}

// employmentTemplate 给第二家雇主单独核准名单模板，首行所属公司必须与模板一致。
func employmentTemplate(t *testing.T, x *formal0037) {
	spec := object{"columns": openingHeader60(t), "checkVersion": 1, "signature": strings.Repeat("a", 64)}
	x.secondPolicy0037(t, "TEMPLATE", "HISTORY", spec)
}
