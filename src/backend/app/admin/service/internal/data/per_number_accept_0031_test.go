// 受理时刻由数据库在锁内读取，旧申请只恢复真实受理凭据。
package data

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0031AcceptedAt 同一时刻请求按反向受理号进入企业锁，不用受理号排序新申请。
func TestPER0031AcceptedAt(t *testing.T) {
	c := prepareNumbers(t, 42)
	a, b := newApplication(2, "TRANSFER"), newApplication(1, "ENTRY")
	for _, q := range []NumberRequest{a, b, a} {
		if err := reserveNumber(t.Context(), c, q); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := c.HcmPerNumberHold.Query().Order(ent.Asc(hcmpernumberhold.FieldAcceptSeq)).All(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal("受理次数不符", err)
	}
	// 受理号字典序相反、请求到达时间并列，仍须锁内取时且重放不改原时刻。
	if rows[0].RevisionID != a.Revision || rows[1].RevisionID != b.Revision || !rows[0].AcceptedAt.Before(rows[1].AcceptedAt) {
		t.Fatal("受理序与数据库受理时刻不一致")
	}
}

// TestPER0031Paused 碰撞时只升号段代次，所有旧代未结束预留一起明确转等待。
func TestPER0031Paused(t *testing.T) {
	c := prepareNumbers(t, 42)
	x := pendingIssue(t, c)
	if err := reserveNumber(t.Context(), c, newApplication(3, "ENTRY")); err != nil {
		t.Fatal(err)
	}
	legacyOwner(t, c, "J00043")
	got, err := issueNumber(t, c, x, nil)
	if err != nil || !got.Frozen {
		t.Fatal("未按预期冻结", err)
	}
	// 不能伪装成本代已核资格。
	n, err := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.Generation(1), hcmpernumberhold.State("WAITING"), hcmpernumberhold.EndedAtIsNil()).Count(t.Context())
	if err != nil || n != 2 {
		t.Fatal("旧代仍在占用可发位置", n, err)
	}
}

// TestPER0031OccupiedSequence 旧单受理序不能挪用已结束的行，不能返回数据库唯一键错误。
func TestPER0031OccupiedSequence(t *testing.T) {
	c := prepareNumbers(t, 42)
	first := newApplication(1, "ENTRY")
	if err := reserveNumber(t.Context(), c, first); err != nil {
		t.Fatal(err)
	}
	if err := releaseNumber(t.Context(), c, first, "RETURN"); err != nil {
		t.Fatal(err)
	}
	freezeForReview(t, c)
	// 另一笔旧单错误地使用了原受理序。
	v := oldNumber(newApplication(2, "TRANSFER"), 1)
	q := reviewedNumbers(t, c, 48, []perstore.NumberCandidate{v})
	if _, err := recheckNumbers(t, c, q); !errors.Is(err, perstore.ErrSeriesChanged) {
		t.Fatal("未按业务冲突拦住占序", err)
	}
}

// reviewPending 从库内真实受理证据重建，核准时刻晚于送审。
func reviewPending(t *testing.T, c *ent.Client, x NumberExecution) NumberRecheck {
	t.Helper()
	row, err := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(x.Request.Revision)).Only(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	candidate := oldNumber(x.Request, row.AcceptSeq)
	candidate.At = row.AcceptedAt
	q := reviewedNumbers(t, c, 48, []perstore.NumberCandidate{candidate})
	if !q.Approval.CheckedAt.After(row.AcceptedAt) {
		q.Approval.CheckedAt = row.AcceptedAt.Add(time.Hour)
	}
	return q
}

// TestPER0031ReviewRace 两位核准同时重核一代，只能一笔恢复，后到者不能再改原预留。
func TestPER0031ReviewRace(t *testing.T) {
	c := prepareNumbers(t, 42)
	x := pendingIssue(t, c)
	freezeForReview(t, c)
	a := reviewPending(t, c, x)
	b := a
	b.Approval.Revision++
	done := make(chan error, 2)
	// 两个独立事务使用同一批受理证据。
	for _, v := range []NumberRecheck{a, b} {
		go func() { _, err := recheckNumbers(t, c, v); done <- err }()
	}
	if one, two := <-done, <-done; (one == nil) == (two == nil) {
		t.Fatal("重核胜者不唯一", one, two)
	}
	h, err := c.HcmPerNumberHold.Query().Only(t.Context())
	if err != nil || h.Generation != 2 || h.State != "RESERVED" || h.AcceptSeq != 1 {
		t.Fatal("重复重建", err)
	}
}

// TestPER0031LegacyOrder 旧单原时刻与原序矛盾时保持冻结，不能自行换序。
func TestPER0031LegacyOrder(t *testing.T) {
	c := prepareNumbers(t, 42)
	freezeForReview(t, c)
	first, next := oldNumber(newApplication(2, "ENTRY"), 1), oldNumber(newApplication(1, "ENTRY"), 2)
	for _, offset := range []time.Duration{0, -time.Minute} {
		next.At = first.At.Add(offset)
		q := reviewedNumbers(t, c, 48, []perstore.NumberCandidate{first, next})
		if _, err := recheckNumbers(t, c, q); !errors.Is(err, perstore.ErrSeriesChanged) {
			t.Fatal("放过存量受理冲突", offset, err)
		}
	}
	// 两次核查都必须回滚，不得生成预留。
	if any, err := c.HcmPerNumberHold.Query().Exist(t.Context()); err != nil || any {
		t.Fatal("擅自补写旧单", err)
	}
}

// freezeForReview 模拟补录后须重核历史上界。
func freezeForReview(t *testing.T, c *ent.Client) {
	t.Helper()
	claim := archiveClaim()
	claim.Number = "J00048"
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
}
