// 以真实企业锁和公司序列竞争末号，独立事务不得超留或提前发号。
package data

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// newApplication 入口均已核清本人在目标公司的完整历史。
func newApplication(id int64, kind string) NumberRequest {
	key := strconv.FormatInt(id, 10)
	return NumberRequest{Zone: "Asia/Shanghai", Lookup: perstore.StaffLookup{TenantID: 1, Company: "J", Root: "person-" + key, Complete: true, Start: "2026-12-24"},
		CaseID: id, Revision: id + 100, AcceptNo: "accept-" + key, Kind: kind, At: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)}
}

// prepareNumbers 只在独立测试模式建立双核后的公司号段。
func prepareNumbers(t *testing.T, maximum int32) *ent.Client {
	t.Helper()
	c := staffDatabase(t)
	if err := startSeries(t, c, testSeries(t, c, "J", maximum)); err != nil {
		t.Fatal(err)
	}
	return c
}

// reserveNumber 按送审事务办理一次。
func reserveNumber(ctx context.Context, c *ent.Client, q NumberRequest) error {
	return staffTransaction(ctx, c, func(tx *ent.Tx) error {
		_, err := ReserveNumber(ctx, tx, q)
		return err
	})
}

// TestPER0031Race 两种入口并发争一个末号，重传和改期沿原修订不重留。
func TestPER0031Race(t *testing.T) {
	c, ctx := prepareNumbers(t, 99998), t.Context()
	requests := []NumberRequest{newApplication(1, "ENTRY"), newApplication(2, "TRANSFER")}
	checkContest(t, c, requests)
	// 两笔受理仅可留下一个未指定具体号码的记录。
	hold, err := c.HcmPerNumberHold.Query().Only(ctx)
	if err != nil || hold.AcceptSeq != 1 || hold.State != "RESERVED" || hold.OwnerID != nil {
		t.Fatal("超留", err)
	}
	// 改期仍使用第一次送审修订。
	winner := requests[hold.CaseID-1]
	winner.Lookup.Start = "2026-12-26"
	if err = reserveNumber(ctx, c, winner); err != nil {
		t.Fatal("改期重复扣减", err)
	}
	assertNotIssued(t, c, 99999)
}

// checkContest 独立事务争末号，后到者必须因为余额不足而失败。
func checkContest(t *testing.T, c *ent.Client, requests []NumberRequest) {
	t.Helper()
	ctx := t.Context()
	results := make(chan error, 2)
	// 两条独立连接同时走送审校验。
	for _, q := range requests {
		go func() { results <- reserveNumber(ctx, c, q) }()
	}
	// 对齐乱序返回的两个结果，不指定谁先到。
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, perstore.ErrNumberOverflow) {
		t.Fatal(first, second)
	}
}

// assertNotIssued 送审只占数量，不写永久号主或推进发号计数器。
func assertNotIssued(t *testing.T, c *ent.Client, next int64) {
	t.Helper()
	if found, err := c.HcmPerStaffOwner.Query().Exist(t.Context()); err != nil || found {
		t.Fatal("提前发号", err)
	}
	if counter, err := c.HcmPerCounter.Query().Only(t.Context()); err != nil || counter.NextValue != next {
		t.Fatal("提前跳号", err)
	}
}

// TestPER0031Return 原单退还一次后换修订重排，改动或结果未明不得退。
func TestPER0031Return(t *testing.T) {
	c, ctx := prepareNumbers(t, 99998), t.Context()
	q := newApplication(7, "TRANSFER")
	if err := reserveNumber(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 流程未结束不得提前归还。
	for _, reason := range []string{"CHANGE", "UNKNOWN", "BLOCKED"} {
		if releaseNumber(ctx, c, q, reason) == nil {
			t.Fatal("错误退还", reason)
		}
	}
	// 按原修订重复撤回须幂等。
	for range 2 {
		if err := releaseNumber(ctx, c, q, "WITHDRAW"); err != nil {
			t.Fatal(err)
		}
	}
	checkResubmit(t, c, q)
}

// checkResubmit 退回修订不复活，重审必须使用新序。
func checkResubmit(t *testing.T, c *ent.Client, q NumberRequest) {
	t.Helper()
	ctx := t.Context()
	if reserveNumber(ctx, c, q) == nil {
		t.Fatal("复活旧修订")
	}
	// 退回后再次送审需换新修订和受理号。
	q.Revision, q.AcceptNo = 200, "resend"
	if err := reserveNumber(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	row, err := c.HcmPerSeries.Query().Only(ctx)
	if err != nil || row.LastSeq != 2 {
		t.Fatal("受理序倒退", err)
	}
}

// releaseNumber 在同一事务释放指定修订的预留。
func releaseNumber(ctx context.Context, c *ent.Client, q NumberRequest, reason string) error {
	return staffTransaction(ctx, c, func(tx *ent.Tx) error { return ReturnNumber(ctx, tx, q, reason) })
}
