// 采用整组必须在同一人员锁内重读镜像、建立工作、核对正式岗位并转实。
package directory

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0060ApplyTransaction 真实双账组的正式工作不齐时，不得提交其他任何建档结果。
func TestPER0060ApplyTransaction(t *testing.T) {
	ctx, db := data60(t)
	q := ready60(t, ctx, db)
	c := checked60(db, &q)
	called := false
	write := incompleteJobs60(t, &called)
	before := db.HcmPerReview.GetX(ctx, 4).BasisDigest
	if err := c.Adopt(ctx, write); err == nil || !called || db.HcmPerReview.GetX(ctx, 4).BasisDigest != before {
		t.Fatal("缺岗未整组回滚", err)
	}
	called = false
	q.Group.Current.Facts = "换版"
	if err := c.Adopt(ctx, write); err == nil || called {
		t.Fatal("换版仍然建档", err)
	}
}

// incompleteJobs60 故意漏建主岗，只留下应当被回滚的业务变更。
func incompleteJobs60(t *testing.T, called *bool) OpeningWrite {
	t.Helper()
	return func(ctx context.Context, tx *ent.Tx, p perstore.OpeningPlan) error {
		*called = true
		if len(p.Create) != 2 {
			t.Fatal("未取全组")
		}
		// 模拟建档写入一项，但遗漏实际任职。不得通过修改回调参数绕过全组编制核验。
		p.Create[0].Job.Job = ""
		return tx.HcmPerReview.UpdateOneID(4).SetBasisDigest("未完成").Exec(ctx)
	}
}
