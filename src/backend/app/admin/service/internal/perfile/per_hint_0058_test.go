// 检查结果要说清哪一项有什么问题。格式本身没错时，不能写成格式有误。
package perfile

import (
	"strings"
	"testing"
)

// TestPER0058MatchHint 公司、门店和登记号与模板对不上时，逐项写明问题和改法。
func TestPER0058MatchHint(t *testing.T) {
	cases := []struct {
		issue Issue  // 受控的列和原因
		want  string // 页面显示的问题
	}{
		{Issue{Column: 4, Code: "TEMPLATE"}, "公司和所选模板不一致"},
		{Issue{Column: 5, Code: "TEMPLATE"}, "门店和所选模板不一致"},
		{Issue{Column: 1, Code: "REGISTRATION"}, "入职登记号不能用于这份模板"},
		{Issue{Column: 5, Code: "SCOPE"}, "门店不在可办范围内"},
		{Issue{Column: 1, Code: "VERIFY"}, "入职登记号需要先核实本人"},
		{Issue{Column: 1, Code: "ORIGINAL"}, "入职登记号已经办理过"},
		{Issue{Column: 1, Code: "REHIRE"}, "入职登记号对应的人要按返聘办理"},
	}
	for _, c := range cases {
		got, fix := HireLayout.IssueHint(c.issue)
		if got != c.want || fix == "" || strings.Contains(fix, "格式") {
			t.Error("提示不符", c.issue, got, fix)
		}
	}
	// 编制不足只在启用名单里逐行提示，指到是否占用编制这一列。
	if got, fix := OpeningHint(Issue{Column: 19, Code: "CAPACITY"}); got != "是否占用编制选了占用，但岗位编制不足" || fix == "" {
		t.Error("编制提示不符", got, fix)
	}
	// 真正的格式问题仍按原文提示。
	if got, _ := HireLayout.IssueHint(Issue{Column: 9, Code: "SALARY"}); got != "工资金额格式有误" {
		t.Error("格式提示被改动", got)
	}
}
