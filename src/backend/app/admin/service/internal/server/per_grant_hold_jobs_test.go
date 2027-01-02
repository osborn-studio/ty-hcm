// 待核清单列出受让人此刻可以作为依据的在职工作，判断口径必须与核准时完全相同。
package server_test

import (
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// holdWork 一份合成雇佣的公司和起止，天数相对业务当天计算。
type holdWork struct {
	person  string // 人员键
	company string // 公司编码
	from    int    // 起始日相对今天的天数
	until   *int   // 首个不在册日相对今天的天数，空值表示没有结束日
}

// workDay 按账套所在地的今天推算业务日期，落库格式与正式办理一致。
func workDay(t *testing.T, offset int) time.Time {
	t.Helper()
	day, err := time.Parse(time.DateOnly, companyNow(t).AddDate(0, 0, offset).Format(time.DateOnly))
	require.NoError(t, err)
	return day
}

// companies 换成正式组织版本，门店和两家公司都有可显示的名称，门店按平台编号授权。
func (c *holdCase) companies(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	root, parent := db.OrgUnit.Query().Where(orgunit.Code("ROOT")).OnlyIDX(ctx), db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	// 公司名称只按组织编码取得，雇佣上只存编码。
	for code, name := range map[string]string{"co1": "合成一公司", "co2": "合成二公司"} {
		db.OrgUnit.Create().SetTenantID(1).SetParentID(root).SetCode(code).SetName(name).SetType("COMPANY").ExecX(ctx)
	}
	db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetParentID(parent).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(ctx)
	onboardTree(t, &approvalEnv{matchEnv: &matchEnv{fixture: c.fixture, book: db.HcmBook.Query().OnlyX(ctx)}})
	c.source = c.storeCatalog(t)
	c.source["managers"] = append(c.source["managers"].([]object), object{"userId": c.approver(t).UserID, "personKey": "m1"})
	c.source["items"].([]object)[0]["objects"].([]object)[0]["key"] = "4001"
	c.publish(t)
}

// origin 合成一份人事原单，供雇佣和离职截止引用。
func (c *holdCase) origin(t *testing.T, tx *ent.Tx, key string) *ent.HcmRevision {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 有几个账套时都记在最早的初始账套。
	book := tx.HcmBook.Query().Order(ent.Asc("id")).FirstX(ctx)
	b := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(c.user)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	row := tx.HcmCase.Create().SetTenantID(1).SetBookID(book.ID).SetObjectKey(key).SetBusinessCode("PER").SetCompanyKey("co1").SaveX(ctx)
	member := tx.Membership.Query().Where(membership.UserID(c.user)).OnlyIDX(ctx)
	return tx.HcmRevision.Create().SetTenantID(1).SetBookID(book.ID).SetCaseID(row.ID).SetRevisionNo(row.CurrentNo).
		SetOwnerMemberID(int64(member)).SetOwnerBindingID(b.ID).SetFormKey("entry").SetFormVersion("1").SetSubjectKey("4001").
		SetBusinessDate(workDay(t, 0)).SetPayload([]byte("{}")).SetApprovalState("DRAFT").SaveX(ctx)
}

// person 同一人员键只建一份档案。
func (c *holdCase) person(t *testing.T, tx *ent.Tx, key string, rev *ent.HcmRevision) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	id, err := tx.HcmPerPerson.Query().Where(hcmperperson.PersonKey(key)).OnlyID(ctx)
	if err == nil {
		return id
	}
	require.True(t, ent.IsNotFound(err), err)
	return tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonKey(key).
		SetPersonNo("secret-no-" + key).SetDisplayName("合成姓名" + key).SetProofRef("verified").SetState("ACTIVE").SaveX(ctx).ID
}

// hire 在一个事务内写入雇佣和覆盖全程的主岗，返回雇佣编号。
func (c *holdCase) hire(t *testing.T, w holdWork) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := c.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	key := fmt.Sprint("job-", tx.HcmPerEmployment.Query().CountX(ctx)+1)
	rev := c.origin(t, tx, key)
	q := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonID(c.person(t, tx, w.person, rev)).
		SetEmploymentNo("secret-" + key).SetEmployerKey(w.company).SetRelationKind("full").SetRelationProof(key).
		SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).SetValidFrom(workDay(t, w.from))
	org := int64(tx.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx))
	s := tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetValidFrom(workDay(t, w.from)).
		SetKind("PRIMARY").SetSegmentNo(key).SetOrgID(org).SetWorksiteKey("S1").SetSiteZone("Asia/Shanghai").SetPositionKey("post1").
		SetShareKey(key).SetFte("1").SetQuotaKey(key).SetOccupancyKey(key).SetPayGroup("pay1").SetPayorKey(w.company).SetCurrency("CNY").SetProofRef("approved")
	// 已经结束的雇佣必须带离职原单。
	if w.until != nil {
		q.SetValidUntil(workDay(t, *w.until)).SetExitRef("exit-" + key)
		s.SetValidUntil(workDay(t, *w.until))
	}
	id := q.SaveX(ctx).ID
	s.SetEmploymentID(id).ExecX(ctx)
	require.NoError(t, tx.Commit())
	return id
}

// leave 登记一份已经核准的离职截止，收权时刻可早于或晚于现在。零值表示还没有收权，正式办理时就是这样。
func (c *holdCase) leave(t *testing.T, job int64, last int, cut time.Time) *ent.HcmPerExitCurrent {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := c.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	rev := c.origin(t, tx, fmt.Sprint("exit-", job))
	q := tx.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(rev.BookID).SetEmploymentID(job).SetRevisionID(rev.ID).SetApprovalID(rev.ID).
		SetLastDay(workDay(t, last)).SetSubmitBindingID(rev.OwnerBindingID).SetCutoffEpoch(1).SetState("PENDING").SetCutKey(fmt.Sprint("cut-", job))
	if !cut.IsZero() {
		q.SetCutAt(cut)
	}
	row := q.SaveX(ctx)
	require.NoError(t, tx.Commit())
	return row.Unwrap()
}

// jobs 取清单第 n 份申请列出的工作，按编号对应公司名称。
func (c *holdCase) jobs(t *testing.T, n int) map[string]string {
	t.Helper()
	out := map[string]string{}
	rows, _ := c.open(t)[n].(object)["jobs"].([]any)
	for _, v := range rows {
		row := v.(object)
		// 只允许返回编号和公司名称，多一项都算泄露。
		for name := range row {
			require.Contains(t, []string{"id", "company"}, name)
		}
		// 公司名称为空时协议可能省略该字段，按空文本比较。
		name, _ := row["company"].(string)
		out[row["id"].(string)] = name
	}
	require.Len(t, out, len(rows))
	return out
}

// listed 取首份申请列出的编号，按编号排列，页面提交的就是这些值。
func (c *holdCase) listed(t *testing.T) []int64 {
	t.Helper()
	var out []int64
	for key := range c.jobs(t, 0) {
		id, err := strconv.ParseInt(key, 10, 64)
		require.NoError(t, err)
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// workApproval 以列明的雇佣编号作为核准依据。
func (c *holdCase) workApproval(id int64, jobs ...int64) object {
	q := c.approval(id)
	delete(q, "independent")
	list := make([]string, 0, len(jobs))
	for _, v := range jobs {
		list = append(list, fmt.Sprint(v))
	}
	q["jobs"] = list
	return q
}

// refused 不在清单内的工作也不能拿来核准，授权原表保持不变。
func (c *holdCase) refused(t *testing.T, id int64, jobs ...int64) {
	t.Helper()
	before := c.grantRows(t)
	c.second.call(t, holdRoot+"/approve", c.workApproval(id, jobs...), 409)
	require.Equal(t, before, c.grantRows(t))
}

// newJobCase 两家有名称的公司和一份待核的个人授权申请。
func newJobCase(t *testing.T) (*holdCase, int64) {
	t.Helper()
	c := newHoldCase(t)
	c.companies(t)
	return c, c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
}

// TestPERGrantHoldJobs 没有档案时为空，入职一份列一份，两家公司任职时两份都列出。
func TestPERGrantHoldJobs(t *testing.T) {
	c, _ := newJobCase(t)
	require.Empty(t, c.jobs(t, 0))
	one := c.hire(t, holdWork{person: "m2", company: "co1", from: -30})
	require.Equal(t, map[string]string{fmt.Sprint(one): "合成一公司"}, c.jobs(t, 0))
	two := c.hire(t, holdWork{person: "m2", company: "co2", from: 0})
	require.Equal(t, map[string]string{fmt.Sprint(one): "合成一公司", fmt.Sprint(two): "合成二公司"}, c.jobs(t, 0))
	// 清单全文不带姓名、人员编号和雇佣号。
	raw := flat(t, c.open(t))
	for _, text := range []string{"合成姓名", "secret-"} {
		require.NotContains(t, raw, text)
	}
}

// TestPERGrantHoldJobsEnded 已离职、未入职、已到收权时刻和别人的工作都不列出，也不能用来核准。
func TestPERGrantHoldJobsEnded(t *testing.T) {
	c, id := newJobCase(t)
	today := 0
	ended := c.hire(t, holdWork{person: "m2", company: "co1", from: -60, until: &today})
	future := c.hire(t, holdWork{person: "m2", company: "co1", from: 3})
	other := c.hire(t, holdWork{person: "other-worker", company: "co1", from: -30})
	cut := c.hire(t, holdWork{person: "m2", company: "co2", from: -30})
	c.leave(t, cut, 0, time.Now().Add(-time.Minute))
	// 同时有一份正常在职的工作，清单只剩这一份。
	valid := c.hire(t, holdWork{person: "m2", company: "A", from: -1})
	require.Equal(t, map[string]string{fmt.Sprint(valid): "品牌甲"}, c.jobs(t, 0))
	// 清单与核准使用同一口径，不列出的逐一核准都要拒绝，与有效工作混在一起也不行。
	for _, job := range []int64{ended, future, other, cut} {
		c.refused(t, id, job)
		c.refused(t, id, valid, job)
	}
	require.Len(t, c.open(t), 1)
}

// TestPERGrantHoldJobsLeaving 离职已核准但未到收权时刻的工作仍在册，照常列出。
func TestPERGrantHoldJobsLeaving(t *testing.T) {
	c, _ := newJobCase(t)
	job := c.hire(t, holdWork{person: "m2", company: "co1", from: -30})
	c.leave(t, job, 2, time.Now().Add(48*time.Hour))
	require.Equal(t, map[string]string{fmt.Sprint(job): "合成一公司"}, c.jobs(t, 0))
}

// TestPERGrantHoldJobsNotice 离职已核准、还没有收权的人，最后工作日当天仍可凭这份工作授权，过了这天就不行。
func TestPERGrantHoldJobsNotice(t *testing.T) {
	c, id := newJobCase(t)
	// 正式办理时，收权时刻要到收权那一刻才写入。
	past := c.hire(t, holdWork{person: "m2", company: "co2", from: -30})
	c.leave(t, past, -1, time.Time{})
	last := c.hire(t, holdWork{person: "m2", company: "co1", from: -30})
	c.leave(t, last, 0, time.Time{})
	require.Equal(t, map[string]string{fmt.Sprint(last): "合成一公司"}, c.jobs(t, 0))
	c.refused(t, id, past)
	c.second.call(t, holdRoot+"/approve", c.workApproval(id, last), 200)
	link := c.db.Client.HcmPerAccessLink.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, last, link.EmploymentID)
}

// TestPERGrantHoldJobsRole 角色范围申请同样列出工作。公司没有可显示的名称时留空，不把公司编码当作名称返回。
func TestPERGrantHoldJobsRole(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	job := c.hire(t, holdWork{person: "m2", company: "co9", from: -30})
	require.Equal(t, map[string]string{fmt.Sprint(job): ""}, c.jobs(t, 0))
	c.second.call(t, holdRoot+"/approve", c.workApproval(id, job), 200)
	link := c.db.Client.HcmPerAccessLink.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, []any{"ASSIGNMENT", job}, []any{link.Kind, link.EmploymentID})
}

// TestPERGrantHoldJobsApprove 用列出的编号核准后，来源依据记为工作，并逐份关联到雇佣。
func TestPERGrantHoldJobsApprove(t *testing.T) {
	c, id := newJobCase(t)
	one := c.hire(t, holdWork{person: "m2", company: "co1", from: -30})
	two := c.hire(t, holdWork{person: "m2", company: "co2", from: -30})
	// 混入别人的工作时整笔拒绝，不能只采用其中有效的部分。
	c.refused(t, id, one, c.hire(t, holdWork{person: "other-worker", company: "co1", from: -30}))
	got := c.second.call(t, holdRoot+"/approve", c.workApproval(id, c.listed(t)...), 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	links := db.HcmPerAccessLink.Query().Order(ent.Asc(hcmperaccesslink.FieldEmploymentID)).AllX(ctx)
	require.Len(t, links, 2)
	require.Equal(t, []int64{one, two}, []int64{links[0].EmploymentID, links[1].EmploymentID})
	require.Equal(t, got["grantId"], fmt.Sprint(links[0].GrantRowID))
	// 两份依据都指向这次授权，没有独立依据混入。
	rows := db.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.GrantRowID(links[0].GrantRowID), hcmpergrantbasis.ProofRef("review-5")).AllX(ctx)
	require.Len(t, rows, 2)
	require.False(t, slices.ContainsFunc(rows, func(v *ent.HcmPerGrantBasis) bool { return v.State != "WORK" }))
}

// TestPERGrantHoldJobsBatch 申请增加时雇佣只查一次，不按申请逐份查库。
func TestPERGrantHoldJobsBatch(t *testing.T) {
	c, _ := newJobCase(t)
	job := c.hire(t, holdWork{person: "m2", company: "co1", from: -30})
	c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	// 第三份申请换成另一位管理员本人，受让人不同也只查一次。
	c.holdDirect(t, directRequest(t, c.fixture, c.approver(t).UserID, "GRANT"))
	var jobs, people, cuts atomic.Int32
	c.db.Client.HcmPerEmployment.Intercept(countNameQueries28(&jobs))
	c.db.Client.HcmPerPerson.Intercept(countNameQueries28(&people))
	c.db.Client.HcmPerExitCurrent.Intercept(countNameQueries28(&cuts))
	require.Len(t, c.open(t), 3)
	// 人员档案另有一次查询，用来核对哪些管理员能核准，次数与申请数无关。
	require.Equal(t, []int32{1, 2, 1}, []int32{jobs.Load(), people.Load(), cuts.Load()})
	// 同一位受让人的两份申请各自列出，另一位没有工作。
	want := map[string]string{fmt.Sprint(job): "合成一公司"}
	require.Equal(t, []map[string]string{want, want, {}}, []map[string]string{c.jobs(t, 0), c.jobs(t, 1), c.jobs(t, 2)})
}
