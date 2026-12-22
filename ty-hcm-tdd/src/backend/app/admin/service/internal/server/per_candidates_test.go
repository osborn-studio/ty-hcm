// 在隔离库构造有送审快照的人员，核对授权范围内外的候选投影。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// matchRule 仅对一家公司和指定核验域信任该外部来源。
func (m *matchEnv) matchRule(t *testing.T) {
	t.Helper()
	m.policy(t, "MATCH", "check", object{"domain": "ext", "company": "co1", "verifiedType": "test"})
}

// approvalRevision 为合成来源准备独立审批过的建档依据。
func (m *matchEnv) approvalRevision(t *testing.T, book int64, key string) *ent.HcmRevision {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := m.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 同事务保存原单和冻结版本。
	c := tx.HcmCase.Create().SetTenantID(m.book.TenantID).SetBookID(book).SetObjectKey(key).
		SetBusinessCode("PER").SetCompanyKey("co1").SaveX(ctx)
	flow := tx.HcmFlowRule.Create().SetTenantID(c.TenantID).SetBookID(book).SetRuleKey(key).SetCompanyKey("co1").
		SetBusinessCode("PER").SetFormKey("entry").SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).
		SetPublishedBy(1).SetValidFrom(time.Now().AddDate(-1, 0, 0)).SetValidUntil(time.Now().AddDate(1, 0, 0)).SaveX(ctx)
	rev := approvedRow(t, tx, c, flow)
	ensure(t, tx.Commit())
	return rev
}

// approvedRow 测试端只准备已批准的结果，审批过程由后续任务核验。
func approvedRow(t *testing.T, tx *ent.Tx, c *ent.HcmCase, flow *ent.HcmFlowRule) *ent.HcmRevision {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	owner := tx.HcmPersonBinding.Query().FirstX(ctx)
	_, fileDigest := digestSpec(t, sourceRow())
	snap, _ := digestSpec(t, object{"fileDigest": fileDigest, "sourceKey": c.ObjectKey, "sourceVersion": "1", "store": "S1", "company": "co1"})
	return tx.HcmRevision.Create().SetTenantID(c.TenantID).SetBookID(c.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(1).SetOwnerBindingID(owner.ID).SetFormKey("entry").SetFormVersion("v1").
		SetBusinessDate(time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)).SetPayload(snap).SetApprovalState("APPROVED").SetSubmittedAt(time.Now()).SetSnapshot(snap).
		SetFlowRuleID(flow.ID).SetSubmitterBindingID(owner.ID).SetAcceptNo("approved-" + c.ObjectKey).SaveX(ctx)
}

// matchPerson 写入真实档案和合成匹配标识，两者不使用平台账号替代。
func (m *matchEnv) matchPerson(t *testing.T, book int64, no, verified string) *ent.HcmPerPerson {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := m.approvalRevision(t, book, "existing-"+no)
	p := m.db.Client.HcmPerPerson.Create().SetTenantID(r.TenantID).SetOriginBookID(book).SetRevisionID(r.ID).
		SetPersonKey("key-" + no).SetPersonNo(no).SetDisplayName("合成员工").SetState("ACTIVE").SetProofRef("origin").SaveX(ctx)
	m.db.Client.HcmPerIdentifier.Create().SetTenantID(r.TenantID).SetOriginBookID(book).SetRevisionID(r.ID).
		SetPersonID(p.ID).SetKind("VERIFIED").SetNamespace("test").SetSourceKey("verify").SetValueKey(strings.Repeat(verified, 64)).
		SetProofRef("approval").SetValidFrom(time.Now().AddDate(-1, 0, 0)).SaveX(ctx)
	return p
}

// TestPERMatchOutcomes 核验可信唯一、仅弱候选、冲突以及展示脱敏。
func TestPERMatchOutcomes(t *testing.T) {
	m := newMatchEnv(t)
	m.matchRule(t)
	m.matchPerson(t, m.book.ID, "P0007", "c")
	m.approve(t, "row-a", sourceRow())
	got := m.reader.call(t, perMatchPath, matchRequest(), 200)
	if got["outcome"] != "UNIQUE" || strings.Contains(fmt.Sprint(got), "P0007") || strings.Contains(fmt.Sprint(got), "合成员工") {
		t.Fatal("唯一命中分类或掩码错误")
	}
	// 增加同名弱证据时必须重新判断。
	m.matchPerson(t, m.book.ID, "P0008", "b")
	if m.reader.call(t, perMatchPath, matchRequest(), 200)["outcome"] != "CONFLICT" {
		t.Fatal("不同人证据冲突未被识别")
	}
	row := sourceRow()
	row["verified"] = strings.Repeat("a", 64)
	m.approve(t, "row-b", row)
	q := matchRequest()
	q["sourceKey"] = "row-b"
	checkWeakCandidates(t, m.reader.call(t, perMatchPath, q, 200))
}

// checkWeakCandidates 两条同名记录均只提供脱敏信息。
func checkWeakCandidates(t *testing.T, data object) {
	t.Helper()
	list, _ := data["candidates"].(object)
	rows, ok := list["items"].([]any)
	if data["outcome"] != "CANDIDATES" || !ok || len(rows) != 2 {
		t.Fatal("同名候选不完整")
	}
	// 禁止候选出现其他字段。
	for _, v := range rows {
		item := v.(object)
		if len(item) != 3 || item["maskedName"] != "合***" || item["maskedNumber"] == nil || item["basis"] == nil {
			t.Fatal("候选泄露或缺字段")
		}
	}
}

// TestPERMatchHidden 跨账命中只发待核跟踪号，禁止泄露分类与关系。
func TestPERMatchHidden(t *testing.T) {
	m := newMatchEnv(t)
	m.matchRule(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	reviewer := m.makeReviewer(t)
	other := m.db.Client.HcmBook.Create().SetTenantID(m.book.TenantID).SetCode("other").SetName("另账").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	m.matchPerson(t, other.ID, "P0007", "c")
	m.approve(t, "row-a", sourceRow())
	got := m.reader.call(t, perMatchPath, matchRequest(), 200)
	trace, _ := got["traceId"].(string)
	// 只记录协议键以区分默认空字段和真实业务泄露。
	for key := range got {
		t.Logf("响应键 %s", key)
	}
	if len(got) != 2 || got["outcome"] != "PENDING" || len(trace) < 20 {
		t.Fatal("隐藏记录必须只返回待核跟踪号")
	}
	m.checkPending(t, trace, reviewer)
}

// checkPending 跟踪号不可代替授予，另一个经授权的人员可以复查待核状态。
func (m *matchEnv) checkPending(t *testing.T, trace string, reviewer *fixture) {
	t.Helper()
	const path = "enterprise-personnel/pending"
	q := matchRequest()
	q["traceId"] = trace
	m.reader.call(t, path, q, 403)
	got := reviewer.call(t, path, q, 200)
	if len(got) != 2 || got["outcome"] != "PENDING" || got["traceId"] != trace {
		t.Fatal("待核回查不一致")
	}
	q["traceId"] = strings.Repeat("A", 26)
	reviewer.call(t, path, q, 404)
}

// makeReviewer 在开设其他账套前先配置独立经办人。
func (m *matchEnv) makeReviewer(t *testing.T) *fixture {
	t.Helper()
	// 使用独立的业务用户及单独的待核动作。
	in := editorInput(t, m.fixture)
	in["personKey"] = "m2"
	data := in["directory"].(object)["data"].(object)
	data["username"] = "independent_checker"
	m.call(t, editorPath+"/preview", in, 200)
	id := m.call(t, editorPath+"/apply", in, 200)["id"]
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	perDirect(t, m.fixture, id, "pending")
	reviewer := directLogin(t, m.fixture, login)
	return reviewer
}
