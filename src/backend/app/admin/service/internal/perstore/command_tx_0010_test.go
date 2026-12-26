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
	for _, code := range []pq.ErrorCode{"40P01", "40001"} {
		result := roles.WorkAttempt{Err: &pq.Error{Code: code}, RolledBack: true}
		if c.after(result, 0) != commandRetry || c.after(result, 1) != commandRetry || c.after(result, 2) != commandStop {
			t.Errorf("取键前错误未遵守重试限额 %s", code)
		}
		result.CommitUnknown = true
		if c.after(result, 0) == commandRetry {
			t.Fatal("提交未知仍重写")
		}
		result.CommitUnknown, result.RolledBack = false, false
		if c.after(result, 0) != commandStop {
			t.Fatal("回滚未核实仍办理")
		}
	}
	if c.after(roles.WorkAttempt{Err: &pq.Error{Code: "23505"}, RolledBack: true}, 0) == commandRetry {
		t.Fatal("受理前唯一冲突重复写入")
	}
}
