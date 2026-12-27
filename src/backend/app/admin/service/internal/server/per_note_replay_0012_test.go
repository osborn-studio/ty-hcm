// 名册页凭据失效后，同键备注仅允许回查原工作，不能绕过在职和备注授权。
package server_test

import (
	"crypto/rand"
	"maps"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0012NoteNextDay 使用同一账套相邻两天的实际业务日重验备注命令。
func TestPER0012NoteNextDay(t *testing.T) {
	a := rosterFixture(t)
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	priorRosterSample(t, a, yesterday)
	// 保持保存时的账套时区，按实际业务时钟跨日，不能把同一时刻换算到明天作为写入日。
	changeNoteDay12(t, a, "UTC")
	clock := &formalClock0037{zone: time.UTC}
	a.db.Client.HcmTenantGuard.Intercept(ent.InterceptFunc(clock.shift0037))
	// 合成时钟前移一天后授权仍须有效，本用例只验跨日回查，不验授权到期。
	extendNoteGrants12(t, a)
	first := clock.today0037()
	q := noteInput(t, a, first)
	out := a.reader.call(t, rosterPath+"note", q, 200)
	// 只切换隔离账套的业务日，仍为相同账号、绑定、完整主职和备注权限。
	clock.choose0037(t, time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly))
	fresh := oneRoster(t, rosterQuery(t, a.reader, object{"day": first}))
	if fresh["key"] == out["key"] || fresh["version"] != "1" {
		t.Fatal("未跨越名册页有效日或首次保存失败")
	}
	checkNextDay12(t, a, q, fresh, clock)
	revokeNote12(t, a)
	a.reader.call(t, rosterPath+"note", q, 403)
}

// noteDays12 按当前 UTC 小时选两个时区，使账套日期前进一天，无需依赖测试进程所在时区。
func noteDays12(t *testing.T, a *approvalEnv) (string, string) {
	t.Helper()
	now := time.Now().UTC()
	before, after := "UTC", "Pacific/Kiritimati"
	if now.Hour() < 11 {
		before, after = "Etc/GMT+12", "UTC"
	}
	changeNoteDay12(t, a, before)
	return accessFixtureDay(t, now, before), after
}

// changeNoteDay12 修改隔离账套的日界，仍由服务端从主库决定当前业务日。
func changeNoteDay12(t *testing.T, a *approvalEnv, zone string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmBook.UpdateOneID(a.book.ID).SetTimeZone(zone).ExecX(ctx)
}

// extendNoteGrants12 把当前查阅人的直授有效期推后，避免合成时钟把观察日推到授权到期之后。
func extendNoteGrants12(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	until := time.Now().UTC().Add(72 * time.Hour)
	a.db.Client.HcmDirectGrant.Update().Where(hcmdirectgrant.UserID(int64(id)), hcmdirectgrant.RevokedAtIsNil()).
		SetValidUntil(until).ExecX(ctx)
}

// checkNextDay12 回查返回当前可见行，不提升旧凭据为新写权限。
func checkNextDay12(t *testing.T, a *approvalEnv, q, fresh object, clock *formalClock0037) {
	t.Helper()
	before := legacyCounts18(t, a.fixture)
	got := a.reader.call(t, rosterPath+"note", q, 200)
	if got["key"] != fresh["key"] || got["version"] != "1" || got["note"] != q["note"] || got["name"] != nil {
		t.Fatal("回查未返回原工作当前可见的受理结果")
	}
	// 同键改内容报冲突，旧页换新键仍不能提交。
	bad := maps.Clone(q)
	bad["note"] = "再次改动"
	a.reader.call(t, rosterPath+"note", bad, 409)
	bad["requestId"] = rand.Text()
	a.reader.call(t, rosterPath+"note", bad, 404)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("跨日重放新增受理或事件")
	}
	// 回查断言完成后恢复原业务日，撤权和独立查阅仍走真实入口，不借合成时钟跳过会话核对。
	clock.choose0037(t, time.Now().UTC().Format(time.DateOnly))
	verifyNote0012(t, a, q, q)
}

// revokeNote12 仅撤备注权，保留原账套和名册查看权限。
func revokeNote12(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.note")).OnlyX(ctx)
	req := directRequest(t, a.fixture, g.UserID, "REVOKE")
	req["recordId"], req["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, req)
}

// TestPER0012NoteNoPrimary 跨日后原观察日仍能看见已结束工作，也不得据人员号回查备注。
func TestPER0012NoteNoPrimary(t *testing.T) {
	a := rosterFixture(t)
	priorRosterSample(t, a, time.Now().UTC().AddDate(0, 0, -1))
	first, next := noteDays12(t, a)
	q := noteInput(t, a, first)
	a.reader.call(t, rosterPath+"note", q, 200)
	// 原始任职只到首日。切换到账套次日后仍可查询首日事实。
	day, err := time.Parse(time.DateOnly, first)
	ensure(t, err)
	endRosterSample(t, a, day.AddDate(0, 0, 1))
	changeNoteDay12(t, a, next)
	oneRoster(t, rosterQuery(t, a.reader, object{"day": first}))
	before := legacyCounts18(t, a.fixture)
	a.reader.call(t, rosterPath+"note", q, 403)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("原主职结束后重放仍写入受理或事件")
	}
}
