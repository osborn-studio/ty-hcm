// 跨公司调动后按当次名册行打开新工作，原工号不能代替调入工号。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERDailyCompanyNextDay 按试走环境当天入职，审批后在次日零点执行跨公司调动。
func TestPERDailyCompanyNextDay(t *testing.T) {
	a := transferOffice(t, "")
	q := a.send7(t, movePath44, a.companyMove48())
	ready := approvalConfirm(t, a.checker, approvalAction(q, "APPROVE"))
	a.nextDayStart7(t)
	a.execute44(t, ready)
	// 不用姓名二次定位，直接从在职第一页取接收公司的行键。
	input := object{"tab": "ACTIVE", "day": a.date7(1), "page": 1, "size": 20}
	page := a.reader.call(t, dailyPath61+"list", input, 200)
	for _, line := range page["items"].([]any) {
		row := line.(object)
		if row["fields"].(object)["staffNo"] == "NT00002" {
			input["key"], input["snapshot"] = row["key"], page["snapshot"]
			a.receivedFields(t, input)
			return
		}
	}
	t.Fatal("在职页缺少接收公司工号")
}

// receivedFields 只核实字段已按新工作读取，不在失败日志展示个人资料。
func (a *formalMove7) receivedFields(t *testing.T, input object) {
	t.Helper()
	item := a.reader.call(t, dailyPath61+"detail", input, 200)["items"].([]any)[0].(object)
	fields := item["fields"].(object)
	require.Equal(t, "co2", fields["company"])
	require.Equal(t, "NT00002", fields["staffNo"])
	for _, field := range []string{"identity.kind", "phone"} {
		require.NotEmpty(t, fields[field], field)
	}
	// 三类内容默认遮住，按新工作点「查看」都能取到。
	for field := range maskCodes16 {
		require.NotEmpty(t, a.openMasked16(t, input, item, field), field)
	}
}

// TestPERDailyCompanyTransfer 通过正式入职、调动、审批和生效建立两份工作。
func TestPERDailyCompanyTransfer(t *testing.T) {
	a := dailyTransferSetup(t)
	a.apply7(t, a.send7(t, movePath44, a.companyMove48()))
	// 两家公司均可见时，当日及次日均按各自的列表快照回读。
	first := a.checkTransferDetail(t)
	a.advance7(t, 2)
	a.checkTransferDetail(t)
	old := a.checkSourceDetail(t)
	a.checkTransferScopes(t, first, old)
	a.checkPriorTransfer(t)
}

// checkTransferScopes 同一经办职责按公司分别控制能否查阅员工。
func (a *formalMove7) checkTransferScopes(t *testing.T, first, old string) {
	t.Helper()
	// 仅调入公司可见，历史工作不能再打开。
	restore := a.hideDailyCompany(t, "co1")
	a.advance7(t, 1)
	a.checkTransferDetail(t)
	a.advance7(t, 2)
	current := a.checkTransferDetail(t)
	a.checkHiddenTransfer(t, a.date7(0), old)
	// 仅调出公司可见，当日及次日均不能打开新工作。
	restore()
	restore = a.hideDailyCompany(t, "co2")
	a.checkSourceDetail(t)
	a.checkHiddenTransfer(t, a.date7(1), first)
	a.checkHiddenTransfer(t, a.date7(2), current)
	restore()
}

// hideDailyCompany 仅该公司的经办职责不能查工号，不改变同店另一家的资格。
func (a *formalMove7) hideDailyCompany(t *testing.T, company string) func() {
	t.Helper()
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["staffNo"] = "none"
	m.saveFor(t, a.approvalEnv, company)
	return func() {
		m.fields = per.InitialFieldMatrix()
		m.saveFor(t, a.approvalEnv, company)
	}
}

// dailyTransferSetup 同一店同一工资组，只有实际雇主、主岗及工号发生切换。
func dailyTransferSetup(t *testing.T) *formalMove7 {
	t.Helper()
	// 昨日入职、今天调入，资料用途按实际办理时刻起算。
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	entry := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	a := transferOffice(t, entry)
	a.advance7(t, 1)
	return a
}

// transferOffice 让同一经办人具备工资、证件、手机和银行卡的查阅资格。
func transferOffice(t *testing.T, entry string) *formalMove7 {
	t.Helper()
	ext := func(rows []object) []object { return detailCatalog5(moveCatalog44(rows)) }
	x := startFormalWith0037(t, formalOptions0037{Entry: entry, Extend: ext})
	a := x.beginFormalMove45(t, formalApplicant0037{Name: "合成跨司员"})
	// 调动不需要第二位上级，避免创建只有主岗、没有状态和工号的入职夹具。
	a.supervisor = ""
	a.companyRoute48(t, 2)
	a.grant44(t, a.officer, "transfer_execute", "a")
	a.grant44(t, a.reader, "handle", "a")
	return a
}

// checkTransferDetail 只使用获权名册返回的行键，不按姓名重新定位详情。
func (a *formalMove7) checkTransferDetail(t *testing.T) string {
	t.Helper()
	q := object{"tab": "ACTIVE", "search": "合成跨司员"}
	page := a.reader.call(t, dailyPath61+"list", q, 200)
	require.Len(t, page["items"], 1)
	line := page["items"].([]any)[0].(object)
	require.Equal(t, "NT00002", line["fields"].(object)["staffNo"])
	q["snapshot"], q["key"] = page["snapshot"], line["key"]
	// 新雇主、工号及主岗必须来自同一份工作。
	reply := a.reader.call(t, dailyPath61+"detail", q, 200)
	item := reply["items"].([]any)[0].(object)
	require.Empty(t, item["companies"])
	require.Empty(t, item["photoTargets"])
	fields := item["fields"].(object)
	require.Equal(t, "co2", fields["company"])
	require.Equal(t, "NT00002", fields["staffNo"])
	require.Equal(t, "post2", fields["position"])
	require.NotEmpty(t, fields["phone"])
	for _, field := range []string{"identity.number", "bank.number"} {
		require.NotEmpty(t, a.openMasked16(t, q, item, field), field)
	}
	return line["key"].(string)
}

// checkSourceDetail 原公司仍可查调动前的原工号，历史工作不能显示现用资料。
func (a *formalMove7) checkSourceDetail(t *testing.T) string {
	t.Helper()
	q, item := detailRow5(t, a.formal0037, "合成跨司员")
	fields := item["fields"].(object)
	require.Equal(t, "co1", fields["company"])
	require.Equal(t, "ST00001", fields["staffNo"])
	require.Empty(t, item["companies"])
	for _, field := range []string{"identity.number", "phone", "bank.number"} {
		require.NotContains(t, fields, field)
		require.NotContains(t, maskOf16(item), field)
	}
	return q["key"].(string)
}

// checkHiddenTransfer 用本次有效快照拼接先前拿到的行键也不能越过公司范围。
func (a *formalMove7) checkHiddenTransfer(t *testing.T, day, key string) {
	t.Helper()
	q := object{"day": day, "tab": "ACTIVE", "search": "合成跨司员"}
	p := a.reader.call(t, dailyPath61+"list", q, 200)
	require.Empty(t, p["items"])
	q["key"], q["snapshot"] = key, p["snapshot"]
	a.reader.call(t, dailyPath61+"detail", q, 403)
	// 别的公司的员工也不能直接请求「查看」。
	for field := range maskCodes16 {
		a.reader.call(t, maskReveal16, maskQuery16(q, field), 403)
	}
}

// checkPriorTransfer 模拟旧版已调入但从未登记共用资料用途的工作，不能借原公司的份额。
func (a *formalMove7) checkPriorTransfer(t *testing.T) {
	t.Helper()
	db := a.db.Client
	next := db.HcmPerEmployment.Query().Where(j.PersonID(a.job.PersonID), j.EmployerKey("co2")).OnlyX(a.ctx)
	require.Equal(t, 4, db.HcmPerRetention.Delete().Where(u.EmploymentID(next.ID), u.ProfileIDNotNil()).ExecX(a.ctx))
	// 仅查看获权的工作资料，不能自动补授权或误报缺件。
	q := object{"tab": "ACTIVE", "search": "合成跨司员"}
	page := a.reader.call(t, dailyPath61+"list", q, 200)
	q["snapshot"], q["key"] = page["snapshot"], page["items"].([]any)[0].(object)["key"]
	reply := a.reader.call(t, dailyPath61+"detail", q, 200)
	item := reply["items"].([]any)[0].(object)
	fields := item["fields"].(object)
	require.Equal(t, "NT00002", fields["staffNo"])
	require.Empty(t, item["photoTargets"])
	for _, field := range []string{"identity.number", "identity.kind", "identity.missing", "phone", "bank.number", "bank.missing"} {
		require.NotContains(t, fields, field)
		require.NotContains(t, maskOf16(item), field)
	}
	require.False(t, db.HcmPerRetention.Query().Where(u.EmploymentID(next.ID), u.ProfileIDNotNil()).ExistX(a.ctx))
}
