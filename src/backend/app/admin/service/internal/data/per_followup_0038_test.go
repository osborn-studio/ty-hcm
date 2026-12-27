// 对照 0007 在同一事务建立真实工作交接，未形成工作投递时不造空工作。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// dailyRequest 固定原来源和核实身份，工作交接与报到交接共用同一份稳定明细。
func dailyRequest() FollowupRequest {
	return FollowupRequest{
		Source: perstore.FollowupSource{TenantID: 1, Episode: "episode", Origin: "line", Kind: "PAY"},
		BookID: 1, CaseID: 1, RevisionID: 1, Company: "A", Subject: "person", EmploymentID: 31, OwnerMember: 1,
		Period: orgfacts.Period{From: "2028-02-24", Until: "2028-02-25"}, Zone: "Asia/Shanghai", Proof: "proof-1", Target: "payroll",
		Actor: FollowupActor{Member: 1, Binding: 1, Key: "actor", Command: 1}, At: time.Date(2028, 2, 25, 1, 0, 0, 0, time.UTC),
	}
}

// registerDays 由调用方决定事务的提交和回滚。
func registerDays(ctx context.Context, c *ent.Client, q FollowupRequest) ([]int64, error) {
	var ids []int64
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		var err error
		ids, err = RegisterFollowups(ctx, tx, q)
		return err
	})
	return ids, err
}

// TestPER0038Arrival 两天独立受理和重放，未建工作只有报到投递。
func TestPER0038Arrival(t *testing.T) {
	c, q, ctx := followupDatabase(t), dailyRequest(), t.Context()
	q.ArrivalID, q.EmploymentID, q.Period.Until = 51, 0, "2028-02-26"
	ids, err := registerDays(ctx, c, q)
	if err != nil || len(ids) != 2 || ids[0] == ids[1] {
		t.Fatal("报到拆日", ids, err)
	}
	// 相同来源不因重试改变投递键，也不能换载荷。
	again, err := registerDays(ctx, c, q)
	if err != nil || len(again) != 2 || ids[0] != again[0] || ids[1] != again[1] {
		t.Fatal("报到重放", again, err)
	}
	q.Proof = "other"
	if _, err = registerDays(ctx, c, q); err == nil {
		t.Fatal("重传偷换依据")
	}
	checkArrivalDays(t, c, ids)
}

// checkArrivalDays 工作交接不得替代报到事项。
func checkArrivalDays(t *testing.T, c *ent.Client, ids []int64) {
	t.Helper()
	ctx := t.Context()
	if n, err := c.HcmPerHandoff.Query().Count(ctx); err != nil || n != 0 {
		t.Fatal("未建工作造出交接", n, err)
	}
	rows, err := c.HcmPerDelivery.Query().All(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal("漏投或重复", err)
	}
	// 每天一项投递和一份依据。
	checkDeliveryKeys(t, rows, ids)
	if n, err := c.HcmPerEvidence.Query().Count(ctx); err != nil || n != 2 {
		t.Fatal("缺逐日证据", n, err)
	}
}

// checkDeliveryKeys 两次投递都要指向本日版本。
func checkDeliveryKeys(t *testing.T, rows []*ent.HcmPerDelivery, ids []int64) {
	t.Helper()
	for _, row := range rows {
		if row.FollowupID == nil || (*row.FollowupID != ids[0] && *row.FollowupID != ids[1]) {
			t.Fatal("投递指向错误")
		}
		_, key, e := perstore.FollowupKeys(*row.FollowupID)
		if e != nil || row.InstructionKey != key || row.State != "PENDING" {
			t.Fatal("指令不符", e)
		}
	}
}

// TestPER0038Work 交接、事项和投递引用同一持久版本，不能按未确认结果覆盖。
func TestPER0038Work(t *testing.T) {
	c, q, ctx := followupDatabase(t), dailyRequest(), t.Context()
	ids, err := registerDays(ctx, c, q)
	if err != nil || len(ids) != 1 {
		t.Fatal("工作登记失败", err)
	}
	first, err := c.HcmPerFollowup.Query().Where(hcmperfollowup.ID(ids[0])).Only(ctx)
	if err != nil || first.Routing != "WORK" || first.HandoffID == nil || first.Edition != 1 {
		t.Fatal("缺工作交接", err)
	}
	checkFirstWork(t, c, first)
	// 同一来源改变工作或账套均须另核。
	q.EmploymentID = 81
	if _, err = registerDays(ctx, c, q); err == nil {
		t.Fatal("借用其他工作")
	}
}

// checkFirstWork 交接行使用本次版本的 FR 与 PF，绝不能复用旧月件键。
func checkFirstWork(t *testing.T, c *ent.Client, f *ent.HcmPerFollowup) {
	t.Helper()
	src, key, err := perstore.FollowupKeys(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	h, err := c.HcmPerHandoff.Query().Only(t.Context())
	if err != nil || h.ID != *f.HandoffID || h.FollowupID == nil || *h.FollowupID != f.ID || h.Kind != "SETTLEMENT" || h.PeriodKey != "D20280224" {
		t.Fatal("工作交接不完整", err)
	}
	// 工作交接和投递使用相同的稳定指令。
	d, err := c.HcmPerDelivery.Query().Only(t.Context())
	if err != nil || d.InstructionKey != key || h.InstructionKey != key || h.SourceItem != src || h.PriorID != nil || h.FormatCode != "PER_DAY" {
		t.Fatal("两键不一致", err)
	}
}

// TestPER0038Owner 首次登记也须从工作反查真实工作归属和原报到。
func TestPER0038Owner(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	for _, change := range []func(*FollowupRequest){
		func(r *FollowupRequest) { r.Company = "other" }, func(r *FollowupRequest) { r.Source.Episode = "another" },
		func(r *FollowupRequest) { r.Subject = "other" },
	} {
		bad := q
		change(&bad)
		if _, err := registerDays(t.Context(), c, bad); err == nil {
			t.Fatal("未核原工作归属")
		}
	}
}
