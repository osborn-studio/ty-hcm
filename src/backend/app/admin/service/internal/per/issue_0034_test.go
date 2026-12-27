// 人工发起前的金额、上级、试用期和岗位快照校验。
package per

import (
	"strings"
	"testing"
)

// issue0034 员工安排来自核准岗位和工资组，选择项只能从有效范围取值。
func issue0034() IssueTerms {
	plan := EntryArrangement{Company: "co", Store: "store", Position: "job", Department: "sales", Location: "work",
		Relation: "FULL_TIME", Start: "2028-02-29", TrialUntil: "2028-02-29", PayAmount: "0.01"}
	return IssueTerms{Arrangement: plan, PayGroup: "month", Currency: "CNY", Unit: "元/月", Capacity: "COUNT", Suggested: []string{"one"}, Eligible: []string{"one", "two"}}
}

// TestPER0034IssueAmount 金额只用精确文本，不接受空白、指数、静默裁位或越界。
func TestPER0034IssueAmount(t *testing.T) {
	for _, raw := range []string{"0.01", "1", "2.0", "000001.20", "999999999.99"} {
		in := issue0034()
		in.Arrangement.PayAmount = raw
		got, err := in.Check("ISSUE")
		if err != nil || got.PayAmount != raw {
			t.Fatal("合法文本被改写或拒绝")
		}
	}
	// 非法文本不交给数值转换处理，避免舍入或忽略控制符。
	for _, raw := range []string{"0", "0.00", "1.009", "1.000", "1000000000", "-1", "+1", ".5", "1.", "1e3", "1\n", " 1", "1\u0000", "１.００", "", "9,000"} {
		in := issue0034()
		in.Arrangement.PayAmount = raw
		if _, err := in.Check("ISSUE"); err == nil {
			t.Fatal("接受非法金额")
		}
	}
}

// TestPER0034IssueSupervisor 唯一上级自动带出但允许换选，缺建议或多位建议手工必选。
func TestPER0034IssueSupervisor(t *testing.T) {
	in := issue0034()
	got, err := in.Check("ISSUE")
	if err != nil || got.Supervisor != "one" || in.Arrangement.Supervisor != "" {
		t.Fatal("唯一上级带出错误")
	}
	// 暂存允许未确定，手工发单和实际送审均要明确。
	for _, options := range [][]string{nil, {"one", "two"}, {"gone"}} {
		in.Suggested = options
		in.Arrangement.Supervisor = ""
		if _, err = in.Check("ISSUE"); err == nil {
			t.Fatal("手工漏选上级")
		}
		if _, err = in.Check("SUBMIT"); err == nil {
			t.Fatal("导入送审漏上级")
		}
		if _, err = in.Check("IMPORT"); err != nil {
			t.Fatal("无法暂存导入")
		}
		checkChoice0034(t, &in)
	}
}

// checkChoice0034 暂存不影响最终必须选择在授权范围内的有效上级。
func checkChoice0034(t *testing.T, in *IssueTerms) {
	t.Helper()
	in.Arrangement.Supervisor = "two"
	if _, err := in.Check("ISSUE"); err != nil {
		t.Fatal("不能更换有效上级")
	}
	in.Arrangement.Supervisor = "denied"
	if _, err := in.Check("ISSUE"); err == nil {
		t.Fatal("越权选择上级")
	}
}

// TestPER0034Required 工资组、单位、实际岗位、部门、工作地及免占原因不可缺。
func TestPER0034Required(t *testing.T) {
	in := issue0034()
	v := &in.Arrangement
	for _, p := range []*string{&v.Company, &v.Store, &v.Position, &v.Department, &v.Location, &v.Start, &v.Relation, &in.PayGroup, &in.Unit, &in.Currency, &in.Capacity} {
		old := *p
		*p = ""
		if _, err := in.Check("ISSUE"); err == nil {
			t.Fatal("漏必填")
		}
		*p = old
	}
	checkExempt0034(t, in)
}

// checkExempt0034 全职不能免占，劳务必须有明确的合规原因。
func checkExempt0034(t *testing.T, in IssueTerms) {
	t.Helper()
	v := &in.Arrangement
	in.Capacity = "EXEMPT"
	if _, err := in.Check("ISSUE"); err == nil {
		t.Fatal("全职免占")
	}
	v.Relation = "LABOR"
	if _, err := in.Check("ISSUE"); err == nil {
		t.Fatal("无由免占")
	}
	// 合规说明允许写满上限，但不能多一个字。
	in.Reason = strings.Repeat("合", 500)
	if _, err := in.Check("ISSUE"); err != nil {
		t.Fatal("有效劳务免占")
	}
	in.Reason += "越"
	if _, err := in.Check("ISSUE"); err == nil {
		t.Fatal("免占原因越界")
	}
}

// TestPER0034Trial 同日可选，一旦改期必须重新验证，非全职可省。
func TestPER0034Trial(t *testing.T) {
	for _, v := range []struct {
		relation, until string
		none, want      bool
	}{
		{"FULL_TIME", "", false, false}, {"FULL_TIME", "", true, true}, {"FULL_TIME", "2028-02-29", true, false}, {"FULL_TIME", "2028-02-29", false, true},
		{"PART_TIME", "", false, true}, {"LABOR", "", false, true}, {"INTERN", "2028-02-28", false, false}, {"FULL_TIME", "2028-02-30", false, false},
	} {
		// 同一份入职安排只换用工类型和试用条件。
		in := issue0034()
		in.Arrangement.TrialUntil, in.Arrangement.Relation, in.NoTrial = v.until, v.relation, v.none
		if _, err := in.Check("ISSUE"); (err == nil) != v.want {
			t.Fatal("试用期判定不符合规则", v)
		}
	}
	in := issue0034()
	in.Arrangement.Start = "2028-03-01"
	if _, err := in.Check("SUBMIT"); err == nil {
		t.Fatal("改期漏验原试用期")
	}
}
