// 名册的撤权、实际选账、故障和受理回滚均通过当前接口复核。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	// 测试使用隔离账号和组织。
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERRosterRevoke 独立审批人取得查阅权限后仍不得改备注，撤权立即生效。
func TestPERRosterRevoke(t *testing.T) {
	a, spec := liveRoster(t)
	grant := perDirect(t, a.fixture, a.account, "roster")
	q := object{"day": spec["arrivalDate"]}
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	a.checker.call(t, rosterPath+"detail", target, 200)
	a.checker.call(t, rosterPath+"note", object{"target": target, "requestId": "edit", "expectedVersion": "1", "updateMask": "note", "note": "未授权"}, 403)
	// 同一账号再次登录不能继承原快照。
	other := perLoginHTTP(t, a.checker, a.checker.login)
	other.call(t, rosterPath+"detail", target, 409)
	revoke := directRequest(t, a.fixture, a.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	a.checker.call(t, rosterPath+"detail", target, 403)
	denyRoster(t, other, q)
}

// TestPERRosterAudit 回滚命令、事件和备注，原请求可重试且同号异义冲突。
func TestPERRosterAudit(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmCommand.Query().CountX(ctx)
	events := db.HcmEvent.Query().CountX(ctx)
	fail := failOnboardAudit(a)
	a.reader.call(t, rosterPath+"note", in, 503)
	if !fail.Load() || db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 || db.HcmCommand.Query().CountX(ctx) != before || db.HcmEvent.Query().CountX(ctx) != events {
		t.Fatal("失败未整笔回滚")
	}
	// 同号重送不重复推进版本。
	a.reader.call(t, rosterPath+"note", in, 200)
	a.reader.call(t, rosterPath+"note", in, 200)
	in["note"] = "同号不同内容"
	a.reader.call(t, rosterPath+"note", in, 409)
	if db.HcmEvent.Query().CountX(ctx) != events+1 || db.HcmCommand.Query().CountX(ctx) != before+1 {
		t.Fatal("重复记账")
	}
}

// TestPERRosterDependency 组织目录读取失败不可回填旧明细。
func TestPERRosterDependency(t *testing.T) {
	a, spec := liveRoster(t)
	target := noteInput(t, a, spec["arrivalDate"])["target"].(object)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	provision := db.HcmProvision.Query().OnlyX(ctx)
	db.HcmProvision.UpdateOne(provision).SetState("INACTIVE").ExecX(ctx)
	out := a.reader.call(t, rosterPath+"detail", target, 503)
	raw, err := json.Marshal(out)
	ensure(t, err)
	if bytes.Contains(raw, []byte("P0007")) || out["items"] != nil {
		t.Fatal("故障回填了旧记录")
	}
	// 恢复后允许从首屏重新取得当前值。
	db.HcmProvision.UpdateOne(provision).SetState("ACTIVE").ExecX(ctx)
	checkDaily(t, a, rosterQuery(t, a.reader, object{"day": spec["arrivalDate"]}))
}

// rosterBook 为查阅人批准另一账套，不额外授予名册。
func rosterBook(t *testing.T, a *approvalEnv) any {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	org := db.OrgUnit.Query().Where(orgunit.Code("B")).OnlyIDX(ctx)
	id := db.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	member := db.Membership.Query().Where(membership.UserID(id)).OnlyIDX(ctx)
	epoch := db.HcmAccountEpoch.GetX(ctx, int64(id)).Version
	b := object{"tenantId": 1, "operatorId": 1, "memberId": 1, "epoch": 1, "approvalId": "grant-book", "orgId": org,
		"from": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), "until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"adminId": id, "adminMemberId": member, "adminEpoch": epoch, "business": "HR", "purpose": "PRIMARY", "includeChildren": true, "evidence": "独立核准"}
	// 原件只进测试临时目录。
	path := filepath.Join(t.TempDir(), "approved.json")
	raw, err := json.Marshal([]object{b})
	ensure(t, err)
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", path)
	return a.call(t, "books", bookPayload(b, "ROSTER"), 200)["id"]
}

// TestPERRosterSwitch 同一会话来回切换，不允许复用旧请求和旧页。
func TestPERRosterSwitch(t *testing.T) {
	a, spec := liveRoster(t)
	b := rosterBook(t, a)
	f := a.reader
	in := noteInput(t, a, spec["arrivalDate"])
	old := *f
	f.token = f.call(t, "books/select", object{"bookId": b}, 200)["access_token"].(string)
	old.call(t, rosterPath+"note", in, 401)
	f.call(t, rosterPath+"detail", in["target"].(object), 403)
	// 切回原账套也必须重新签发快照。
	f.token = f.call(t, "books/select", object{"bookId": fmt.Sprint(a.book.ID)}, 200)["access_token"].(string)
	f.call(t, rosterPath+"detail", in["target"].(object), 409)
	checkDaily(t, a, rosterQuery(t, f, object{"day": spec["arrivalDate"]}))
}
