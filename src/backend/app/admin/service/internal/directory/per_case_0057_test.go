// 预检只在内存处理合成工作簿，不接账号写入或文件暂存。
package directory

import (
	"crypto/sha256"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perfile"
)

// preflightFixture 构造经服务端绑定的模板和首传依据。
func preflightFixture(t *testing.T) (ImportPreflight, []byte) {
	t.Helper()
	template, err := perfile.HireLayout.Template([]string{"0001", "0002"})
	if err != nil {
		t.Fatal(err)
	}
	book, err := perfile.ReadWorkbook(template)
	if err != nil {
		t.Fatal(err)
	}
	// 可空账号，第二行用于验证一次批量核权。
	for i := 1; i <= 2; i++ {
		copy(book[0].Rows[i][1:], []string{"甲", "", "公司", "门店", "岗", "兼职工", "组", "1", "2026-12-03", "", "", "是", ""})
	}
	raw, err := perfile.Workbook(book)
	if err != nil {
		t.Fatal(err)
	}
	return ImportPreflight{Layout: perfile.HireLayout, First: time.Unix(1800000000, 0), Digest: sha256.Sum256(raw), Scope: "范围甲", Revision: "核准版"}, raw
}

// TestPER0057Preflight 预检只反映核验结果，未核权行阻断，缺上级和名额不足只提醒。
func TestPER0057Preflight(t *testing.T) {
	q, raw := preflightFixture(t)
	calls := 0
	actual, err := q.Parse(raw, q.First, func(rows []perfile.Row) (map[int]ImportReview, error) {
		calls++
		if len(rows) != 2 {
			t.Fatal("未批量核验")
		}
		return map[int]ImportReview{2: {Checked: true, NeedSupervisor: true, Shortage: true}, 3: {}}, nil
	})
	if err != nil || calls != 1 || len(actual.Rows) != 2 || len(actual.Rows[0].Issues) != 0 || len(actual.Rows[1].Issues) != 1 {
		t.Fatal("范围未逐行区分", err)
	}
	// 预检结果不能代替送审，同步交出待补项。
	if !actual.Reviews[2].NeedSupervisor || !actual.Reviews[2].Shortage || actual.Rows[1].Issues[0].Code != "SCOPE" {
		t.Fatal("预检遗漏")
	}
	checkPreflightReport(t, actual.Report)
}

// checkPreflightReport 只有失权行进入报告。
func checkPreflightReport(t *testing.T, report []byte) {
	t.Helper()
	book, err := perfile.ReadWorkbook(report)
	if err != nil || len(book[0].Rows) != 2 || book[0].Rows[1][0] != "3" {
		t.Fatal("报告位置有误")
	}
}

// TestPER0057Deadline 换摘要或超期不能触发业务核对，首传时间不因预检续期。
func TestPER0057Deadline(t *testing.T) {
	q, raw := preflightFixture(t)
	deny := func([]perfile.Row) (map[int]ImportReview, error) { t.Fatal("未验原件即核对"); return nil, nil }
	for _, now := range []time.Time{q.First.Add(-1), q.First.Add(24 * time.Hour)} {
		if _, err := q.Parse(raw, now, deny); err == nil {
			t.Fatal("首传边界")
		}
	}
	if _, err := q.Parse(raw, q.First, nil); err == nil {
		t.Fatal("未接核权默认放行")
	}
	// 摘要更换即拒。
	q.Digest = [32]byte{}
	if _, err := q.Parse(raw, q.First, deny); err == nil {
		t.Fatal("未验证原件")
	}
}
