// 政策签发在原企业锁内复核实际受影响的业务，在办不扩展到无关的雇主、岗位或账套。
package server_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// scopeCase11 同店在核验中的合成入职登记，范围来自原单及当前修订。
type scopeCase11 struct {
	company string // 实际雇主
	post    string // 拟任岗位
	quota   string // 实际占用的额度
	day     string // 预定生效日
}

// TestPER0011CapacityScope 实际核准签发要排除明确无交集的登记，范围不全仍阻止决定。
func TestPER0011CapacityScope(t *testing.T) {
	for _, c := range []struct {
		name  string      // 本次唯一变化
		scope scopeCase11 // 真实业务范围
		block bool        // 预期阻断
	}{
		{"他公司", scopeCase11{"co2", "post1", "quota2", "2028-01-02"}, false},
		{"他岗位", scopeCase11{"co1", "post2", "quota2", "2028-01-02"}, false},
		{"相邻期间", scopeCase11{"co1", "post1", "quota1", "2028-02-01"}, false},
		{"同一范围", scopeCase11{"co1", "post1", "quota1", "2028-01-01"}, true},
		{"岗位不明", scopeCase11{"co1", "", "", "2028-01-02"}, true},
	} {
		t.Run(c.name, func(t *testing.T) { c.scope.capacity11(t, c.block) })
	}
}

// capacity11 原件先准备，在办后登记，真实核准时才会发现。
func (c scopeCase11) capacity11(t *testing.T, block bool) {
	t.Helper()
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	p := a.postForCapacity11(t)
	body := object{"positionKey": p.PositionKey, "postId": p.ID, "quotaKey": p.QuotaKey, "rosterRevision": 1, "limit": 3}
	q := a.publication11(t, "APPROVAL", "CAPACITY", body)
	q.Draft.Until = "2028-02-01"
	id := configTwice11(t, configActor11(t, a.reader), q)
	c.register11(t, a, a.book.ID)
	a.checkScope11(t, id, block)
}

// TestPER0011PolicyBook 他账套同店同雇主的在办不能阻止本账锁期。
func TestPER0011PolicyBook(t *testing.T) {
	a := ruleOffice11(t)
	id := configTwice11(t, configActor11(t, a.reader), lockDraft11(t, a))
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := a.db.Client.HcmBook.Create().SetTenantID(1).SetCode("second").SetName("另账").SetStatus("ENABLED").SetTimeZone(a.book.TimeZone).SaveX(ctx)
	(scopeCase11{"co1", "post1", "quota1", "2028-01-02"}).register11(t, a, b.ID)
	a.checkScope11(t, id, false)
}

// register11 使用同一个经办身份和真实账套关联原单、当前修订和核验登记。
func (c scopeCase11) register11(t *testing.T, a *approvalEnv, book int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	owner := configActor11(t, a.reader).User
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	binding := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(owner.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	root := tx.HcmCase.Create().SetTenantID(1).SetBookID(book).SetObjectKey("registered").SetBusinessCode("PER").SetCompanyKey(c.company).SaveX(ctx)
	// 只有确定的审批资料可作为排除依据。
	day, err := time.Parse(time.DateOnly, c.day)
	ensure(t, err)
	r := tx.HcmRevision.Create().SetTenantID(1).SetBookID(book).SetCaseID(root.ID).SetRevisionNo(root.CurrentNo).SetOwnerMemberID(int64(owner.MembershipID)).
		SetOwnerBindingID(binding.ID).SetFormKey("entry").SetFormVersion("1").SetSubjectKey("4001").SetBusinessDate(day).SetPayload(c.body11(t)).SetApprovalState("DRAFT").SaveX(ctx)
	tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(book).SetCaseID(root.ID).SetRootCaseID(root.ID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey("new-entry").SetCompanyKey(c.company).SetOrgID(4001).SetEffectiveOn(day).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("VERIFY").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).ExecX(ctx)
	ensure(t, tx.Commit())
}

// body11 与真实入职载荷使用相同的原始字段名。
func (c scopeCase11) body11(t *testing.T) []byte {
	t.Helper()
	data := object{"employer_key": c.company, "position_key": c.post, "arrival_date": c.day, "quota_key": c.quota}
	raw, err := json.Marshal(object{"Store": "4001", "Object": "a", "Segment": "new-entry", "Owner": "m1", "Data": data})
	ensure(t, err)
	return raw
}

// checkScope11 拒绝时不改原稿或派生记录，放行时必须核准原准备件。
func (a *approvalEnv) checkScope11(t *testing.T, id int64, block bool) {
	t.Helper()
	before := a.policyWrites11(t)
	out, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), policyDecision11(t, a, id, 0))
	row := a.db.Client.HcmPerPolicy.GetX(viewer.NewSystemViewerContext(t.Context()), id)
	if block {
		if out != nil || !errors.Is(err, directory.ErrConflict) || row.State != "REQUESTED" || a.policyWrites11(t) != before {
			t.Fatal("实际交集或依据不全仍签发", err)
		}
		return
	}
	if err != nil || out == nil || out.ID != id || row.State != "CONFIRMED" {
		t.Fatal("无关登记阻止了核准", err)
	}
}

// TestPER0011PolicyPromise 未切换的旧审批没有新登记，核准仍检查待执行的真实雇主。
func TestPER0011PolicyPromise(t *testing.T) {
	a := ruleOffice11(t)
	executionReady(t, a)
	// 同雇主预约继续阻断。原单长期生效，不能因到岗早于锁期忽略。
	q := lockDraft11(t, a)
	first := configTwice11(t, configActor11(t, a.reader), q)
	before := a.policyWrites11(t)
	out, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), policyDecision11(t, a, first, 0))
	if out != nil || !errors.Is(err, directory.ErrInUse) || a.policyWrites11(t) != before {
		t.Fatal("同一雇主的旧预约未受保护", err)
	}
	// 只改变雇主及对应稳定键，其他范围、预约全部保留。
	other := lockDraft11(t, a)
	var body object
	ensure(t, json.Unmarshal(other.Draft.Spec, &body))
	body["companyKey"] = "co2"
	raw, err := json.Marshal(body)
	ensure(t, err)
	other.Draft.Key, other.Draft.Spec = "other-company", raw
	second := configTwice11(t, configActor11(t, a.reader), other)
	a.checkScope11(t, second, false)
}
