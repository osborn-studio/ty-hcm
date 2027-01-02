// 暂缓原因要写清差哪一项，不能把没核对写成未结清。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// holdCase 一组事项和应写的原因。
type holdCase struct {
	name string      // 场景
	rows [][2]string // 事项和状态
	want string      // 离职单上的原因
}

// holdCases 只剩工资或争议没核对时写明，几类都没核对时不单列。
func holdCases() []holdCase {
	return []holdCase{
		{"只剩工资", [][2]string{{"PAY", "VERIFY"}}, "工资还没核对"},
		{"只剩争议", [][2]string{{"DISPUTE", "VERIFY"}}, "争议还没核对"},
		{"只剩排班", [][2]string{{"SCHEDULE", "VERIFY"}}, "还没核对"},
		{"工资和争议", [][2]string{{"PAY", "VERIFY"}, {"DISPUTE", "VERIFY"}}, "还没核对"},
		{"工资和排班", [][2]string{{"PAY", "VERIFY"}, {"SCHEDULE", "VERIFY"}}, "还没核对"},
		{"排班和工资", [][2]string{{"SCHEDULE", "VERIFY"}, {"PAY", "VERIFY"}}, "还没核对"},
		// 已知没结清的比没核对的更要紧。
		{"工资没结清", [][2]string{{"DISPUTE", "VERIFY"}, {"PAY", "PENDING"}}, "工资未结清"},
		{"争议没了", [][2]string{{"PAY", "VERIFY"}, {"DISPUTE", "PENDING"}}, "争议未了"},
		{"交接没完", [][2]string{{"CUSTOM", "PENDING"}}, "交接未完成"},
	}
}

// TestExitHoldReason 按事项先后逐条累计，和清单的算法一致。
func TestExitHoldReason(t *testing.T) {
	for _, c := range holdCases() {
		t.Run(c.name, func(t *testing.T) {
			hold := ""
			for _, row := range c.rows {
				hold = exitHold(hold, &ent.HcmPerFollowup{Kind: row[0], Status: row[1]})
			}
			if hold != c.want {
				t.Fatalf("应为 %s，实际 %s", c.want, hold)
			}
		})
	}
}
