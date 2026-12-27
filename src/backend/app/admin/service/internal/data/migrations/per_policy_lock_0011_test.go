// 两个连接按相反顺序提交组织预约与发单，锁后必须用已提交的最新事实再作决定。
package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0011LockEveryRevision 先被拒的历史版本也必须被锁定，缺失的新号由企业控制行保护。
func TestPER0011LockEveryRevision(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, template11(1))
	a.Decline = true
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, template11(2))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	_, err = person11(2).Decide(o.ctx, tx, b)
	if err != nil {
		checkOK(t, tx.Rollback())
		t.Fatal(err)
	}
	// 另一连接不能更新已经被拒绝的历史版或本企业的保护行。
	policyCheck9{t, o.db}.expectState(`SELECT id FROM hcm_per_policy WHERE id=$1 FOR NO KEY UPDATE NOWAIT`, "55P03", a.ID)
	policyCheck9{t, o.db}.expectState(`SELECT tenant_id FROM hcm_tenant_guard WHERE tenant_id=$1 FOR UPDATE NOWAIT`, "55P03", 1)
	checkOK(t, tx.Commit())
}

// TestPER0011IssueOrder 发单提交后组织变更必须看到未建档单据，组织预约先提交则停止发单。
func TestPER0011IssueOrder(t *testing.T) {
	for _, first := range []bool{true, false} {
		t.Run(map[bool]string{true: "发单先", false: "预约先"}[first], func(t *testing.T) {
			o := setup11(t)
			seed0004Memberships(t, o.db)
			d := o.draft11(t, template11(1))
			checkOK(t, o.decide11(t, 2, d))
			o.race11(t, first)
			// 只有先取得企业锁的一方生效，不允许同时成功或同时丢失。
			requireRollbackRows9(t, o.db, `SELECT ((SELECT count(*) FROM hcm_per_docket)=1)=$1
 AND (SELECT valid_until IS NULL FROM hcm_book_org WHERE org_id=12)=$1`, first)
		})
	}
}

// race11 先在首个事务完成写入，在另一连接确实等待同一企业锁后才释放它。
func (o office11) race11(t *testing.T, issue bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(o.ctx, 8*time.Second)
	defer cancel()
	first, err := o.client.Tx(ctx)
	checkOK(t, err)
	if err = o.issueOrMove(ctx, first, issue); err != nil {
		checkOK(t, first.Rollback())
		t.Fatal(err)
	}
	o.waitSecond(t, ctx, first, !issue)
}

// waitSecond 只在第二笔确认等待后才释放第一笔。
func (o office11) waitSecond(t *testing.T, ctx context.Context, first *ent.Tx, issue bool) {
	t.Helper()
	second, err := o.client.Tx(ctx)
	checkOK(t, err)
	done := make(chan error, 1)
	go func() { done <- o.issueOrMove(ctx, second, issue) }()
	// 只等本临时模式对应的保护行，绝不根据固定睡眠推测次序。
	waited := o.blocked11(ctx)
	checkOK(t, first.Commit())
	err = <-done
	checkOK(t, second.Rollback())
	if !waited || !errors.Is(err, roles.ErrConflict) && !errors.Is(err, directory.ErrConflict) {
		t.Fatalf("未等锁或锁后未拒绝，等待 %v，错误 %v", waited, err)
	}
}

// blocked11 等待的是本模式中真实阻塞的会话，仅使用本测试连接。
func (o office11) blocked11(ctx context.Context) bool {
	for ctx.Err() == nil {
		var waiting bool
		err := o.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_locks l
 WHERE l.relation='hcm_tenant_guard'::regclass AND cardinality(pg_blocking_pids(l.pid))>0)`).Scan(&waiting)
		if err != nil || waiting {
			return waiting
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// issueOrMove 两个真实账号按共用锁序办理，组织侧复用预览和确认的检查，发单按实际生效日重新择期。
func (o office11) issueOrMove(ctx context.Context, tx *ent.Tx, issue bool) error {
	user := uint32(1)
	if !issue {
		user = 2
	}
	_, err := roles.LockPersonnel(ctx, tx, roles.Actor{TenantID: 1, BookID: 1, UserID: user}, roles.AccountOperation{Write: true})
	if err != nil {
		return err
	}
	// 先写者提交后，后写者必须重查而不能只看开始时的外层快照。
	if issue {
		return issueDocket11(ctx, tx)
	}
	if err = directory.CheckPersonnelChange(ctx, tx, directory.PersonnelChange{Tenant: 1, Units: []int64{12}, Day: "2028-01-02"}); err != nil {
		return err
	}
	return tx.HcmBookOrg.Update().Where(b.TenantID(1), b.OrgID(12)).SetValidUntil(time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(ctx)
}

// issueDocket11 只登记未建档草稿，先核对发单真正适用的模板。
func issueDocket11(ctx context.Context, tx *ent.Tx) error {
	q := perstore.Lookup{Tenant: 1, Book: 1, Store: "12", Day: time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)}
	if _, err := q.PolicyAt(ctx, tx.Client(), perstore.PolicyRead{Kind: "TEMPLATE", Key: "key-ENTRY"}); err != nil {
		return err
	}
	return tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(1).SetRootCaseID(1).SetRevisionID(1).SetKind("ENTRY").
		SetSubjectKey("reg-1").SetCompanyKey("company-a").SetOrgID(12).SetOwnerMember(1).SetOwnerBindingID(1).SetStage("INIT").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).Exec(ctx)
}

// TestPER0011OrgPost 切换前有岗无人仍不能使现有岗位版失效，另一无关岗位可继续使用。
func TestPER0011OrgPost(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, o.post11(t))
	checkOK(t, o.decide11(t, 2, a))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	// 组织调整、原岗与无关岗位分别核对。
	for _, key := range []string{"", "P12", "other"} {
		q := directory.PersonnelChange{Tenant: 1, Units: []int64{12}, Position: key, Day: "2028-02-01"}
		err = directory.CheckPersonnelChange(o.ctx, tx, q)
		if (err == nil) != (key == "other") {
			checkOK(t, tx.Rollback())
			t.Fatalf("岗位 %q 依赖检查错误 %v", key, err)
		}
	}
	checkOK(t, tx.Rollback())
}

// TestPER0011QuotaHistory 门店的旧名册已到期，新预约仍占着原额的一个单位，不能仅据名册放行组织调整。
func TestPER0011QuotaHistory(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, o.post11(t))
	checkOK(t, o.decide11(t, 2, a))
	mustExec(t, o.db, `UPDATE hcm_per_post_version SET valid_until='2028-02-01' WHERE org_id=12`)
	checkOK(t, execPER0004(t, o.db, perInsertSeat, 101, 1, 1, 1, "S12", "Q12", "U1", "O12", "SH12", "1", "HELD", "2028-04-01", nil))
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	err = directory.CheckPersonnelChange(o.ctx, tx, directory.PersonnelChange{Tenant: 1, Units: []int64{12}, Day: "2028-02-01"})
	checkOK(t, tx.Rollback())
	if !errors.Is(err, directory.ErrInUse) {
		t.Fatalf("未来保留没有阻止组织调整，返回 %v", err)
	}
}
