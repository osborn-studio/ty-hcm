// 在独立 PostgreSQL 模式核验原册旧号认领，禁止改写首位号主。
package data

import (
	"context"
	"encoding/json"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// staffDatabase 每次只准备一个合成企业。
func staffDatabase(t *testing.T) *ent.Client {
	t.Helper()
	db, err := localdb.OpenTest(t.Context(), os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// 按当前基线装表，后续跨组保护由 0009 另验。
	if err = db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = db.Client.HcmTenantGuard.Create().SetID(1).Exec(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db.Client
}

// staffTransaction 在测试中模拟应用持有的外层事务，失败不得残留部分写入。
func staffTransaction(ctx context.Context, c *ent.Client, apply func(*ent.Tx) error) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	// 失败时一并检查回滚结果。
	if err = apply(tx); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// archiveClaim 模拟原册、旧号、身份和起止日的独立核验结果。
func archiveClaim() RosterClaim {
	return RosterClaim{TenantID: 1, Company: "J", Subject: "worker", Number: "0007", RevisionID: 21, Proof: "roster",
		Period: orgfacts.Period{From: "2022-02-01", Until: "2023-01-01"}, PreparedBy: "hr1", CheckedBy: "hr2", Verified: true}
}

// TestPER0030ClaimProof 缺册、无效日期、自己核实或冒用本人身份不放行。
func TestPER0030ClaimProof(t *testing.T) {
	for _, change := range []func(*RosterClaim){
		func(q *RosterClaim) { q.CheckedBy = q.PreparedBy }, func(q *RosterClaim) { q.Verified = false },
		func(q *RosterClaim) { q.Proof = "" }, func(q *RosterClaim) { q.CheckedBy = q.Subject },
		func(q *RosterClaim) { q.Period.Until = "" }, func(q *RosterClaim) { q.Period.From = q.Period.Until },
	} {
		q := archiveClaim()
		change(&q)
		if q.valid() {
			t.Fatal("原册证据无效仍可认领")
		}
	}
}

// tryOwner 在真实企业锁下认领或回读，不按人员号覆盖归属。
func tryOwner(ctx context.Context, c *ent.Client, q RosterClaim) error {
	return staffTransaction(ctx, c, func(tx *ent.Tx) error {
		if q.valid() {
			if e := seedRosterDecision0030(ctx, tx, q); e != nil {
				return e
			}
		}
		_, err := ClaimRosterOwner(ctx, tx, q)
		return err
	})
}

// TestPER0030ClaimRace 重传认领只落一份，同号在他司仍可追溯。
func TestPER0030ClaimRace(t *testing.T) {
	c, ctx, q := staffDatabase(t), t.Context(), archiveClaim()
	raceClaims(t, c, q)
	if got, err := c.HcmPerStaffOwner.Query().Only(ctx); err != nil || got.StaffNo != "0007" || got.SubjectKey != q.Subject {
		t.Fatal("未保留首位号主", err)
	}
	checkOtherOwner(t, c, q)
}

// raceClaims 在独立事务中并发提交同一原册。
func raceClaims(t *testing.T, c *ent.Client, q RosterClaim) {
	t.Helper()
	ctx := t.Context()
	results := make(chan error, 2)
	// 两事务同时认领同一旧号。
	for range 2 {
		go func() { results <- tryOwner(ctx, c, q) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

// checkOtherOwner 对照同公司和跨公司同号。
func checkOtherOwner(t *testing.T, c *ent.Client, q RosterClaim) {
	t.Helper()
	ctx := t.Context()
	// 另一申请人不能认领同公司同号，其他公司独立。
	q.Subject, q.RevisionID = "other", 22
	if err := tryOwner(ctx, c, q); err == nil {
		t.Fatal("同公司转给他人")
	}
	q.Company = "Y"
	if err := tryOwner(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	if n, err := c.HcmPerStaffOwner.Query().Count(ctx); err != nil || n != 2 {
		t.Fatal("两家公司未分账", n, err)
	}
}

// seedRosterDecision0030 号主仓储只接收已双签的原册，测试不预写认领和认领依据。
func seedRosterDecision0030(ctx context.Context, tx *ent.Tx, q RosterClaim) error {
	if err := lockStaffTenant(ctx, tx, q.TenantID); err != nil {
		return err
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	found, err := tx.HcmPerReview.Query().Where(r.TenantID(q.TenantID), r.Kind("OLD_STAFF"), r.RevisionID(q.RevisionID), r.BasisDigest(sumText(raw))).Exist(ctx)
	if err != nil || found {
		return err
	}
	// 两笔独立核号命令，各自绑定独立人员。
	return tx.HcmPerReview.Create().SetTenantID(q.TenantID).SetBookID(1).SetRevisionID(q.RevisionID).SetSourceKey(q.Company).
		SetBasisDigest(sumText(raw)).SetKind("OLD_STAFF").SetObjectKey(q.Proof).SetState("PASS").SetVerdict("CONFIRMED").SetGeneration(1).
		SetActorKey(q.PreparedBy).SetMemberID(11).SetBindingID(21).SetCommandID(2 * q.RevisionID).
		SetCheckActorKey(q.CheckedBy).SetCheckMemberID(12).SetCheckBindingID(22).SetCheckCommandID(2*q.RevisionID + 1).SetDecidedAt(time.Now()).Exec(ctx)
}

// TestPER0030RosterBinding 未经核准或改动原册日期都不能凭调用参数重建依据。
func TestPER0030RosterBinding(t *testing.T) {
	c, ctx, q := staffDatabase(t), t.Context(), archiveClaim()
	run := func() error {
		return staffTransaction(ctx, c, func(tx *ent.Tx) error { _, err := ClaimRosterOwner(ctx, tx, q); return err })
	}
	if run() == nil || c.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("无独立核对仍可认领")
	}
	if err := tryOwner(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	// 日期变化不得补写第二份依据。
	q.Period.Until = "2024-01-01"
	if run() == nil || c.HcmPerEvidence.Query().CountX(ctx) != 1 {
		t.Fatal("篡改原册期间或重复写依据")
	}
}
