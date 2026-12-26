// 交换入职与调入的先后次序，验证序列只按锁内受理顺序分配。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
)

// TestPER0031Order 三类组合都只允许第一笔，前单合法结束后才能再次送审。
func TestPER0031Order(t *testing.T) {
	c := prepareNumbers(t, 99998)
	kinds := [][2]string{{"ENTRY", "ENTRY"}, {"ENTRY", "TRANSFER"}, {"TRANSFER", "ENTRY"}, {"TRANSFER", "TRANSFER"}}
	for i, pair := range kinds {
		// 每次均换新原单、修订和受理号，避免回查旧结果。
		first := newApplication(int64(i*2+1), pair[0])
		second := newApplication(int64(i*2+2), pair[1])
		checkFirstAccepted(t, c, first, second)
	}
	assertNotIssued(t, c, 99999)
}

// checkFirstAccepted 退还后留存已结束记录，复查只看未用毕的本次预留。
func checkFirstAccepted(t *testing.T, c *ent.Client, a, b NumberRequest) {
	t.Helper()
	ctx := t.Context()
	if err := reserveNumber(ctx, c, a); err != nil {
		t.Fatal(err)
	}
	if reserveNumber(ctx, c, b) == nil {
		t.Fatal("后单抢号", a.Kind, b.Kind)
	}
	// 不能通过撤掉先到者来制造有余量的假象。
	h, err := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.EndedAtIsNil()).Only(ctx)
	if err != nil || h.CaseID != a.CaseID || h.State != "RESERVED" {
		t.Fatal("先受理者未获留", err)
	}
	if err = releaseNumber(ctx, c, a, "RETURN"); err != nil {
		t.Fatal(err)
	}
}

// TestPER0031IssueRace 同一批准修订重复办理，两个请求只取得一个永久号主。
func TestPER0031IssueRace(t *testing.T) {
	c := prepareNumbers(t, 0)
	x := pendingIssue(t, c)
	outcomes := make(chan NumberOutcome, 2)
	errs := make(chan error, 2)
	// 两条事务同时发号，迟到的一方必须回读。
	for range 2 {
		go func() {
			got, err := issueNumber(t, c, x, nil)
			outcomes <- got
			errs <- err
		}()
	}
	checkIssueRace(t, c, outcomes, errs)
}

// checkIssueRace 排除两个请求都失败或先后拿到两个号的情况。
func checkIssueRace(t *testing.T, c *ent.Client, outcomes <-chan NumberOutcome, errs <-chan error) {
	t.Helper()
	err1, err2 := <-errs, <-errs
	one, two := <-outcomes, <-outcomes
	if err1 != nil || err2 != nil || one.Number != "J00001" || one != two {
		t.Fatal(one, two, err1, err2)
	}
	// 核实实际落库数量和计数器，不能只相信两个返回值。
	owner, err := c.HcmPerStaffOwner.Query().Only(t.Context())
	if err != nil || owner.ID != one.OwnerID {
		t.Fatal("号主重复", err)
	}
	next, err := c.HcmPerCounter.Query().Only(t.Context())
	if err != nil || next.NextValue != 2 {
		t.Fatal("重复进位", err)
	}
}
