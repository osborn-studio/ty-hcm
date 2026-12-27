// 用真实登录、企业锁、经办人与核准人完成原仓储回调之外的交叉核查。
package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	entgo "entgo.io/ent"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0011MergedPolicy 真实准备与核准账号仍各自有权，但自然人已合并，不得自审。
func TestPER0011MergedPolicy(t *testing.T) {
	a := ruleOffice11(t)
	a.completeEntry(t, true)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m2"})
	a.mergeAccounts11(t, "m1", "m2")
	before := a.policyWrites11(t)
	out, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	if out != nil || !errors.Is(err, roles.ErrForbidden) || a.policyWrites11(t) != before {
		t.Fatal("合并后仍允许核准自己准备的规则", err)
	}
}

// lockDraft11 同一营业组织、公司和账套的锁期，起始日期与启用时刻分开存放。
func lockDraft11(t *testing.T, a *approvalEnv) directory.PolicyCommand {
	t.Helper()
	q := configDraft11(t, a)
	body, err := json.Marshal(object{"schemaVersion": 1, "subtype": "LOCK", "companyKey": "co1", "bookScope": []int64{a.book.ID},
		"orgScope": []int64{4001}, "zone": a.book.TimeZone, "business": "PER", "basis": "lock-basis",
		"businessCode": "PER", "activatedAt": "2028-01-02T00:00:00Z"})
	ensure(t, err)
	q.Draft.Kind, q.Draft.Key, q.Draft.Spec = "APPROVAL", "period-lock", body
	return q
}

// TestPER0011RealImpact 同一规则在真实权限下先证可发布，再比较准备以后新增的未建档登记。
func TestPER0011RealImpact(t *testing.T) {
	t.Run("无预约", func(t *testing.T) {
		a := ruleOffice11(t)
		id := configConfirmed11(t, a, configActor11(t, a.reader), configActor11(t, a.checker), lockDraft11(t, a), 0)
		row := a.db.Client.HcmPerPeriodLock.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
		if row.PolicyID != id || row.BookID != a.book.ID || row.BusinessCode != "PER" {
			t.Fatal("锁期未按原配置核准")
		}
	})
	t.Run("准备后登记", pendingLock11)
}

// pendingLock11 验证准备后产生的未建档登记会阻止核准，只有准备原件且没有锁期副作用。
func pendingLock11(t *testing.T) {
	a := ruleOffice11(t)
	receipt, err := configActor11(t, a.reader).ConfigurePolicy(t.Context(), lockDraft11(t, a))
	ensure(t, err)
	a.completeEntry(t, true)
	docket0015(t, a, "entry", "registration")
	before := a.policyWrites11(t)
	q := policyDecision11(t, a, receipt.ID, 0)
	out, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	// 新占用冲突必须使整笔决定回滚。
	if out != nil || !errors.Is(err, directory.ErrConflict) || a.policyWrites11(t) != before {
		t.Fatal("对在途登记的核对不完整", err)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if a.db.Client.HcmPerPolicy.GetX(ctx, receipt.ID).State != "REQUESTED" {
		t.Fatal("失败仍改变待核原件")
	}
}

// TestPER0011WarningError 只令资格计算所需的自然人名单读取失败，不能静默核准或写入空提示。
func TestPER0011WarningError(t *testing.T) {
	a := ruleOffice11(t)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m2"})
	checker := configActor11(t, a.checker)
	before := a.policyWrites11(t)
	failed := failPolicyRoster11(a)
	out, err := checker.ConfigurePolicy(t.Context(), q)
	if !failed.Load() || out != nil || !errors.Is(err, roles.ErrForbidden) || a.policyWrites11(t) != before {
		t.Fatal("提示所需的归并关系读取失败仍可核准", err)
	}
	// 恢复原依据后同号可重试且只记当次真实提示。
	out, err = checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, out, `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
}

// failPolicyRoster11 只对按企业读取审批归并链的那一次查询注入错误，不替换核验回调或授权数据。
func failPolicyRoster11(a *approvalEnv) *atomic.Bool {
	var failed atomic.Bool
	a.db.Client.HcmPerPerson.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			x := entgo.QueryFromContext(c)
			if x != nil && x.Op == entgo.OpQueryAll && slices.Equal(x.Fields, []string{hcmperperson.FieldID, hcmperperson.FieldPersonKey, hcmperperson.FieldCanonicalID, hcmperperson.FieldState}) && !failed.Swap(true) {
				return nil, errors.New("合成名单暂不可读")
			}
			return next.Query(c, q)
		})
	}))
	return &failed
}
