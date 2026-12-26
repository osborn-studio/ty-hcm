// 原请求尚未核实前的故障不能靠 SQLSTATE 推定回滚。
package perstore

import (
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0010EarlyRetryBound 锁内取键与已受理阶段共用上限，不允许失联或回滚失败再次写入。
func TestPER0010EarlyRetryBound(t *testing.T) {
	c := &Command{}
	// 两类可重试错误都只能在已回滚时使用剩余预算。
	for _, failure := range []*pq.Error{{Code: "40P01"}, {Code: "40001"}} {
		result := roles.WorkAttempt{Err: failure, RolledBack: true}
		if c.after(result, 0) != commandRetry || c.after(result, 1) != commandRetry || c.after(result, 2) != commandStop {
			t.Errorf("取键前错误未遵守重试限额 %s", failure.Code)
		}
		// 提交失联的标记优先于驱动返回的可重试错误。
		result.CommitUnknown = true
		if c.after(result, 0) == commandRetry {
			t.Fatal("提交未知仍重写")
		}
		// 去掉回滚证明，连首次重试也不允许。
		result.CommitUnknown, result.RolledBack = false, false
		if c.after(result, 0) != commandStop {
			t.Fatal("回滚未核实仍办理")
		}
	}
	// 唯一冲突不能代替死锁或序列化错误。
	if c.after(roles.WorkAttempt{Err: &pq.Error{Code: "23505"}, RolledBack: true}, 0) == commandRetry {
		t.Fatal("受理前唯一冲突重复写入")
	}
}
