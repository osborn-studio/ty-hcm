// P36、P37、P99 和原第 9 条在同一企业的独立事务中实发、认领和回读公司工号。
package data

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// accepted0030 送审只取得新号资格，取号留在实际办理事务。
func accepted0030(t *testing.T, c *ent.Client, q NumberRequest) NumberExecution {
	t.Helper()
	if err := reserveNumber(t.Context(), c, q); err != nil {
		t.Fatal("未受理", err)
	}
	return NumberExecution{Request: q, ApprovedRoot: q.Lookup.Root, Phase: "EXECUTING", Proof: "approved"}
}

// issued0030 核对首发、回执未知后的回读和数据库中不可接管的原号主。
func issued0030(t *testing.T, c *ent.Client, q NumberRequest, want string) {
	t.Helper()
	x := accepted0030(t, c, q)
	issued, err := issueNumber(t, c, x, nil)
	if err != nil || issued.Number != want || issued.OwnerID <= 0 {
		t.Fatal("公司实发号不符", issued, err)
	}
	// 客户端没收到成功结果，只能找回该公司的同一号码。
	x.Phase = "UNKNOWN"
	replay, err := issueNumber(t, c, x, nil)
	owner := c.HcmPerStaffOwner.GetX(t.Context(), issued.OwnerID)
	if err != nil || replay != issued || owner.CompanyKey != q.Lookup.Company || owner.SubjectKey != q.Lookup.Root || owner.StaffNo != want {
		t.Fatal("回查丢失公司或归属", err)
	}
}

// TestPER0030CompanySeries 两家新公司分别从 1 起步，同公司两个不同人并发入职接续 2 和 3。
func TestPER0030CompanySeries(t *testing.T) {
	c := prepareNumbers(t, 0)
	if err := startSeries(t, c, testSeries(t, c, "Y", 0)); err != nil {
		t.Fatal(err)
	}
	// 既有人员的永久号不能被公司工号或计数器覆盖。
	seedStaffIdentity(t, c, 13, "Z")
	j, y := newApplication(1, "ENTRY"), newApplication(2, "ENTRY")
	j.Lookup.Root, y.Lookup.Root, y.Lookup.Company = "worker", "other", "Y"
	issued0030(t, c, j, "J00001")
	issued0030(t, c, y, "Y00001")
	concurrent0030(t, c)
	p := c.HcmPerPerson.GetX(t.Context(), 11)
	if p.PersonNo != "0011" || p.PersonKey != "worker" || c.HcmPerStaffOwner.Query().CountX(t.Context()) != 4 {
		t.Fatal("发号改变了永久编号或重复发号")
	}
}

// concurrent0030 不指定谁先取得企业锁，断言两个申请均取号且不跳号。
func concurrent0030(t *testing.T, c *ent.Client) {
	t.Helper()
	a, b := accepted0030(t, c, newApplication(3, "ENTRY")), accepted0030(t, c, newApplication(4, "ENTRY"))
	type result struct {
		out NumberOutcome // 办理结果。
		err error         // 实际错误。
	}
	done := make(chan result, 2)
	for _, x := range []NumberExecution{a, b} {
		go func() { out, err := issueNumber(t, c, x, nil); done <- result{out, err} }()
	}
	// 两人各得一号，永久号主不同。
	one, two := <-done, <-done
	seen := map[string]bool{one.out.Number: true, two.out.Number: true}
	if one.err != nil || two.err != nil || one.out.OwnerID == two.out.OwnerID || !seen["J00002"] || !seen["J00003"] {
		t.Fatal("两笔实际发号未接续", one, two)
	}
}

// TestPER0030ClosedHistory 已离职原册的最大号仍占用，升版复核也只能接排。
func TestPER0030ClosedHistory(t *testing.T) {
	c, ctx := staffDatabase(t), t.Context()
	claim := archiveClaim()
	claim.Number = "J00042"
	if err := tryOwner(ctx, c, claim); err != nil {
		t.Fatal(err)
	}
	if err := startSeries(t, c, testSeries(t, c, "J", 42)); err != nil {
		t.Fatal(err)
	}
	issued0030(t, c, newApplication(1, "ENTRY"), "J00043")
	// 补录与下一号相同的已离职号，先暂停，第二人换版核准后接排。
	claim.Number, claim.Subject, claim.RevisionID = "J00044", "old-44", 22
	if err := tryOwner(ctx, c, claim); err != nil {
		t.Fatal(err)
	}
	renew0030(t, c)
	after := newApplication(2, "ENTRY")
	after.At = after.At.Add(26 * time.Hour)
	issued0030(t, c, after, "J00045")
}

// renew0030 按新政策版核准原公司同一序列，既有计数器不能被重置。
func renew0030(t *testing.T, c *ent.Client) {
	t.Helper()
	ctx, old := t.Context(), c.HcmPerPolicy.Query().OnlyX(t.Context())
	q := reviewedNumbers(t, c, 44, nil)
	// 政策按本地日交接，两个核准版本不重叠。
	q.Approval.CheckedAt = q.Approval.CheckedAt.AddDate(0, 0, 1)
	next := successor0030(t, c, old, q.Approval.CheckedAt)
	q.Approval.Review.Rule.PolicyID = next.ID
	// 复核前不接新号，复核后保留原公司已发记录。
	if reserveNumber(ctx, c, newApplication(2, "ENTRY")) == nil {
		t.Fatal("补录碰撞后未停发")
	}
	if _, err := recheckNumbers(t, c, q); err != nil {
		t.Fatal(err)
	}
	row := c.HcmPerCounter.Query().OnlyX(ctx)
	if row.NextValue != 45 || row.PolicyID != next.ID || c.HcmPerSeries.Query().OnlyX(ctx).MaxIssued != 43 {
		t.Fatal("换版后丢失原序列")
	}
}

// TestPER0030ReturnCompany 甲公司原册核准后，到乙首次调入须发新号，调回甲仍用四位原号。
func TestPER0030ReturnCompany(t *testing.T) {
	c, ctx := prepareNumbers(t, 99999), t.Context()
	if err := startSeries(t, c, testSeries(t, c, "Y", 0)); err != nil {
		t.Fatal(err)
	}
	q, claim := newApplication(31, "ENTRY"), archiveClaim()
	q.Lookup.Root, q.Lookup.Rehire, q.Lookup.CanRead = claim.Subject, true, true
	if err := reserveNumber(ctx, c, q); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("查不清旧号仍发新号", err)
	}
	// 原册明确且双人核准后，按本人复用。
	q.Lookup.History = claimHistory0030(t, c, claim)
	reuse0030(t, c, q)
	y := newApplication(32, "TRANSFER")
	y.Lookup.Root, y.Lookup.Company, y.Lookup.History = claim.Subject, "Y", q.Lookup.History
	issued0030(t, c, y, "Y00001")
	back := newApplication(33, "TRANSFER")
	back.Lookup = q.Lookup
	reuse0030(t, c, back)
}

// claimHistory0030 原号待核、自己复核和第二人核准分别提交，失败不得残留号主。
func claimHistory0030(t *testing.T, c *ent.Client, claim RosterClaim) []perstore.StaffWork {
	t.Helper()
	ctx := t.Context()
	same := claim
	same.CheckedBy = claim.PreparedBy
	if tryOwner(ctx, c, same) == nil || c.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("同人核对产生原号")
	}
	if err := tryOwner(ctx, c, claim); err != nil {
		t.Fatal(err)
	}
	owner := c.HcmPerStaffOwner.Query().OnlyX(ctx)
	return []perstore.StaffWork{{TenantID: owner.TenantID, Company: owner.CompanyKey, Root: owner.SubjectKey, Number: owner.StaffNo, Period: claim.Period, Confirmed: true}}
}

// reuse0030 只有看得到先前工作和核准改名依据时才可沿用，不消耗另一份新号余额。
func reuse0030(t *testing.T, c *ent.Client, q NumberRequest) {
	t.Helper()
	ctx := t.Context()
	q.Lookup.CanRead = false
	if err := reserveNumber(ctx, c, q); !errors.Is(err, orgfacts.ErrForbidden) {
		t.Fatal("越权查到原号", err)
	}
	q.Lookup.CanRead, q.Lookup.Renamed = true, true
	if err := reserveNumber(ctx, c, q); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("改名缺证仍通过", err)
	}
	// 上层完成改名核对后重提相同修订。
	q.Lookup.NameEvidence = "approved-name"
	var got NumberReservation
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		var err error
		got, err = ReserveNumber(ctx, tx, q)
		return err
	})
	if err != nil || got.Reuse != "0007" || got.HoldID != 0 {
		t.Fatal("沿用错误或挤占新号", got, err)
	}
}

// TestPER0030MergedNumbers 两份永久归属各查回保留档案，返聘按最近一次工作取原主号。
func TestPER0030MergedNumbers(t *testing.T) {
	c := prepareNumbers(t, 99999)
	seedStaffIdentity(t, c, 13, "J")
	old, main := archiveClaim(), archiveClaim()
	old.Subject = "former"
	main.RevisionID, main.Number = 22, "0008"
	main.Period = orgfacts.Period{From: "2023-04-01", Until: "2024-01-01"}
	// 先分别查原号归属，不能用对照表中的当前根覆盖旧主。
	q := newApplication(12, "ENTRY")
	q.Lookup.Root, q.Lookup.Rehire, q.Lookup.CanRead = main.Subject, true, true
	q.Lookup.History = []perstore.StaffWork{readClaim0030(t, c, main), readClaim0030(t, c, old)}
	var got NumberReservation
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		got, err = ReserveNumber(t.Context(), tx, q)
		return err
	})
	if err != nil || got.Reuse != "0008" || got.HoldID != 0 || c.HcmPerStaffOwner.Query().CountX(t.Context()) != 2 {
		t.Fatal("返聘没有保留两份旧号且沿用主号", got, err)
	}
}

// readClaim0030 由持久化旧号回查合并前原主，再按正式归根规则取当前人员。
func readClaim0030(t *testing.T, c *ent.Client, q RosterClaim) perstore.StaffWork {
	t.Helper()
	ctx := t.Context()
	if err := tryOwner(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	owner := c.HcmPerStaffOwner.Query().Where(hcmperstaffowner.TenantID(1), hcmperstaffowner.CompanyKey("J"), hcmperstaffowner.StaffNo(q.Number)).OnlyX(ctx)
	id := staffIdentity{tenant: 1, company: owner.CompanyKey, number: owner.StaffNo, owner: owner.SubjectKey}
	var root *ent.HcmPerPerson
	// 每个号码分别在事务中复核当前根。
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		var err error
		root, err = id.root(ctx, tx)
		return err
	})
	if err != nil || root.ID != 11 || owner.SubjectKey != q.Subject {
		t.Fatal("旧号归根不符", err)
	}
	return perstore.StaffWork{TenantID: 1, Company: owner.CompanyKey, Number: owner.StaffNo, OriginalSubject: owner.SubjectKey, Root: root.PersonKey, Period: q.Period, Confirmed: true}
}

// successor0030 模拟核准换版，原序列只改挂政策，不改下一可发号。
func successor0030(t *testing.T, c *ent.Client, old *ent.HcmPerPolicy, at time.Time) *ent.HcmPerPolicy {
	t.Helper()
	ctx, day := t.Context(), old.ValidFrom.AddDate(0, 0, 1)
	var next *ent.HcmPerPolicy
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		// 初始目录只有一版，先封旧版避免两版交叠，再登记后继和接续原计数器。
		tx.HcmPerPolicy.UpdateOneID(old.ID).SetValidUntil(day).SetClosedBy(old.ID + 1).AddVersion(1).SaveX(ctx)
		next = tx.HcmPerPolicy.Create().SetID(old.ID + 1).SetTenantID(1).SetKind("NUMBER").SetPolicyKey(old.PolicyKey).SetRevisionNo(2).
			SetValidFrom(day).SetSpec(old.Spec).SetDigest(old.Digest).SetApprovalRef("review-2").
			SetMakerBindingID(21).SetCheckerBindingID(23).SetState("CONFIRMED").SetDecisionAt(at).SaveX(ctx)
		counter := tx.HcmPerCounter.Query().OnlyX(ctx)
		return tx.HcmPerCounter.UpdateOneID(counter.ID).SetPolicyID(next.ID).AddVersion(1).Exec(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	return next
}
