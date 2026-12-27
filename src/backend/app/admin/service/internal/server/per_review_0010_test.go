// 先于受理查询的故障、绑定代次变化和同源不同请求的回归。
package server_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	entgo "entgo.io/ent"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010BeforePrior 第一次主库受理查询失败，尚未取得原请求也须整笔回滚再办理。
func TestPER0010BeforePrior(t *testing.T) {
	m := draftEnv(t)
	var calls atomic.Int32
	m.db.Client.HcmCommand.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			// 先后注入两类取键失败，第三次才执行主库查询。
			switch calls.Add(1) {
			case 1:
				return nil, &pq.Error{Code: "40P01"}
			case 2:
				return nil, &pq.Error{Code: "40001"}
			}
			return next.Query(ctx, q)
		})
	}))
	// 一次 HTTP 请求应耗尽两次重试预算，仅留下唯一结果。
	q := draftCreate()
	m.reader.call(t, draftPath+"create", q, 200)
	checkPER0010Draft(t, m, q, calls.Load() == 3)
}

// TestPER0010DraftSources 两个不同请求可保存同一外来来源的稿件，但不能重复冻结采用。
func TestPER0010DraftSources(t *testing.T) {
	a := approvalSetup(t)
	first := a.completeEntry(t, false)
	next := secondSourceDraft(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if first["caseId"] == next["caseId"] || db.HcmPerClaim.Query().CountX(ctx) != 0 {
		t.Fatal("不同请求未独立保存或草稿阶段抢占来源")
	}
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	approvalConfirm(t, a.reader, approvalAction(first, "SUBMIT"))
	// 取最新预览，排除旧预览过期导致的冲突。
	change := pendingAction(t, a.reader, approvalAction(next, "SUBMIT"))
	a.reader.call(t, approvalPath+"change", change, 409)
	claim := db.HcmPerClaim.Query().OnlyX(ctx)
	if fmt.Sprint(claim.RevisionID) != first["revisionId"] || claim.State != "OPEN" || db.HcmTask.Query().CountX(ctx) != 1 {
		t.Fatal("同一来源重复采用或覆盖了原在办引用")
	}
}

// secondSourceDraft 分别核准不同段号和单位，排除重复席位导致的冲突。
func secondSourceDraft(t *testing.T, a *approvalEnv) object {
	t.Helper()
	day := time.Now().UTC().Format(time.DateOnly)
	q := draftCreate()
	q["updateMask"] = "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0007", "arrivalDate": day, "employerKey": "co1", "relation": "full", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "occ2"}
	saved := a.reader.call(t, draftPath+"create", q, 200)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": a.store, "sourceKey": "row-a", "sourceVersion": "1",
		"segmentNo": saved["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": "unit2", "share": "share2", "amount": "1", "reserve": false})
	return a.reader.call(t, draftPath+"upload", draftFile(saved, draftImage(t)), 200)
}

// TestPER0010AutoRebind 发现当前绑定后另一连接提交新版本，真实 HTTP 命令须自动从账号锁重来。
func TestPER0010AutoRebind(t *testing.T) {
	m := draftEnv(t)
	db, ctx := m.db.Client, viewer.NewSystemViewerContext(t.Context())
	var changed atomic.Bool
	var locks atomic.Int32
	// 登录只查标识，首次读取完整绑定后立即变更其代次。
	db.HcmPersonBinding.Intercept(bumpPER0010Binding(ctx, db, &changed))
	db.HcmAccountEpoch.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			// 仅账号锁批量读使用 All，排除身份与权限回查的 Only 和 Exist。
			if changed.Load() && entgo.QueryFromContext(c).Op == entgo.OpQueryAll {
				locks.Add(1)
			}
			return next.Query(c, q)
		})
	}))
	q := draftCreate()
	m.reader.call(t, draftPath+"create", q, 200)
	checkPER0010Draft(t, m, q, changed.Load() && locks.Load() == 2)
}

// bumpPER0010Binding 只修改首次读到的完整绑定，保留自然人和当前登录。
func bumpPER0010Binding(ctx context.Context, db *ent.Client, changed *atomic.Bool) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			result, err := next.Query(c, q)
			rows, ok := result.([]*ent.HcmPersonBinding)
			// 通过另一连接完成真实提交，不在旧事务内补锁。
			if err == nil && ok && len(rows) == 1 && rows[0].PersonKey != "" && !changed.Swap(true) {
				db.HcmPersonBinding.UpdateOneID(rows[0].ID).AddVersion(1).ExecX(ctx)
			}
			return result, err
		})
	})
}
