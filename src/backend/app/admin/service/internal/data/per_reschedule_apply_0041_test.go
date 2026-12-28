// 在专用 PostgreSQL 隔离模式验证改期的日期差集、锁期复用和落实阶段。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// spanCase 一个日期差集场景及期望的半开区间。
type spanCase struct {
	name   string // 场景
	orig   string // 原有效日
	next   string // 新日
	add    bool   // 是否有新增日段
	rel    bool   // 是否有释放日段
	period string // 期望半开区间
}

// TestPER0041DateSpan 早到只增加原日前的日段，晚到只释放让出的日段，均为左闭右开。
func TestPER0041DateSpan(t *testing.T) {
	for _, c := range spanCases41() {
		checkSpan41(t, c)
	}
}

// spanCases41 覆盖早到、晚到、同日和无效日四类场景。
func spanCases41() []spanCase {
	return []spanCase{
		{"早到", "2026-01-26", "2026-01-24", true, false, "{2026-01-24 2026-01-26}"},
		{"晚到", "2026-01-24", "2026-01-26", false, true, "{2026-01-24 2026-01-26}"},
		{"同日", "2026-01-24", "2026-01-24", false, false, ""},
		{"无效日", "2026-01-24", "2027-02-30", false, false, ""},
	}
}

// checkSpan41 新增与释放互斥，命中的一侧必须给出期望的半开区间。
func checkSpan41(t *testing.T, c spanCase) {
	t.Helper()
	s := DateSpan{Original: c.orig, Next: c.next}
	add, addOK := s.Additions()
	rel, relOK := s.Released()
	// 两个方向不能同时成立。
	if addOK != c.add || relOK != c.rel || addOK && relOK {
		t.Fatalf("%s 增减判定错误 %+v %+v", c.name, add, rel)
	}
	got := add
	if relOK {
		got = rel
	}
	if c.period != "" && fmt.Sprint(got) != c.period {
		t.Fatalf("%s 日段 %v，期望 %s", c.name, got, c.period)
	}
}

// lockSeed 一条公司锁期所需的公司、启用日、撤销时刻及独立核准人。
type lockSeed struct {
	Company string     // 锁定的公司
	From    time.Time  // 启用日
	Revoked *time.Time // 撤销时刻，空表示现行有效
	Checker int64      // 独立核准绑定
}

// lock41 造一条已双签核准并启用的公司锁期，摘要按配置正文计算。
func lock41(t *testing.T, c *ent.Client, s lockSeed) *ent.HcmPerPeriodLock {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	raw, err := json.Marshal(map[string]string{"bookId": "2", "company": s.Company, "business": "PER_ENTRY", "from": s.From.Format(time.DateOnly)})
	if err != nil {
		t.Fatal(err)
	}
	// 政策原号按公司、启用日和撤销状态区分，避免同键重复。
	key := fmt.Sprintf("period-%s-%d-%t", s.Company, s.From.Unix(), s.Revoked != nil)
	p := c.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey(key).SetRevisionNo(1).
		SetApprovalRef("approved-lock").SetValidFrom(s.From).SetSpec(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).
		SetState("CONFIRMED").SetMakerBindingID(9).SetCheckerBindingID(s.Checker).SetDecisionAt(s.From).SaveX(ctx)
	// 锁行本身只取未撤销且已启用的部分。
	return c.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(2).SetCompanyKey(s.Company).SetBusinessCode("PER_ENTRY").
		SetPolicyID(p.ID).SetActivatedAt(s.From).SetProofKey("approved-lock").SetValidFrom(s.From).
		SetValidUntil(s.From.AddDate(0, 0, 2)).SetNillableRevokedAt(s.Revoked).SaveX(ctx)
}

// checker41 另建一名独立核准人，企业内除已锁原经办外仍需第二自然人。
func checker41(t *testing.T, c *ent.Client) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	c.HcmAccountEpoch.Create().SetID(8).ExecX(ctx)
	return c.HcmPersonBinding.Create().SetUserID(8).SetPersonKey("checker").
		SetBoundAt(date41Old.AddDate(-1, 0, 0)).SetEvidenceRef("seed").SaveX(ctx).ID
}

// docket41 在原单号上建立一张待落实的办理稿，阶段由调用方给出。
func docket41(t *testing.T, c *ent.Client, stage string) *ent.HcmPerDocket {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return c.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(11).SetRootCaseID(11).SetRevisionID(1).
		SetKind("ENTRY").SetSubjectKey("subject").SetCompanyKey("合成公司").SetOrgID(1).SetOwnerMember(3).SetOwnerBindingID(9).
		SetStage(stage).SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).
		SetForm([]byte("{}")).SaveX(ctx)
}

// lockEnv 读锁所需的最小环境，避免把企业、账套和原单拆成多个参数。
type lockEnv struct {
	c   *ent.Client       // 隔离库
	ctx context.Context   // 查看器上下文
	d   *ent.HcmPerDocket // 原单办理稿
}

// TestPER0041DateLocks 锁期只取未撤销且已启用的部分，左闭右开且别家公司不计入。
func TestPER0041DateLocks(t *testing.T) {
	e, active, span := seedLocks41(t)
	// 早到的新增日段由原日当天收口，与原日当天开始的锁无交集。
	rows := readLocks41(t, e, span)
	// 只剩一条现行有效的本公司锁，期间按半开表达。
	if len(rows) != 1 || rows[0].ID != active.ID {
		t.Fatalf("锁期集合错误 %+v", rows)
	}
	if _, err := per.BusinessPeriod(span.From, span.Until); err != nil {
		t.Fatal("半开区间不合法", err)
	}
}

// seedLocks41 装入现行、已撤销和别家公司的三条锁，返回应命中的那条和新增日段。
func seedLocks41(t *testing.T) (lockEnv, *ent.HcmPerPeriodLock, orgfacts.Period) {
	t.Helper()
	c, ctx, _ := db41(t)
	e := lockEnv{c: c, ctx: ctx, d: docket41(t, c, DatePending)}
	from, checker := date41New, checker41(t, c)
	active := lock41(t, c, lockSeed{Company: "合成公司", From: from, Checker: checker})
	// 已撤销的锁不再构成阻碍，别家公司的锁与本单无关。
	revoked := from.Add(-time.Hour)
	lock41(t, c, lockSeed{Company: "合成公司", From: from, Revoked: &revoked, Checker: checker})
	other := lock41(t, c, lockSeed{Company: "另一公司", From: from, Checker: checker})
	if other.CompanyKey == active.CompanyKey {
		t.Fatal("夹具公司未区分")
	}
	span, ok := (DateSpan{Original: date41Old.Format(time.DateOnly), Next: from.Format(time.DateOnly)}).Additions()
	if !ok || span.From != from.Format(time.DateOnly) || span.Until != date41Old.Format(time.DateOnly) {
		t.Fatalf("新增日段错误 %+v", span)
	}
	return e, active, span
}

// readLocks41 在真实事务内调用执行时的同一读取函数，失败即回滚。
func readLocks41(t *testing.T, e lockEnv, p orgfacts.Period) []*ent.HcmPerPeriodLock {
	t.Helper()
	tx, err := e.c.Tx(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := ReadDateLocks(e.ctx, tx, e.d, DateLockQuery{Business: "PER_ENTRY", Period: p, At: date41New.Add(time.Hour)})
	if err != nil {
		t.Fatalf("读锁失败 %v", err)
	}
	return rows
}

// TestPER0041ApplyDate 切代成功即进已落实，改期执行对不上只写受阻。
func TestPER0041ApplyDate(t *testing.T) {
	c, ctx, s := db41(t)
	d := docket41(t, c, DatePending)
	got, err := applyIn41(ctx, c, dateApply41(s))
	if err != nil || got.Stage != DateApproved || got.Instruction == nil || got.Instruction.Generation != 2 {
		t.Fatalf("落实失败 %v %+v", err, got)
	}
	// 原单阶段按条件更新到已落实并升版。
	if d = c.HcmPerDocket.GetX(ctx, d.ID); d.Stage != DateApproved || d.Version != 2 {
		t.Fatal("原单阶段未落实", d.Stage, d.Version)
	}
	checkBlocked41(t)
}

// dateApply41 一次合法落实所需的原单范围和指令切换。
func dateApply41(s switch41) DateApply {
	return DateApply{Scope: RescheduleScope{Tenant: 1, Book: 2, Case: 11}, From: DatePending,
		Switch: InstructionSwitch{Tenant: 1, Book: 2, Execution: s.Entry, Amend: s.Amend, Day: s.Day, Basis: strings.Repeat("c", 64)}}
}

// checkBlocked41 改期执行对不上时只写受阻，不封旧代也不立新代。
func checkBlocked41(t *testing.T) {
	t.Helper()
	c, ctx, s := db41(t)
	d := docket41(t, c, DatePending)
	q := dateApply41(s)
	// 未知改期执行属于业务冲突，结果须留受阻回执。
	q.Switch.Amend += 9999
	got, err := applyIn41(ctx, c, q)
	if err != nil || got.Stage != DateBlocked || got.Instruction != nil {
		t.Fatalf("受阻未按约定写入 %v %+v", err, got)
	}
	if d = c.HcmPerDocket.GetX(ctx, d.ID); d.Stage != DateBlocked {
		t.Fatal("受阻阶段未写入", d.Stage)
	}
	if n := c.HcmPerInstruction.Query().Where(hcmperinstruction.Generation(2)).CountX(ctx); n != 0 {
		t.Fatal("受阻写入了新代", n)
	}
}

// applyIn41 在真实事务内落实，失败整笔回滚。
func applyIn41(ctx context.Context, c *ent.Client, q DateApply) (DateApplyResult, error) {
	tx, err := c.Tx(ctx)
	if err != nil {
		return DateApplyResult{}, err
	}
	got, err := ApplyDateSwitch(ctx, tx, q)
	if err != nil {
		// 回滚结果不覆盖真实原因。
		_ = tx.Rollback()
		return DateApplyResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return DateApplyResult{}, err
	}
	return got, nil
}
