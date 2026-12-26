// 正式发号只能随工作事务提交，未知按原修订查，撞号先冻结。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// pendingIssue 先受理调入申请，保留原批准绑定。
func pendingIssue(t *testing.T, c *ent.Client) NumberExecution {
	t.Helper()
	req := newApplication(2, "TRANSFER")
	if err := reserveNumber(t.Context(), c, req); err != nil {
		t.Fatal(err)
	}
	return NumberExecution{Request: req, ApprovedRoot: req.Lookup.Root, Phase: "EXECUTING", Proof: "approval"}
}

// issueNumber 独立工号步骤由测试外层事务控制后续失败和提交。
func issueNumber(t *testing.T, c *ent.Client, x NumberExecution, after error) (NumberOutcome, error) {
	t.Helper()
	var out NumberOutcome
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		out, err = IssueNumber(t.Context(), tx, x)
		if err != nil {
			return err
		}
		return after
	})
	return out, err
}

// TestPER0031Issue 到岗或调入办理前不得取号，办成后的未知请求只回读。
func TestPER0031Issue(t *testing.T) {
	c := prepareNumbers(t, 99998)
	x := pendingIssue(t, c)
	checkNotIssued(t, c, x)
	got, err := issueNumber(t, c, x, nil)
	if err != nil || got.Number != "J99999" || got.OwnerID <= 0 {
		t.Fatal("末号未发", got, err)
	}
	// 模拟提交成功但客户端没有收到回执。
	x.Phase = "UNKNOWN"
	replay, err := issueNumber(t, c, x, nil)
	if err != nil || replay.Number != got.Number || replay.OwnerID != got.OwnerID {
		t.Fatal("未回读原号", replay, err)
	}
	checkLastNumber(t, c, x)
}

// checkLastNumber 末号已发立即停收，同时保留原申请的用毕记录。
func checkLastNumber(t *testing.T, c *ent.Client, x NumberExecution) {
	t.Helper()
	s, err := c.HcmPerSeries.Query().Only(t.Context())
	if err != nil || s.MaxIssued != 99999 || s.VerifiedMax != 99999 || s.State != "RECHECK" {
		t.Fatal("末号未停收待核", err)
	}
	if err = reserveNumber(t.Context(), c, newApplication(3, "ENTRY")); err == nil {
		t.Fatal("末号后继续接收")
	}
	if err = releaseNumber(t.Context(), c, x.Request, "CANCEL"); err == nil {
		t.Fatal("退还已用末号")
	}
}

// checkNotIssued 批准、未明及错误主体均不得发号，工作写入失败必须原子回滚。
func checkNotIssued(t *testing.T, c *ent.Client, x NumberExecution) {
	t.Helper()
	for _, phase := range []string{"APPROVED", "UNKNOWN", "BLOCKED"} {
		attempt := x
		attempt.Phase = phase
		if _, err := issueNumber(t, c, attempt, nil); err == nil {
			t.Fatal("提前发号", phase)
		}
	}
	// 执行时主体不得与已批自然人不同。
	bad := x
	bad.Request.Lookup.Root = "changed"
	if _, err := issueNumber(t, c, bad, nil); err == nil {
		t.Fatal("换人借号")
	}
	checkIssueRollback(t, c, x)
}

// checkIssueRollback 模拟写工作失败，前面的取号也必须回滚。
func checkIssueRollback(t *testing.T, c *ent.Client, x NumberExecution) {
	t.Helper()
	if _, err := issueNumber(t, c, x, orgfacts.ErrMissing); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("未到达回滚点", err)
	}
	assertNotIssued(t, c, 99999)
}

// TestPER0031Collision 在预留后补录碰撞旧号，不能跳号试发或漏掉冻结代次。
func TestPER0031Collision(t *testing.T) {
	c := prepareNumbers(t, 42)
	x := pendingIssue(t, c)
	legacyOwner(t, c, "J00043")
	r, err := issueNumber(t, c, x, nil)
	if err != nil || !r.Frozen || r.Number != "" {
		t.Fatal("撞号未停发", r, err)
	}
	checkFrozen(t, c, x)
}

// checkFrozen 号段升代后不跳号，旧申请暂不发号。
func checkFrozen(t *testing.T, c *ent.Client, x NumberExecution) {
	t.Helper()
	ctx := t.Context()
	s, err := c.HcmPerSeries.Query().Only(ctx)
	if err != nil || s.State != "FROZEN" || s.Generation != 2 || s.MaxIssued != 0 {
		t.Fatal("冻结不完整", err)
	}
	// 发现碰撞不允许尝试下一号。
	counter, err := c.HcmPerCounter.Query().Only(ctx)
	if err != nil || counter.NextValue != 43 {
		t.Fatal("撞号后跳号", err)
	}
	if _, err = issueNumber(t, c, x, nil); err == nil {
		t.Fatal("冻结状态发号")
	}
}
