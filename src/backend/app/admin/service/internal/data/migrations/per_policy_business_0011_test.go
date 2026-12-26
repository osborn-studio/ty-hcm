// 政策业务走企业事务和 0011 实际约束，拒绝后重读同一企业的规则与序列。
package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// office11 只在合成模式内使用两名自然人和一个已生效的组织。
type office11 struct {
	db     *sql.DB         // 只读核对实际提交结果。
	client *ent.Client     // 与生产相同的 Ent 驱动。
	ctx    context.Context // 临时模式内系统读取。
}

// setup11 先安装已登记保护，再从授权账套发起配置。
func setup11(t *testing.T) office11 {
	t.Helper()
	db := perRevisionDB(t)
	mustExec(t, db, `UPDATE hcm_book SET status='ENABLED' WHERE tenant_id=1 AND id=1`)
	mustExec(t, db, orgRevision+`(1,12,'STORE','乙店','B','ON','2028-01-01',NULL,'2028-01-01 00:00Z','unit-12',1,'approved')`)
	mustExec(t, db, `INSERT INTO hcm_book_org(tenant_id,book_id,org_id,business,purpose,valid_from,evidence)
 VALUES (1,1,12,'HR','PRIMARY','2028-01-01 00:00Z','checked')`)
	checkOK(t, applyPERGuard(t.Context(), db))
	return office11{db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))), viewer.NewSystemViewerContext(t.Context())}
}

// person11 业务命令从当前会话取真实绑定，不从草稿取核对人。
func person11(id int64) perstore.PolicySession {
	return perstore.PolicySession{Tenant: 1, Book: 1, User: id, Binding: id, Permit: allowPolicy11, Now: time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)}
}

// number11 使用永久号，起始值为零表示沿用已锁定的水位。
func number11(rev int64, day string, width, start int) perstore.PolicyDraft {
	body := fmt.Sprintf(`{"schemaVersion":1,"subtype":"PERSON","companyKey":"company-a","bookScope":[1],
 "orgScope":[12],"zone":"UTC","business":"PER","basis":"basis-a","seriesKey":"person-no-1","prefix":"P",
 "width":%d,"start":%d,"maxEvidence":"max-a"}`, width, start)
	return perstore.PolicyDraft{Kind: "NUMBER", Key: "person-no-1", Revision: rev, From: day, Proof: "approved", Spec: []byte(body)}
}

// draft11 每次起草独立提交，核准人在新事务读取原始版本。
func (o office11) draft11(t *testing.T, d perstore.PolicyDraft) perstore.PolicyDecision {
	t.Helper()
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	v, err := person11(1).Draft(o.ctx, tx, d)
	if err != nil {
		checkOK(t, tx.Rollback())
		t.Fatal(err)
	}
	checkOK(t, tx.Commit())
	// 待核记录只能带准备人，不能预填核准事件。
	if v.State != "REQUESTED" || v.CheckerBindingID != nil || v.MakerBindingID == nil || *v.MakerBindingID != 1 {
		t.Fatal("待核状态不符")
	}
	return perstore.PolicyDecision{Kind: v.Kind, Key: v.PolicyKey, ID: v.ID, Revision: v.RevisionNo, Version: v.Version, Digest: v.Digest}
}

// decide11 任一步出错都回滚原事务，包括已经收口后才发现的关联错误。
func (o office11) decide11(t *testing.T, who int64, d perstore.PolicyDecision) error {
	t.Helper()
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(who)
	s.Impact = directory.PolicyDependencies(o.ctx, tx, s.Tenant)
	if _, err = s.Decide(o.ctx, tx, d); err != nil {
		checkOK(t, tx.Rollback())
		return err
	}
	return tx.Commit()
}

// reject11 明确验证未写入任何部分结果。
func (o office11) reject11(t *testing.T, who int64, d perstore.PolicyDecision) {
	t.Helper()
	before := captureTrial8(t, o.db)
	if o.decide11(t, who, d) == nil || len(PERDrift(before, captureTrial8(t, o.db))) != 0 {
		t.Fatal("非法决定生效或拒绝后遗留部分更改")
	}
}

// counter11 真实读取计数器，不能靠返回的版本对象推断已成功改挂。
func (o office11) counter11(t *testing.T, id, value int64) {
	t.Helper()
	requireRollbackRows9(t, o.db, `SELECT count(*)=1 FROM hcm_per_counter WHERE tenant_id=1
 AND series_key='person-no-1' AND policy_id=$1 AND next_value=$2`, id, value)
}

// TestPER0011NumberRelease 同人复核和旧回执均拒绝，正常换版原摘要保留。
func TestPER0011NumberRelease(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, number11(1, "2028-01-01", 6, 37))
	o.reject11(t, 1, a)
	checkOK(t, o.decide11(t, 2, a))
	o.counter11(t, a.ID, 37)
	o.reject11(t, 2, a)
	// 后继核对不能更改已冻结的摘要。
	b := o.draft11(t, number11(2, "2028-02-01", 5, 0))
	b.Previous = a.ID
	checkOK(t, o.decide11(t, 2, b))
	o.counter11(t, b.ID, 37)
	requireRollbackRows9(t, o.db, `SELECT digest=$1 AND closed_by=$2 AND valid_until='2028-02-01'
 AND checker_binding_id=2 AND state='CONFIRMED' FROM hcm_per_policy WHERE id=$3`, a.Digest, b.ID, a.ID)
	checkOK(t, Apply(t.Context(), o.db))
}

// TestPER0011NumberLimits 使用时水位可能已变，按核准锁内重查值判断。
func TestPER0011NumberLimits(t *testing.T) {
	for label, d := range map[string]perstore.PolicyDraft{
		"上调": number11(2, "2028-02-01", 5, 300), "回退": number11(2, "2028-02-01", 5, 105),
		"位数不足": number11(2, "2028-02-01", 2, 0), "采用后同日作废": number11(2, "2028-01-01", 5, 300),
	} {
		t.Run(label, func(t *testing.T) { checkLimit11(t, d, label == "上调") })
	}
}

// checkLimit11 在制单和核准两笔事务之间推进水位。
func checkLimit11(t *testing.T, d perstore.PolicyDraft, raise bool) {
	t.Helper()
	o := setup11(t)
	a := o.draft11(t, number11(1, "2028-01-01", 5, 90))
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, d)
	b.Previous, b.Void = a.ID, d.From == "2028-01-01"
	// 在待核期间继续发号，不能用制单时的旧值覆盖。
	mustExec(t, o.db, `UPDATE hcm_per_counter SET next_value=106 WHERE tenant_id=1`)
	if raise {
		checkOK(t, o.decide11(t, 2, b))
		o.counter11(t, b.ID, 300)
		return
	}
	o.reject11(t, 2, b)
	o.counter11(t, a.ID, 106)
}
