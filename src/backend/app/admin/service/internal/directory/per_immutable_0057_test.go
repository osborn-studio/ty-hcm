// 确保预检按验签时的原件出具报告，核验器不持有可写原行。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPER0057ReviewIsolation 核验器改动账号、登记或行号均不得改变首传内容。
func TestPER0057ReviewIsolation(t *testing.T) {
	q, raw := preflightFixture(t)
	reviews := map[int]ImportReview{2: {Checked: true}, 3: {}}
	r, err := q.Parse(raw, q.First, func(rows []perfile.Row) (map[int]ImportReview, error) {
		// 模拟核对服务在自己的工作副本归一账号和编号。
		rows[0].Values["入职登记号"] = "7"
		rows[0].Values["登录账号"] = "合成"
		rows[1].Line = 7
		return reviews, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// 退回核验结论后，复用原缓冲也不能改变报告。
	reviews[3] = ImportReview{Checked: true}
	if r.Rows[0].Values["入职登记号"] != "0001" || r.Rows[0].Values["登录账号"] != "" || r.Rows[1].Line != 3 || r.Reviews[3].Checked {
		t.Fatal("核验改写原件或裁定")
	}
	checkPreflightReport(t, r.Report)
}
