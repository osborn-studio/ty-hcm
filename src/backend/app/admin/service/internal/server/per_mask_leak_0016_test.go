// 任务 0016：除了「查看」以外的读取口，都不能带出完整证件号、卡号和工资。
package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// staff16 办完入职、已去掉「入职专用」标记的普通员工，用本人账号登录。
func (c *maskCase16) staff16(t *testing.T) *fixture {
	t.Helper()
	db := c.db.Client
	doc := db.HcmPerDocket.Query().Where(docket.PersonID(c.job.PersonID), docket.Kind("ENTRY")).OnlyX(c.ctx)
	own := hcmperentryaccess.CaseID(doc.CaseID)
	access := db.HcmPerEntryAccess.Query().Where(own).Order(ent.Desc(hcmperentryaccess.FieldID)).FirstX(c.ctx)
	// 标记什么时候去掉由任务 0023 核对，这里只要一个普通账号。
	db.HcmPerEntryAccess.Update().Where(own).SetDedicated(false).ExecX(c.ctx)
	user := db.User.GetX(c.ctx, uint32(access.UserID))
	return perLoginHTTP(t, c.fixture, object{"username": *user.Username, "password": c.logins[doc.SubjectKey], "grant_type": "password"})
}

// TestPERMask16Self 普通员工看自己也没有这三项，连「有没有」都不提示，「查看」一律被拒。
func TestPERMask16Self(t *testing.T) {
	c := openMask16(t)
	staff, plain := c.staff16(t), c.plain16()
	mine := staff.call(t, myProfilePath, nil, 200)
	require.Equal(t, true, mine["linked"])
	requireMasked16(t, mine, plain)
	for _, word := range []string{"masked", "salary", "identity", "bank"} {
		require.NotContains(t, raw63(t, mine), word)
	}
	// 直接用经办打开详情时的定位，也不能借到名册和「查看」。
	before := c.reads16("")
	for path, in := range map[string]object{"list": {"day": c.day, "tab": "ACTIVE"}, "detail": c.q, "reveal": maskQuery16(c.q, "salary")} {
		code, out := postCard27(staff, dailyPath61+path, in)
		require.GreaterOrEqual(t, code, 400, path)
		requireMasked16(t, out, plain)
	}
	require.Equal(t, before, c.reads16(""))
	// AI 工具代本人读取时同样没有。
	view := newAgentView(c.fixture)
	requireMasked16(t, view.get(t, staff, agentMe, http.StatusOK), plain)
}

// TestPERMask16Agent 有「查看」权限的人用 AI 工具，四个只读接口也都不给。
func TestPERMask16Agent(t *testing.T) {
	c := openMask16(t)
	view, plain := newAgentView(c.fixture), c.plain16()
	before := c.reads16("")
	for _, path := range []string{agentMe, agentTodos, agentOrgs, agentPositions} {
		out := view.send(c.reader, httptest.NewRequest(http.MethodGet, path, nil))
		for key, value := range plain {
			require.NotContains(t, out.Body.String(), value, path+key)
		}
	}
	// 「查看」只在网页上有，AI 工具的地址下不存在。
	out := view.send(c.reader, httptest.NewRequest(http.MethodPost, "/agent/v1/reveal", nil))
	require.GreaterOrEqual(t, out.Code, 400)
	require.Equal(t, before, c.reads16(""))
}

// TestPERMask16Lists 有权的人看各个列表、工作台和资料版本，也只能点「查看」才有完整内容。
func TestPERMask16Lists(t *testing.T) {
	c := openMask16(t)
	plain := c.plain16()
	person := fmt.Sprint(c.job.PersonID)
	reads := map[string]object{
		dailyPath61 + "list":                        {"day": c.day, "tab": "ACTIVE", "search": "合成遮住"},
		"enterprise-personnel/entries/list":         {},
		"enterprise-personnel/moves/list":           {},
		"enterprise-personnel/exits/list":           {},
		approvalPath + "desk":                       {"tab": "mine"},
		"enterprise-personnel-profile/current":      {"personId": person, "date": c.day},
		"enterprise-personnel-profile/card/basis":   {"personId": person},
		"enterprise-personnel-profile/card/reviews": {"personId": person},
	}
	opened := map[string]bool{}
	for path, in := range reads {
		for name, who := range map[string]*fixture{"经办": c.reader, "审批": c.checker} {
			code, out := postCard27(who, path, in)
			requireMasked16(t, out, plain)
			require.NotContains(t, out, "masked", name+path)
			opened[path] = opened[path] || code == http.StatusOK
			t.Log(name, path, code)
		}
	}
	// 全被拒绝就等于没有检查，日常用的几个列表必须真的读到。
	for _, path := range []string{dailyPath61 + "list", "enterprise-personnel/entries/list", approvalPath + "desk"} {
		require.True(t, opened[path], path)
	}
}
