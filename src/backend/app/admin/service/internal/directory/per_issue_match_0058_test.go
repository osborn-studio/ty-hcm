// 公司或门店和模板不一致时，问题要落在对应的列，不能误报成登记号有误。
package directory

import (
	"maps"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// matchIssues58 按模板公司“公司”和模板门店“门店”核对一行，返回该行的全部问题。
func matchIssues58(t *testing.T, change map[string]string, reg *ent.HcmPerRegistration, had ...perfile.Issue) []perfile.Issue {
	t.Helper()
	values := map[string]string{"入职登记号": "0001", "公司": "公司", "门店": "门店"}
	maps.Copy(values, change)
	row := perfile.Row{Tab: string(perfile.HireLayout), Line: 2, Values: values, Issues: had}
	x := ImportIndex{Tenant: 1, Receive: 8, Facts: map[int]perfile.ImportIdentity{}, Reviews: map[int]ImportReview{}}
	x.addIntake(row, reg, IntakeJob{Company: "公司", Intake: ImportIntake{Lookup: perstore.Lookup{Store: "门店"}}})
	// 预检和确认共用同一处问题汇总。
	out, err := (ImportPreflight{Layout: perfile.HireLayout}).checked([]perfile.Row{row}, x.Reviews, nil)
	if err != nil || out.Reviews[2].Checked != (len(out.Rows[0].Issues) == 0) {
		t.Fatal("问题行仍可办理", err)
	}
	return out.Rows[0].Issues
}

// TestPER0058MatchCell 登记号正确时只指出不一致的列，两项都不一致就分别指出。
func TestPER0058MatchCell(t *testing.T) {
	reg := &ent.HcmPerRegistration{ID: 3, TenantID: 1, IssueBookID: 8, RegKey: "0001", SubjectKey: "0001", State: "ISSUED"}
	company, store := perfile.Issue{Column: 4, Code: "TEMPLATE"}, perfile.Issue{Column: 5, Code: "TEMPLATE"}
	number, blank := perfile.Issue{Column: 1, Code: "REGISTRATION"}, perfile.Issue{Column: 4, Code: "REQUIRED"}
	cases := []struct {
		name   string                  // 场景
		change map[string]string       // 与模板不同的填写
		reg    *ent.HcmPerRegistration // 本次模板查到的登记
		had    []perfile.Issue         // 格式检查已有的问题
		want   []perfile.Issue         // 应显示的全部问题
	}{
		{"一致", nil, reg, nil, nil},
		{"公司不同", map[string]string{"公司": "另一公司"}, reg, nil, []perfile.Issue{company}},
		{"门店不同", map[string]string{"门店": "另一门店"}, reg, nil, []perfile.Issue{store}},
		{"两项都不同", map[string]string{"公司": "另一公司", "门店": "另一门店"}, reg, nil, []perfile.Issue{company, store}},
		{"公司没填", map[string]string{"公司": ""}, reg, []perfile.Issue{blank}, []perfile.Issue{blank}},
		{"登记号查不到", nil, nil, nil, []perfile.Issue{number}},
		{"整份用错模板", map[string]string{"公司": "另一公司"}, nil, nil, []perfile.Issue{number, company}},
	}
	for _, c := range cases {
		if got := matchIssues58(t, c.change, c.reg, c.had...); !slices.Equal(got, c.want) {
			t.Error(c.name, got)
		}
	}
}
