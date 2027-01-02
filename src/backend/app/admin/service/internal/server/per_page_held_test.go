// 离职资料到了清除日还有事项没结清时，名册详情不再给原件，离职单写明差哪一项。
package server_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// heldCatalog 名册经办既看证件和银行卡照片，也更新自己的离职交接。
func heldCatalog(items []object) []object {
	rows := detailCatalog5(formalExitCatalog52(items))
	for _, row := range rows {
		if row["action"] == "handle" {
			row["profile"].(object)["fields"].(object)["handover"] = []string{"read", "write"}
		}
	}
	return rows
}

// longGrant 授权盖过六个月的保留期，不能让授权过期掩盖资料到期。
func (x *formal0037) longGrant(t *testing.T, action string) {
	t.Helper()
	end := companyNow(t).AddDate(0, 7, 2)
	q := directRequest(t, x.fixture, x.maker.User.UserID, "GRANT")
	q["itemId"] = "per." + action
	q["until"], q["dateTo"] = end.UTC().Format(time.RFC3339), end.Format(time.DateOnly)
	grantDocument(t, directApproval(t, x.fixture, q))
	directCommit(t, x.fixture, q)
}

// alignRetention 查看资料的期限和业务日用同一个钟。不然推进到清除日后，仍按真实时间放行。
func (x *formal0037) alignRetention() {
	original := x.platform.Materials
	x.platform.Materials = func(tenant int64) data.SecretRepo {
		repo := original(tenant)
		repo.Uses = data.RetentionRepo{}.At(x.now()).Uses()
		return repo
	}
}

// now 业务钟的当前时刻。
func (x *formal0037) now() time.Time {
	return time.Now().Add(time.Duration(x.offset.Load())).UTC()
}

// exitedDetail 从当天的已离职名册打开这份工作，返回查询条件和详情。
func (x *formal0037) exitedDetail(t *testing.T) (object, object) {
	t.Helper()
	q := object{"day": x.today0037(), "tab": "EXITED"}
	p := x.reader.call(t, dailyPath61+"list", q, 200)
	require.Len(t, p["items"], 1)
	q["snapshot"], q["key"] = p["snapshot"], p["items"].([]any)[0].(object)["key"]
	v := x.reader.call(t, dailyPath61+"detail", q, 200)
	return q, v["items"].([]any)[0].(object)
}

// heldExit 办完入职、离职和确认，七项核查都还没结果。
func heldExit(t *testing.T) *formalExit52 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: heldCatalog})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	x.longGrant(t, "handle")
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	x.alignRetention()
	return a
}

// settle 办结清单中的几项。清单不保证先后，这里把工资排到最后。
func (a *formalExit52) settle(t *testing.T, from, to int) {
	t.Helper()
	detail := postFollowup38(t, a.reader, followupCall38{"detail", object{"caseId": a.ready["caseId"]}}, 200)
	var items []object
	for _, raw := range detail["items"].([]any) {
		items = append(items, raw.(object))
	}
	require.Len(t, items, 7)
	slices.SortStableFunc(items, func(a, b object) int {
		return strings.Compare(rank(a), rank(b))
	})
	a.settledInput56(t, items[from:to])
}

// rank 排序用，工资最后。
func rank(item object) string {
	if item["kind"] == "PAY" {
		return "2"
	}
	return "1"
}

// TestPERPageHeldOriginals 到期当天起详情不给照片入口，旧入口也打不开，办结后照常清除。
func TestPERPageHeldOriginals(t *testing.T) {
	a := heldExit(t)
	due, err := (per.RetentionClock{Zone: a.book.TimeZone}).Work(a.last.Format(time.DateOnly), per.ExitCorrection{})
	ensure(t, err)
	day := due.At.In(a.zone)
	// 前一天还在保留期内，证件和银行卡照片都能打开。
	a.choose0037(t, day.AddDate(0, 0, -1).Format(time.DateOnly))
	q, row := a.exitedDetail(t)
	require.NotEmpty(t, row["photoTargets"])
	old := row["photoTargets"].([]any)[0].(object)
	a.openPhoto(t, q, old, 200)
	// 当天零点起关闭。工资等其他内容照常可以查看，也不能写成已经清除。
	a.choose0037(t, day.Format(time.DateOnly))
	q, row = a.exitedDetail(t)
	require.NotContains(t, row, "photoTargets")
	require.NotContains(t, row, "photos")
	require.NotEmpty(t, a.openMasked16(t, q, row, "salary"))
	require.NotContains(t, row["fields"], "identity.clearedOn")
	a.openPhoto(t, q, old, 403)
	a.clearedOn(t, day)
}

// openPhoto 用给定的入口取一次照片。
func (a *formalExit52) openPhoto(t *testing.T, q, target object, code int) {
	t.Helper()
	body := object{"caseId": target["caseId"], "assetId": target["assetId"], "edition": target["edition"], "daily": q}
	a.reader.call(t, verifyPath+"material/view", body, code)
}

// clearedOn 全部办结后跑一次清除，详情写的是业务钟当天，不是机器日期。
func (a *formalExit52) clearedOn(t *testing.T, day time.Time) {
	t.Helper()
	a.settle(t, 0, 7)
	_, err := service.RunDuePurgesWith(a.ctx, a.db.Client, a.keys, service.DuePurgeDeps{At: a.now(), Now: a.now, Journal: newJournalServer56()})
	if err != nil {
		require.ErrorIs(t, err, data.ErrPurgePending)
	}
	_, row := a.exitedDetail(t)
	for _, key := range []string{"identity.clearedOn", "bank.clearedOn"} {
		require.Equal(t, day.Format(time.DateOnly), row["fields"].(object)[key])
	}
}

// TestPERPageHoldReason 都没核对时只写还没核对，只剩工资时写明是工资。
func TestPERPageHoldReason(t *testing.T) {
	a := heldExit(t)
	require.Equal(t, "还没核对", pageList1(t, a.reader, "exits", object{})["purgeHold"])
	a.settle(t, 0, 6)
	require.Equal(t, "PAY", a.db.Client.HcmPerFollowup.Query().Where(f.EmploymentID(a.job.ID), f.Status("VERIFY")).OnlyX(a.ctx).Kind)
	require.Equal(t, "工资还没核对", pageList1(t, a.reader, "exits", object{})["purgeHold"])
}
