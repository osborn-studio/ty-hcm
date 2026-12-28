// 用真实登录、企业锁、经办人与核准人完成原仓储回调之外的交叉核查。
package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	entgo "entgo.io/ent"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperiodlock"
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
	return lockCodeDraft11(t, a, "PER")
}

// lockCodeDraft11 保持核准范围和实际生效时刻不变，只替换被锁业务。
func lockCodeDraft11(t *testing.T, a *approvalEnv, code string) directory.PolicyCommand {
	t.Helper()
	q := configDraft11(t, a)
	body, err := json.Marshal(object{"schemaVersion": 1, "subtype": "LOCK", "companyKey": "co1", "bookScope": []int64{a.book.ID},
		"orgScope": []int64{4001}, "zone": a.book.TimeZone, "business": "PER", "basis": "lock-basis",
		"businessCode": code, "activatedAt": "2028-01-02T00:00:00Z"})
	ensure(t, err)
	q.Draft.Kind, q.Draft.Key, q.Draft.Spec = "APPROVAL", "period-lock", body
	return q
}

// TestPER0011LockBusiness 非法业务在准备时拒绝，合法业务经独立核准后原样发布。
func TestPER0011LockBusiness(t *testing.T) {
	a := ruleOffice11(t)
	maker, checker := configActor11(t, a.reader), configActor11(t, a.checker)
	for _, code := range []string{"", "OFFBOARD", "TERM", "SECONDMENT", "PER_EXIT", "PER_TERM", "exit", "Move", " MOVE", "EXIT ", "EN TRY"} {
		t.Run("拒绝/"+code, func(t *testing.T) { a.rejectLockCode11(t, maker, code) })
	}
	// 每把锁独立签发，防止同一稳定键的续版校验干扰业务码判定。
	for _, code := range []string{"PER", "ENTRY", "EXIT", "TRANSFER", "MOVE"} {
		t.Run("核准/"+code, func(t *testing.T) {
			q := lockCodeDraft11(t, a, code)
			q.Draft.Key += "-" + code
			id := a.confirmDraft11(t, maker, checker, q)
			lock := a.db.Client.HcmPerPeriodLock.Query().Where(hcmperperiodlock.PolicyID(id)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
			if lock.BusinessCode != code {
				t.Fatalf("业务码从 %q 变为 %q", code, lock.BusinessCode)
			}
		})
	}
}

// rejectLockCode11 独立请求和原件键排除重放及同键冲突，八项账面均不能改变。
func (a *approvalEnv) rejectLockCode11(t *testing.T, maker directory.SelfAccess, code string) {
	t.Helper()
	q := lockCodeDraft11(t, a, code)
	q.Draft.Key += "-" + q.Request
	before := a.policyWrites11(t)
	out, err := maker.ConfigurePolicy(t.Context(), q)
	// 不得先受理无效配置再留给核准人处理。
	after := a.policyWrites11(t)
	if !errors.Is(err, roles.ErrInvalid) || out != nil || after != before {
		t.Fatalf("非法业务码 %q 未在写入前拒绝，错误 %v，账面 %v 变为 %v", code, err, before, after)
	}
}

// TestPER0011LegacyLockDecision 旧版已受理的未知码待核件也不得获准发布。
func TestPER0011LegacyLockDecision(t *testing.T) {
	a := ruleOffice11(t)
	checker := configActor11(t, a.checker)
	old := a.legacyLockDraft11(t)
	q := policyDecision11(t, a, old.ID, 0)
	before := a.policyWrites11(t)
	out, err := checker.ConfigurePolicy(t.Context(), q)
	// 既不能签发锁，也不能把旧稿改成已核或已驳回。
	got := a.db.Client.HcmPerPolicy.GetX(viewer.NewSystemViewerContext(t.Context()), old.ID)
	if !errors.Is(err, roles.ErrInvalid) || out != nil || a.policyWrites11(t) != before ||
		got.State != "REQUESTED" || got.Version != old.Version || got.Digest != old.Digest || got.CheckerBindingID != nil || got.DecisionAt != nil {
		t.Fatal("非法旧锁期获准发布或改写原稿", err, got.State)
	}
}

// legacyLockDraft11 以持有配置准备权的真实绑定构造旧版存下的锁期原件。
func (a *approvalEnv) legacyLockDraft11(t *testing.T) *ent.HcmPerPolicy {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	maker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.config_load")).OnlyX(ctx)
	d := lockCodeDraft11(t, a, "OFFBOARD").Draft
	from, err := time.Parse(time.DateOnly, d.From)
	ensure(t, err)
	// 按原文生成规范化摘要，避免把摘要错误误认为业务码拒绝。
	var spec object
	ensure(t, json.Unmarshal(d.Spec, &spec))
	raw, digest := digestSpec(t, spec)
	return db.HcmPerPolicy.Create().SetTenantID(a.book.TenantID).SetKind(d.Kind).SetPolicyKey(d.Key).SetRevisionNo(d.Revision).
		SetValidFrom(from).SetApprovalRef(d.Proof).SetSpec(raw).SetDigest(digest).SetState("REQUESTED").SetMakerBindingID(maker.BindingID).SaveX(ctx)
}

// TestPER0011RealImpact 同一规则在真实权限下先证可发布，再比较准备以后新增的未建档登记。
func TestPER0011RealImpact(t *testing.T) {
	t.Run("无预约", func(t *testing.T) {
		a := ruleOffice11(t)
		id := a.confirmDraft11(t, configActor11(t, a.reader), configActor11(t, a.checker), lockDraft11(t, a))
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

// TestPER0011WarningError 独立性与替补人数均依赖归并链，任何一次读取失败都不能核准。
func TestPER0011WarningError(t *testing.T) {
	t.Run("命令准入", func(t *testing.T) { checkRosterFailure11(t, 1) })
	t.Run("决定复核", func(t *testing.T) { checkRosterFailure11(t, 2) })
	t.Run("审批资格", func(t *testing.T) { checkRosterFailure11(t, 3) })
}

// checkRosterFailure11 独立性检查透传读取错误，资格回调失败则按无权拒绝。
func checkRosterFailure11(t *testing.T, at int32) {
	a := ruleOffice11(t)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m2"})
	checker := configActor11(t, a.checker)
	before := a.policyWrites11(t)
	fault := errors.New("合成名单暂不可读")
	reads := failPolicyRoster11(a, at, fault)
	want := fault
	if at == 3 {
		want = roles.ErrForbidden
	}
	// 拒绝须发生在指定环节，且原件仍可按原号办理。
	out, err := checker.ConfigurePolicy(t.Context(), q)
	row := a.db.Client.HcmPerPolicy.GetX(viewer.NewSystemViewerContext(t.Context()), q.Decision.ID)
	if reads.Load() != at || out != nil || !errors.Is(err, want) || a.policyWrites11(t) != before || row.State != "REQUESTED" {
		t.Fatal("归并查询失败未按预期拒绝或回滚", reads.Load(), row.State, err)
	}
	// 恢复原依据后同号可重试且只记当次真实提示。
	out, err = checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, out, `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
}

// failPolicyRoster11 对共用归并链查询的指定一次注入故障，不替换核验回调或授权数据。
func failPolicyRoster11(a *approvalEnv, at int32, fault error) *atomic.Int32 {
	var reads atomic.Int32
	fields := []string{hcmperperson.FieldID, hcmperperson.FieldPersonKey, hcmperperson.FieldCanonicalID, hcmperperson.FieldState}
	a.db.Client.HcmPerPerson.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			x := entgo.QueryFromContext(c)
			if x != nil && x.Op == entgo.OpQueryAll && slices.Equal(x.Fields, fields) && reads.Add(1) == at {
				return nil, fault
			}
			return next.Query(c, q)
		})
	}))
	return &reads
}
