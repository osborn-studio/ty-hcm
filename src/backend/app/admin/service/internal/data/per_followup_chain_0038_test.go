// 逐日续办和更正以原关联为准，确认行只读。并发分两个真实事务。
package data

import (
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// mustFollowup 只读取指定单日的结果。
func mustFollowup(t *testing.T, c *ent.Client, q FollowupRequest) *ent.HcmPerFollowup {
	t.Helper()
	ids, err := registerDays(t.Context(), c, q)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	f, err := c.HcmPerFollowup.Get(t.Context(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// alreadySettled 模拟既存的已核结果，只用于 0038 回查前件。
func alreadySettled(t *testing.T, c *ent.Client, id int64) *ent.HcmPerFollowup {
	t.Helper()
	ctx := t.Context()
	f := loadDailyItem(t, c, id)
	var err error
	if err = staffTransaction(ctx, c, func(tx *ent.Tx) error {
		if f.Routing != "MANUAL" {
			if err := confirmedItem(t, tx, f); err != nil {
				return err
			}
		}
		// 先完成原投递，再结清事项。
		return tx.HcmPerFollowup.UpdateOneID(id).SetClosedAt(dailyRequest().At).SetStatus("CLOSED").AddVersion(1).Exec(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	// 保留数据库回写版本作为更正前件。
	return loadDailyItem(t, c, id)
}

// loadDailyItem 校验实际数据库持久版本。
func loadDailyItem(t *testing.T, c *ent.Client, id int64) *ent.HcmPerFollowup {
	t.Helper()
	f, err := c.HcmPerFollowup.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// confirmedItem 工作交接同步回执，不能只改跟进项的状态。
func confirmedItem(t *testing.T, tx *ent.Tx, f *ent.HcmPerFollowup) error {
	t.Helper()
	receipt := "ack-" + strconv.FormatInt(f.ID, 10)
	err := tx.HcmPerDelivery.Update().Where(hcmperdelivery.FollowupID(f.ID)).SetState("SUCCESS").SetReceiptRef(receipt).
		SetReceiptKey(receipt).AddVersion(1).Exec(t.Context())
	if err != nil || f.HandoffID == nil {
		return err
	}
	return tx.HcmPerHandoff.UpdateOneID(*f.HandoffID).SetState("CONFIRMED").SetReceiptRef(receipt).AddVersion(1).Exec(t.Context())
}

// correction 采用同一修订的独立差额，绝不把原结清引用再次交接。
func correction(f *ent.HcmPerFollowup, key string) FollowupRequest {
	q := dailyRequest()
	q.Proof = "proof-" + key
	q.Change = &FollowupChange{Prior: f.ID, Edition: f.Edition, Version: f.Version, Key: key, Difference: "diff-" + key}
	return q
}

// TestPER0038Reopen 24 日已结，25 日未结，只有后一天生成工作交接。
func TestPER0038Reopen(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	q.EmploymentID, q.ArrivalID, q.Target, q.Period.Until = 0, 51, "", "2028-02-26"
	ids, err := registerDays(t.Context(), c, q)
	if err != nil || len(ids) != 2 {
		t.Fatal("人工登记", err)
	}
	alreadySettled(t, c, ids[0])
	// 新工作接回原事项，不依赖原报到行号充当工作号。
	q.EmploymentID, q.ArrivalID, q.Target, q.Proof, q.Resume = 31, 0, "payroll", "only-open", true
	next := mustFollowup(t, c, q)
	if next.Edition != 2 || followupID(next.PriorID) != ids[1] || followupPeriod(next) != "D20280225" {
		t.Fatal("已结日期重新交接")
	}
	h, err := c.HcmPerHandoff.Query().Only(t.Context())
	if err != nil || h.PeriodKey != "D20280225" || h.PriorID != nil {
		t.Fatal("工作未结日错误", err)
	}
}

// TestPER0038Chain 同日两次更正的前件链独立连续，更正凭据重放只回原结果。
func TestPER0038Chain(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	f := mustFollowup(t, c, q)
	if _, err := registerDays(t.Context(), c, correction(f, "first")); err == nil {
		t.Fatal("在途尚未核清就建新指令")
	}
	first := alreadySettled(t, c, f.ID)
	second := mustFollowup(t, c, correction(first, "first"))
	checkLink(t, c, first, second)
	// 已核明第二次结果后才允许第三版。
	second = alreadySettled(t, c, second.ID)
	third := mustFollowup(t, c, correction(second, "second"))
	checkLink(t, c, second, third)
	if got := mustFollowup(t, c, correction(first, "first")); got.ID != second.ID {
		t.Fatal("重复更正覆盖现行版")
	}
	checkChangedProof(t, c, first)
}

// checkChangedProof 同一更正凭据换差额或受理目标都要拒绝。
func checkChangedProof(t *testing.T, c *ent.Client, first *ent.HcmPerFollowup) {
	t.Helper()
	q := correction(first, "first")
	q.Change.Difference = "different"
	if _, err := registerDays(t.Context(), c, q); err == nil {
		t.Fatal("同键换差额")
	}
	q = correction(first, "first")
	q.Target = "wrong"
	if _, err := registerDays(t.Context(), c, q); err == nil {
		t.Fatal("同键换目标")
	}
}

// checkLink 交接指向前一交接真实主键，独立于跟进项主键。
func checkLink(t *testing.T, c *ent.Client, prior, next *ent.HcmPerFollowup) {
	t.Helper()
	if next.Edition != prior.Edition+1 || followupID(next.PriorID) != prior.ID || next.ItemKey != prior.ItemKey || next.CorrectionKey == nil {
		t.Fatal("明细链错误")
	}
	h, err := c.HcmPerHandoff.Get(t.Context(), followupID(next.HandoffID))
	if err != nil || followupID(h.PriorID) != followupID(prior.HandoffID) || h.PayloadRef != "diff-"+*next.CorrectionKey {
		t.Fatal("交接前件或差额错误", err)
	}
	// 必须使用本版的两把独立键。
	source, key, err := perstore.FollowupKeys(next.ID)
	if err != nil || source != h.SourceItem || key != h.InstructionKey {
		t.Fatal("更正复用原键", err)
	}
	old, err := c.HcmPerHandoff.Get(t.Context(), *prior.HandoffID)
	if err != nil || old.State != "CONFIRMED" || old.ReceiptRef == nil {
		t.Fatal("改写已确认结果", err)
	}
}

// TestPER0038Race 两个依据竞争同一确认前件只允许一个获胜。
func TestPER0038Race(t *testing.T) {
	c, q, ctx := followupDatabase(t), dailyRequest(), t.Context()
	first := alreadySettled(t, c, mustFollowup(t, c, q).ID)
	results := make(chan error, 2)
	for _, key := range []string{"change-a", "change-b"} {
		go func() { _, err := registerDays(ctx, c, correction(first, key)); results <- err }()
	}
	// 只允许一个结果且留一个现行版本。
	one, two := <-results, <-results
	if (one == nil) == (two == nil) {
		t.Fatal(one, two)
	}
	active, err := c.HcmPerFollowup.Query().Where(hcmperfollowup.SupersededAtIsNil()).Only(ctx)
	if err != nil || active.Edition != 2 {
		t.Fatal("现行项重复或丢失", err)
	}
	checkLink(t, c, first, active)
}

// TestPER0038CorrectionDigest 未建工作时也须核同一凭据实际交给下游的差额。
func TestPER0038CorrectionDigest(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	q.EmploymentID, q.ArrivalID = 0, 51
	first := alreadySettled(t, c, mustFollowup(t, c, q).ID)
	next := correction(first, "a")
	next.EmploymentID, next.ArrivalID = 0, 51
	f := mustFollowup(t, c, next)
	// 应按本次版本留证，不能都写为第一版。
	checkArrivalDigest(t, c, f, next)
}

// checkArrivalDigest 原凭据不同载荷不能被误认为原结果。
func checkArrivalDigest(t *testing.T, c *ent.Client, f *ent.HcmPerFollowup, q FollowupRequest) {
	t.Helper()
	q.Change.Difference = "replaced"
	if _, err := registerDays(t.Context(), c, q); err == nil {
		t.Fatal("未建工作更正重放换差额")
	}
	// 按实际跟进号逐版核证。
	rows, err := c.HcmPerEvidence.Query().All(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal("逐版凭据不完整", err)
	}
	for _, row := range rows {
		if followupID(row.FollowupID) == f.ID && row.Edition != 2 {
			t.Fatal("证据版次错误")
		}
	}
}
