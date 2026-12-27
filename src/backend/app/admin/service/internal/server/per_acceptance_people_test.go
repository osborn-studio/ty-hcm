// P01 以真实入职和查重接口核对同号异人、历史归属及跨企业隔离。
package server_test

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// 平台依赖分别用于事务清理、实体排序、旧号回读、经办人定位及系统视图上下文。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// p01ForeignTenant 跨企业样本所属的另一企业，守卫行、账套、修订、人员和号码必须同属该企业。
const p01ForeignTenant = 2

// TestPERAcceptanceP01SameNumber 同名异人在两个公司使用 0007 且各自生效。
func TestPERAcceptanceP01SameNumber(t *testing.T) {
	a, spec := acceptanceP01Onboarded(t)
	acceptanceP01People(t, a)
	acceptanceP01Relations(t, a)
	acceptanceP01Roster(t, a, spec)
}

// TestPERAcceptanceP01History 历史号必须同时匹配原公司、日期和本企业范围。
func TestPERAcceptanceP01History(t *testing.T) {
	a, spec := acceptanceP01Onboarded(t)
	acceptanceP01MatchGrant(t, a)
	acceptanceP01Foreign(t, a, spec["arrivalDate"].(string))
	acceptanceP01History(t, a, spec)
}

// acceptanceP01Onboarded 两份档案均走完受理、批准、派发和实际生效。
func acceptanceP01Onboarded(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	a, spec := acceptanceP01First(t)
	// 第一人已生效，第二人复制样本后只更换公司及受控来源。
	acceptanceP01SecondOrigin(t, a)
	next := acceptanceP01SecondSpec(spec)
	acceptanceP01DistinctReview(t, a)
	out := acceptanceP01Ready(t, a, next)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	return a, next
}

// acceptanceP01SecondOrigin 第二人使用独立核验标识和第二公司编号规则。
func acceptanceP01SecondOrigin(t *testing.T, a *approvalEnv) {
	t.Helper()
	// 第二公司独立核准资料版，不能沿用首家公司的名册权限。
	seedMatrix12(t, a, "co2")
	row := sourceRow()
	row["external"], row["verified"] = "0008", strings.Repeat("d", 64)
	raw, sum := digestSpec(t, row)
	ensure(t, os.WriteFile(filepath.Join(a.dir, sum+".json"), raw, 0600))
	a.policy(t, "MATCH", "p01-check-b", object{"domain": "ext", "company": "co2", "verifiedType": "test"})
	number := a.policy(t, "NUMBER", "p01-people-b", object{"series": "permanent", "prefix": "P", "width": 4, "company": "co2"})
	a.policy(t, "APPROVAL", "row-b", object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(a.book.ID), "store": a.store,
		"company": "co2", "fileDigest": sum, "domain": "ext", "matchRule": "p01-check-b", "numberRule": "p01-people-b"})
	acceptanceP01SecondNumber(t, a, number)
}

// acceptanceP01Ready 第二人仍使用文本工号 0007，不引用第一人永久号。
func acceptanceP01Ready(t *testing.T, a *approvalEnv, spec object) object {
	t.Helper()
	saved := acceptanceP01Entry(t, a, spec)
	acceptanceP01Publish(t, a, spec["sourceKey"].(string))
	out := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	out = approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	a.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	return out
}

// acceptanceP01Publish 第二公司发布独立审批规则，仍指定同一复核人。
func acceptanceP01Publish(t *testing.T, a *approvalEnv, key string) {
	t.Helper()
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	q["source"].(object)["sourceKey"] = key
	a.call(t, approvalPath+"publish", q, 200)
}

// acceptanceP01Entry 草稿、材料和名额分别引用第二份批准来源。
func acceptanceP01Entry(t *testing.T, a *approvalEnv, spec object) object {
	t.Helper()
	saved := acceptanceP01Draft(t, a, spec)
	acceptanceP01Seat(t, a, spec, saved)
	upload := draftFile(saved, draftImage(t))
	upload["target"].(object)["sourceKey"] = spec["sourceKey"]
	spec["revisionId"] = saved["revisionId"]
	return a.reader.call(t, draftPath+"upload", upload, 200)
}

// acceptanceP01Draft 保留相同姓名和工号，公司取自第二份受控来源。
func acceptanceP01Draft(t *testing.T, a *approvalEnv, spec object) object {
	t.Helper()
	q := draftCreate()
	q["sourceKey"] = spec["sourceKey"]
	q["updateMask"] = "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0007", "arrivalDate": spec["arrivalDate"], "employerKey": "co2", "relation": "full",
		"worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "seat-row-b"}
	return a.reader.call(t, draftPath+"create", q, 200)
}

// acceptanceP01Seat 第二公司独立占用 unit2，不与第一人的 unit1 共用。
func acceptanceP01Seat(t *testing.T, a *approvalEnv, spec, saved object) {
	t.Helper()
	spec["segmentNo"] = saved["segmentNo"]
	a.policy(t, "APPROVAL", "seat-row-b", object{"bookId": spec["bookId"], "company": "co2", "store": a.store,
		"sourceKey": "row-b", "sourceVersion": "1", "segmentNo": saved["segmentNo"], "arrivalDate": spec["arrivalDate"],
		"quota": "quota1", "unit": "unit2", "share": "share1", "amount": "1", "reserve": false})
}

// acceptanceP01People 两个永久人员不得合并，同名也不能改变独立身份。
func acceptanceP01People(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmPerPerson.Query().Order(ent.Asc(hcmperperson.FieldID)).AllX(ctx)
	if len(rows) != 2 || rows[0].PersonNo != "P0007" || rows[1].PersonNo != "P0008" {
		t.Fatal("同号异人未分别取得永久人员号", len(rows))
	}
	// 逐人检查显示名和状态，身份键还必须彼此独立。
	for _, row := range rows {
		if row.DisplayName != "合成员工" || row.State != "ACTIVE" || row.CanonicalID != nil {
			t.Fatal("同名人员被停用或自动合并", row.PersonNo)
		}
	}
	if rows[0].ID == rows[1].ID || rows[0].PersonKey == rows[1].PersonKey {
		t.Fatal("两份档案共享人员身份")
	}
}

// acceptanceP01Relations 两份雇佣、名额和生效回执分别指向对应人员。
func acceptanceP01Relations(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	jobs := db.HcmPerEmployment.Query().Order(ent.Asc(hcmperemployment.FieldID)).AllX(ctx)
	seats := db.HcmPerSeat.Query().Order(ent.Asc(hcmperseat.FieldID)).AllX(ctx)
	if len(jobs) != 2 || len(seats) != 2 || db.HcmPerEffect.Query().CountX(ctx) != 2 {
		t.Fatal("双人入职未形成两份完整事实")
	}
	// 两家公司分别核对雇主、独立名额和占用状态。
	for i, company := range []string{"co1", "co2"} {
		if jobs[i].EmployerKey != company || seats[i].UnitKey != fmt.Sprintf("unit%d", i+1) || seats[i].State != "USED" {
			t.Fatal("雇主或独立名额不一致", company)
		}
	}
}

// acceptanceP01Roster 公司筛选只返回本公司的同号人员。
func acceptanceP01Roster(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	for i, company := range []string{"co1", "co2"} {
		q := object{"day": spec["arrivalDate"], "company": company, "staffNo": "0007"}
		row := oneRoster(t, rosterQuery(t, a.reader, q))
		if row["company"] != company || row["personNo"] != fmt.Sprintf("P000%d", i+7) || row["staffNo"] != "0007" {
			t.Fatal("同号人员的公司名册发生串行", company)
		}
	}
}

// acceptanceP01MatchGrant 历史回查另授只读查重，入职、上传和名册资格均不能代替查重授权。
func acceptanceP01MatchGrant(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	perDirect(t, a.fixture, id, "match")
}

// acceptanceP01History 两个原公司各自仅命中一人，入职前日期不得命中。
func acceptanceP01History(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	for i, company := range []string{"co1", "co2"} {
		row := acceptanceP01HistoryRow(company, spec["arrivalDate"].(string))
		key := "p01-history-" + company
		acceptanceP01Approve(t, a, key, row)
		acceptanceP01Candidate(t, a, key, fmt.Sprintf("***%02d", i+7))
	}
	// 两家公司均命中后，再构造入职前一天的历史弱证据。
	day, err := time.Parse(time.DateOnly, spec["arrivalDate"].(string))
	ensure(t, err)
	row := acceptanceP01HistoryRow("co1", day.AddDate(0, 0, -1).Format(time.DateOnly))
	acceptanceP01Approve(t, a, "p01-history-before", row)
	q := matchRequest()
	q["sourceKey"] = "p01-history-before"
	if a.reader.call(t, perMatchPath, q, 200)["outcome"] != "NONE" {
		t.Fatal("历史号在生效前被错误认领")
	}
}

// acceptanceP01HistoryRow 使用新的强凭据，隔离出历史工号这一项弱证据。
func acceptanceP01HistoryRow(company, day string) object {
	row := sourceRow()
	row["name"], row["external"] = "历史核对", "history-0007"
	row["verified"] = strings.Repeat("e", 64)
	row["staffNo"], row["originalCompany"], row["observed"] = "0007", company, day
	return row
}

// acceptanceP01Approve 核准来源公司与历史原公司保持一致，避免范围混用。
func acceptanceP01Approve(t *testing.T, a *approvalEnv, key string, row object) {
	t.Helper()
	company := row["originalCompany"].(string)
	raw, sum := digestSpec(t, row)
	ensure(t, os.WriteFile(filepath.Join(a.dir, sum+".json"), raw, 0600))
	rule := "p01-match-" + key
	a.policy(t, "MATCH", rule, object{"domain": "ext", "company": company, "verifiedType": "test"})
	a.policy(t, "APPROVAL", key, object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(a.book.ID), "store": a.store,
		"company": company, "fileDigest": sum, "domain": "ext", "matchRule": rule, "numberRule": "people"})
}

// acceptanceP01Candidate 唯一脱敏候选不含另一公司或另一企业明细。
func acceptanceP01Candidate(t *testing.T, a *approvalEnv, key, want string) {
	t.Helper()
	q := matchRequest()
	q["sourceKey"] = key
	got := a.reader.call(t, perMatchPath, q, 200)
	// 唯一候选只保留脱敏号码和匹配依据。
	list, _ := got["candidates"].(object)
	items, _ := list["items"].([]any)
	if got["outcome"] != "CANDIDATES" || len(items) != 1 || len(got) != 2 {
		t.Fatal("历史查重出现跨企业候选、待核或额外明细", got["outcome"])
	}
	row := items[0].(object)
	if row["maskedNumber"] != want || row["basis"] != "STAFF" || len(row) != 3 {
		t.Fatal("历史候选未精确匹配原公司", want)
	}
}

// acceptanceP01Foreign 另一企业也有同名同号人员，但不得进入本企业候选。
func acceptanceP01Foreign(t *testing.T, a *approvalEnv, day string) {
	t.Helper()
	book, rev := acceptanceP01ForeignOrigin(t, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	at, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	// 外企业人员与 co1 的 0007 旧号同属企业 2，旧号自到岗日起生效且不设失效日。
	p := a.db.Client.HcmPerPerson.Create().SetTenantID(p01ForeignTenant).SetOriginBookID(book.ID).SetRevisionID(rev.ID).
		SetPersonKey("p01-foreign").SetPersonNo("P9009").SetDisplayName("历史核对").SetState("ACTIVE").SetProofRef("origin").SaveX(ctx)
	a.db.Client.HcmPerIdentifier.Create().SetTenantID(p01ForeignTenant).SetOriginBookID(book.ID).SetRevisionID(rev.ID).SetPersonID(p.ID).
		SetKind("STAFF").SetNamespace("co1").SetSourceKey("old").SetValueKey("0007").SetProofRef("history").SetValidFrom(at).SaveX(ctx)
	acceptanceP01ForeignProof(t, a, p, at)
}

// acceptanceP01ForeignProof 回读干扰项，确认它与 co1 历史弱证据同名、同号、同期间，只差企业。
func acceptanceP01ForeignProof(t *testing.T, a *approvalEnv, p *ent.HcmPerPerson, at time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.PersonID(p.ID)).AllX(ctx)
	// 干扰项必须真实成立，否则跨企业隔离断言没有可被误选的对象。
	if p.TenantID != p01ForeignTenant || p.DisplayName != "历史核对" || len(rows) != 1 || rows[0].Kind != "STAFF" ||
		rows[0].Namespace != "co1" || rows[0].ValueKey != "0007" || !rows[0].ValidFrom.Equal(at) || rows[0].ValidUntil != nil {
		t.Fatal("外企业干扰项的同名、同工号或期间与历史弱证据不一致")
	}
}

// acceptanceP01ForeignOrigin 先建企业 2 的守卫行，再为跨企业隔离样本装配独立的账套和已批准来源。
func acceptanceP01ForeignOrigin(t *testing.T, a *approvalEnv) (*ent.HcmBook, *ent.HcmRevision) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 人员和号码的租户外键只指向 hcm_tenant_guard，先建守卫行，再在同一事务保留账套、流程和已批准修订的完整来源链。
	tx.HcmTenantGuard.Create().SetID(p01ForeignTenant).SaveX(ctx)
	book := tx.HcmBook.Create().SetTenantID(p01ForeignTenant).SetCode("p01-foreign").SetName("外部企业").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	c := tx.HcmCase.Create().SetTenantID(p01ForeignTenant).SetBookID(book.ID).SetObjectKey("p01-foreign").SetBusinessCode("PER").SetCompanyKey("co1").SaveX(ctx)
	flow := tx.HcmFlowRule.Create().SetTenantID(p01ForeignTenant).SetBookID(book.ID).SetRuleKey("p01-foreign").SetCompanyKey("co1").
		SetBusinessCode("PER").SetFormKey("entry").SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).SetPublishedBy(1).
		SetValidFrom(time.Now().AddDate(-1, 0, 0)).SetValidUntil(time.Now().AddDate(1, 0, 0)).SaveX(ctx)
	rev := approvedRow(t, tx, c, flow)
	ensure(t, tx.Commit())
	return book, rev
}
