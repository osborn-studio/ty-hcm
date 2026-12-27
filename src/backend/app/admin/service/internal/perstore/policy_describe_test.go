// 配置查看和备齐检查共用已有政策解析器，不另写第二套规则解析。
package perstore

import "testing"

// TestPERConfigPolicyDescribe 正确解析范围与审批步骤，未知类别和内容拒绝。
func TestPERConfigPolicyDescribe(t *testing.T) {
	raw := []byte(`{"schemaVersion":1,"subtype":"APPROVAL","companyKey":"co1","bookScope":[1],"orgScope":[4001],
 "zone":"UTC","business":"PER","basis":"b","formKey":"entry","objectId":"a",
 "steps":[{"step":1,"mode":"PERSON","personKey":"m2","qualification":"approve"}]}`)
	d, err := DescribePolicy("APPROVAL", raw)
	if err != nil {
		t.Fatal(err)
	}
	// 范围、公司和步骤均须完整还原。
	if d.Subtype != "APPROVAL" || d.Company != "co1" || len(d.Books) != 1 || d.Books[0] != 1 ||
		len(d.Units) != 1 || d.Units[0] != 4001 || d.Form != "entry" || d.Object != "a" || len(d.Steps) != 1 || d.Steps[0].Action != "approve" {
		t.Fatalf("审批规则描述不符：%+v", d)
	}
	assertPolicyKindKey(t)
	assertPolicyDescribeReject(t, raw)
}

// assertPolicyKindKey 核对政策类别与规则键校验。
func assertPolicyKindKey(t *testing.T) {
	t.Helper()
	if !ValidPolicyKindKey("NUMBER", "staff-no-co1") || ValidPolicyKindKey("OTHER", "x") || ValidPolicyKindKey("NUMBER", "") {
		t.Fatal("政策类别检查不符")
	}
}

// assertPolicyDescribeReject 拒绝不完整正文和未知类别。
func assertPolicyDescribeReject(t *testing.T, raw []byte) {
	t.Helper()
	if _, err := DescribePolicy("APPROVAL", []byte(`{"schemaVersion":1}`)); err == nil {
		t.Fatal("不完整审批规则未拒绝")
	}
	if _, err := DescribePolicy("UNKNOWN", raw); err == nil {
		t.Fatal("未知类别未拒绝")
	}
}
