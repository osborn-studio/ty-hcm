// 工资责任资料必须按实际公司、单店、工资组及同一账套核准。
package perstore

import (
	"strings"
	"testing"
)

// TestPER0044DutySpec 单中心原件不能用舍入凑足全额或借用另一家门店。
func TestPER0044DutySpec(t *testing.T) {
	const valid = `{"schemaVersion":1,"subtype":"DUTY","companyKey":"co1","bookScope":[1],"orgScope":[4001],"zone":"Asia/Shanghai","business":"PER","basis":"receipt","group":"pay2","payor":"co1","currency":"CNY","operator":"op1","legal":"co1","declarant":"dec1","calendar":"cal","worksite":"S1","status":"REGULAR","center":"center1","ratio":"1.00000000"}`
	if _, err := parseApproval([]byte(valid)); err != nil {
		t.Fatalf("有效的核准责任资料应能解析：%v", err)
	}
	// 金额、审批人和未声明的其他字段一律不能夹带。
	for from, to := range map[string]string{"[4001]": "[4001,4002]", "[1]": "[1,2]", "CNY": "cny", "1.00000000": "0.99999999", "center1": "", "dec1": "", "REGULAR": "unknown", "op1": "", "cal": "", "S1": "", "receipt": `receipt","checker":1,"salary":"1`} {
		if _, err := parseApproval([]byte(strings.Replace(valid, from, to, 1))); err == nil {
			t.Fatalf("无效责任资料通过，字段 %s", from)
		}
	}
}
