// 读取侧按截止立即阻断：最后工作日仍在册，属地次日零点起登录、刷新和请求都不可用，不等定时任务。
package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/cleanup"
	gdirect "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/server"
)

// TestPERExitCutReadSide 批准后的最后工作日仍在册；截止一到，旧令牌、刷新、重新登录和业务请求立即被阻断。
func TestPERExitCutReadSide(t *testing.T) {
	a := newExitCut52(t)
	user, login, tokens := a.readerSession(t)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	a.issue52(t)
	cut, _ := a.exitTask(t, a.job.ID)
	day := cut.LastDay.Format(time.DateOnly)
	// 最后工作日仍在册，以工作为来源的权限保留到截止。
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	user.call(t, rosterPath+"list", object{"day": day}, 200)
	// 属地次日零点：停权意图尚未执行，读取侧已经阻断。
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	require.Nil(t, a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	user.call(t, perCapabilitiesPath, nil, 403)
	user.call(t, rosterPath+"list", object{"day": day}, 403)
	// 旧登录可以续期凭据，但续期后仍然没有任何权限。
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	user.token = user.call(t, "refresh-token", renew, 200)["access_token"].(string)
	user.call(t, perCapabilitiesPath, nil, 403)
	// 重新登录同样得不到工作来源的权限。
	fresh, _ := a.loginHTTP(t, login)
	fresh.call(t, perCapabilitiesPath, nil, 403)
}

// readerSession 为当事人另开一个实名账号，只以列明的工作为来源授权后登录。
func (a *formalExit52) readerSession(t *testing.T, other ...int64) (*fixture, object, object) {
	t.Helper()
	id, login := a.newExitReader(t)
	a.readerGrant(t, id, append([]int64{a.job.ID}, other...))
	user, tokens := a.loginHTTP(t, login)
	return user, login, tokens
}

// newExitReader 仅通过平台账号编辑入口绑定离职当事人，由各场景提供授权依据。
func (a *formalExit52) newExitReader(t *testing.T) (int64, object) {
	t.Helper()
	key := a.db.Client.HcmPerPerson.GetX(a.ctx, a.job.PersonID).PersonKey
	registerPerson(t, key)
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "exit_reader", key
	a.call(t, editorPath+"/preview", in, 200)
	id := int64(a.call(t, editorPath+"/apply", in, 200)["id"].(float64))
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return id, login
}

// readerGrant 给新账号一份只以列明的工作为来源的直授，有效期覆盖之后的属地截止。
func (a *formalExit52) readerGrant(t *testing.T, id int64, jobs []int64) {
	t.Helper()
	q := directRequest(t, a.fixture, id, "GRANT")
	q["itemId"], q["until"] = "per.roster", time.Now().UTC().AddDate(0, 0, 10).Format(time.RFC3339)
	q["dateTo"] = time.Now().UTC().AddDate(0, 0, 8).Format(time.DateOnly)
	approval := directApproval(t, a.fixture, q)
	approval["independent"], approval["jobs"] = false, jobs
	grantDocument(t, approval)
	directCommit(t, a.fixture, q)
	binding := a.db.Client.HcmPersonBinding.Query().Where(b.UserID(id)).OnlyX(a.ctx)
	require.NotNil(t, a.db.Client.HcmDirectGrant.Query().Where(gdirect.BindingID(binding.ID)).OnlyX(a.ctx))
}

// loginHTTP 实际登录并挂上人事入口，返回可发请求的夹具和登录回执。
func (a *formalExit52) loginHTTP(t *testing.T, login object) (*fixture, object) {
	t.Helper()
	f := *a.fixture
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	body, err := json.Marshal(login)
	ensure(t, err)
	resp, err := srv.Client().Post(srv.URL+"/admin/v1/login", "application/json", bytes.NewReader(body))
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	// 仅从登录响应读取本人的业务会话。
	var tokens object
	ensure(t, json.NewDecoder(resp.Body).Decode(&tokens))
	if resp.StatusCode != http.StatusOK || tokens["access_token"] == nil {
		t.Fatal("当事人未能独立登录", resp.StatusCode)
	}
	f.login, f.token = login, tokens["access_token"].(string)
	f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, a.keys)
	return &f, tokens
}
