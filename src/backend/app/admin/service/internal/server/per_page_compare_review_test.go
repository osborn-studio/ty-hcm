// 合拆、改期与审批核验只回读本单已核准的用途。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestPERPage0003ComparePair 复用已核权双档，对照不应包含证卡原件或临时输入。
func TestPERPage0003ComparePair(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	// 经办人不能借原单重新取得审批资料。
	x.reader.call(t, comparePath, compareQuery(sent), 403)
	d := x.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	pair := d["pair"].(object)
	if d["reason"] != "合成归属核对" || d["selected"] != "TO" || pair["fromArchive"].(object)["name"] != a.DisplayName || pair["toArchive"].(object)["name"] != b.DisplayName {
		t.Fatal("双档、原因或核实结果不全")
	}
	if strings.Contains(fmt.Sprint(d), "000012345678") || pair["fromIdentity"] != nil || pair["toIdentity"] != nil {
		t.Fatal("普通对照泄露原件")
	}
}

// TestPERPage0003CompareMaterial 原有审批核验仍只返回登记表和材料结论，详情增加核卡提示。
func TestPERPage0003CompareMaterial(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	verifyAllItems36(t, v)
	verifyMaterialItem36(t, v, "registration", reg)
	verifyMaterialItem36(t, v, "materials", mat)
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	page := v.checker.call(t, verifyPath+"read", object{"caseId": sent["caseId"], "purpose": "APPROVAL"}, 200)
	assertApprovalMaterials36(t, page)
	// 禁止将卡号、持卡人、原件或识别内容塞进核验信息。
	row := v.checker.call(t, comparePath, compareQuery(sent), 200)
	d := row["comparison"].(object)
	checks := d["checks"].(object)
	if d["cardCheck"] != "已核验" || len(checks) != 2 || checks["registration"] != "已核验" || checks["materials"] != "已核验" {
		t.Fatal("核验结论缺失或多出明细")
	}
	for _, key := range []string{"bank.", "recognition", "originals", "values", "manual", "verdict"} {
		if strings.Contains(fmt.Sprint(row), key) {
			t.Fatal("存在不应交付的原文或核验细项")
		}
	}
}

// TestPERPage0003CompareDate 已批入职的改期在原单之外列出原、新日期和新增占用。
func TestPERPage0003CompareDate(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	sent := dateDeskItem41(t, x, v.submitDate41(t, original, day, "compare-date"))
	d := x.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	if d["originalCaseId"] != fmt.Sprint(original.CaseID) || d["before"].(object)["date"] != original.EffectiveOn.Format(time.DateOnly) || d["after"].(object)["date"] != day {
		t.Fatal("入职改期未列出原单和两次日期")
	}
	if d["posts"].([]any)[0].(object)["change"] != "ADD" {
		t.Fatal("缺少新增日期预占")
	}
}
