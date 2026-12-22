// 稳定键不依赖行号、列序和来源工作簿格式。
package perfile

import (
	"slices"
	"testing"
)

// groupRow 构造同一来源系统中的人员、雇佣及任职。
func groupRow(tab, key, person, job string) Row {
	return Row{Tab: tab, Line: 2, Values: map[string]string{"来源键": key, "来源版本": "1", "人员号": person, "雇佣号": job}}
}

// TestPERImportApplyGroup 错误行阻断本组，不影响另一人的完整资料。
func TestPERImportApplyGroup(t *testing.T) {
	rows := []Row{groupRow("人员", "p", "0007", ""), groupRow("雇佣", "e", "0007", "j1"), groupRow("任职", "a", "0007", "j1"), groupRow("人员", "p2", "0008", "")}
	groups := Bundle("staff", rows)
	if len(groups) != 2 || groups[0].Issue != "" || groups[1].Issue != "" {
		t.Fatal("完整批次应拆为两组")
	}
	slices.Reverse(rows)
	for i := range rows {
		rows[i].Line = i + 5
	}
	reordered := Bundle("staff", rows)
	// 只比较规范内容，报告物理行位置应相应移动。
	for i, g := range groups {
		if g.Key != reordered[i].Key || g.Digest != reordered[i].Digest {
			t.Fatal("次序改变组身份")
		}
	}
	rows[1].add(1, "REQUIRED")
	checkIssue(t, Bundle("staff", rows), "REQUIRED", 3)
}

// checkIssue 仅一组有错。
func checkIssue(t *testing.T, groups []Group, code string, n int) {
	t.Helper()
	bad := 0
	for _, g := range groups {
		if g.Issue == "" {
			continue
		}
		if g.Issue != code || len(g.Rows) != n {
			t.Fatal("组错误码或成员不符", g.Issue, len(g.Rows))
		}
		// 未出错的独立组不计入。
		bad++
	}
	if bad != 1 {
		t.Fatal("错误组数", bad)
	}
}

// TestPERImportApplyIncomplete 缺少依赖的任职不能独立成为一组正常业务。
func TestPERImportApplyIncomplete(t *testing.T) {
	rows := []Row{groupRow("人员", "p", "0007", ""), groupRow("任职", "a", "0007", "j1")}
	checkIssue(t, Bundle("staff", rows), "MISSING_JOB", 2)
	duplicate := []Row{rows[0], rows[0]}
	checkIssue(t, Bundle("staff", duplicate), "DUPLICATE", 2)
}
