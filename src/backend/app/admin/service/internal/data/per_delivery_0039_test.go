// 专库领取只在提交后交给内存接收端，不连接任何外部系统。
package data

import (
	"context"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// deliveryClaim 从同一工作逐日事项取原投递。
func deliveryClaim(t *testing.T, c *ent.Client) DeliveryClaim {
	t.Helper()
	f := mustFollowup(t, c, dailyRequest())
	return DeliveryClaim{DeliveryID: DeliveryID{Tenant: f.TenantID, Book: f.BookID, Followup: f.ID},
		At: dailyRequest().At, Until: dailyRequest().At.Add(time.Minute), Authorized: true, CanQuery: true, Deduplicates: true}
}

// tryClaim 将外部动作留到提交完成以后。
func tryClaim(ctx context.Context, c *ent.Client, q DeliveryClaim) (DeliveryLease, error) {
	var l DeliveryLease
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		var err error
		l, err = ClaimDelivery(viewer.NewSystemViewerContext(ctx), tx, q)
		return err
	})
	return l, err
}

// nextClaim 每次推进到上一代租约的开区间端点。
func nextClaim(q DeliveryClaim) DeliveryClaim {
	q.At, q.Until = q.Until, q.Until.Add(time.Minute)
	return q
}

// mustClaim 同时校验命令领取和动作权限。
func mustClaim(t *testing.T, c *ent.Client, q DeliveryClaim, action string) DeliveryLease {
	t.Helper()
	l, err := tryClaim(t.Context(), c, q)
	if err != nil || l.Action != action {
		t.Fatal("领取动作不符", l.Action, action, err)
	}
	return l
}

// claimResult 每个事务单独返回领取结果。
type claimResult struct {
	lease DeliveryLease // 成功领取的租约
	err   error         // 并发冲突或存储错误
}

// TestPER0039Lease 争同一投递只给一份发送权，过期后只查原键。
func TestPER0039Lease(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	results := make(chan claimResult, 2)
	for range 2 {
		go func() { l, err := tryClaim(t.Context(), c, q); results <- claimResult{l, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	// 过期后查证也不能递增外发次数。
	if a.err != nil || b.err == nil || a.lease.Action != "SEND" || a.lease.Attempt != 1 {
		t.Fatal("并发授予发送权异常", a, b)
	}
	check := mustClaim(t, c, nextClaim(q), "CHECK")
	if check.Line != a.lease.Line || check.Attempt != 1 || check.Version <= a.lease.Version {
		t.Fatal("原指令或租约代错误", check)
	}
}

// TestPER0039Pause 失权停发，恢复后只给核实权，不能自查或去重时交人工。
func TestPER0039Pause(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	q.Authorized = false
	mustClaim(t, c, q, "MANUAL")
	q.Authorized = true
	mustClaim(t, c, q, "CHECK")
	// 不允许在失去下游安全条件时继续发出指令。
	q = nextClaim(q)
	q.CanQuery = false
	mustClaim(t, c, q, "MANUAL")
	q.CanQuery, q.Deduplicates = true, false
	mustClaim(t, c, q, "MANUAL")
}
