// 真实断连、换请求号、切账，以及 Holo 成员关系独立性。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	// 使用已核准的同企业第二分支账套。
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPEROnboardReplay 提交成功但客户端未收到任何回执，重试原请求和换号不产生第二份事实。
func TestPEROnboardReplay(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	q := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	disconnectOnboard(t, a.reader, q)
	restartPersonnel(t, a.reader)
	if a.reader.call(t, approvalPath+"change", q, 200)["execution"] != "APPLIED" {
		t.Fatal("断连后没有持久回执")
	}
	// 旧版本不能用新请求号重新派发。
	q["requestId"] = rand.Text()
	a.reader.call(t, approvalPath+"change", q, 409)
	otherBookReplay(t, a, q)
	verifyOnboard(t, a)
}

// disconnectOnboard 下游已完成写入后主动断开回环连接，不发送 HTTP 响应。
func disconnectOnboard(t *testing.T, f *fixture, q object) {
	t.Helper()
	var committed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		buffer := httptest.NewRecorder()
		f.http.ServeHTTP(buffer, r)
		// 仅确认后端成功，不把响应传回客户端。
		committed.Store(buffer.Code == 200)
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	code, _ := personnelPost(srv, f.token, approvalPath+"change", q)
	if code != 0 || !committed.Load() {
		t.Fatal("未复现服务完成后回执丢失", code)
	}
}

// otherBookReplay 真实开立另一分支账套，切换后不允许复用原单。
func otherBookReplay(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.OrgUnit.Query().Where(orgunit.Code("B")).OnlyIDX(ctx)
	b := object{"tenantId": 1, "operatorId": 1, "memberId": 1, "epoch": 1, "approvalId": "grant-next", "orgId": id,
		"from": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), "until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"adminId": 1, "adminMemberId": 1, "adminEpoch": 1, "business": "HR", "purpose": "PRIMARY", "includeChildren": true, "evidence": "独立核准第二本账"}
	// 开账材料从独立的临时源读取。
	path := filepath.Join(t.TempDir(), "approved.json")
	raw, err := json.Marshal([]object{b})
	ensure(t, err)
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", path)
	// 复用原登录选账，不能拿原账套编号探测业务内容。
	opened := a.call(t, "books", bookPayload(b, "PER02"), 200)
	a.token = a.call(t, "books/select", object{"bookId": opened["id"]}, 200)["access_token"].(string)
	a.call(t, approvalPath+"change", q, 404)
}

// TestPEROnboardAccount 改动 Holo 账号的部门和岗位不会替员工建立任职。
func TestPEROnboardAccount(t *testing.T) {
	a := onboardSetup(t)
	onboardFixture(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	member := db.Membership.Query().FirstIDX(ctx)
	job := db.Position.Query().FirstIDX(ctx)
	db.MembershipOrgUnit.Create().SetTenantID(1).SetMembershipID(member).SetOrgUnitID(4001).ExecX(ctx)
	db.MembershipPosition.Create().SetTenantID(1).SetMembershipID(member).SetPositionID(job).ExecX(ctx)
	if db.HcmPerPerson.Query().CountX(ctx) != 0 || db.HcmPerEmployment.Query().CountX(ctx) != 0 || db.HcmPerSegment.Query().CountX(ctx) != 0 || db.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("平台关联被误作任职")
	}
}
