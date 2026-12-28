// 按 15.10 第二组复核处置身份变化及锁定持续时的终止退出。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	g71 "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	d71 "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	e71 "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// TestPER0071Terminate 未尝试也要独立核实，失权先拦，另人重核后只能关一次。
func TestPER0071Terminate(t *testing.T) {
	var other *fixture
	f, report := blocked71(t, func(x *formal0037) {
		other = x.approvalAgent(t, "terminate", "entry", "verify")
		perDirect(t, x.fixture, float64(x.maker.User.UserID), "handle")
	})
	row := f.arrivalRow42(t, report)
	id := f.x.attendance0043(t, f.registeredExecution, row)
	f.closeAttendance71(t, id)
	f.recheckStop71(t, other)
	f.alignRetention71()
	// 锁定中不能重开，释放后只许按 24 日重验。
	old := f.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID)
	other.call(t, reissuePath43, reissueRequest43(old), 409)
	lock := f.db.Client.HcmPerPeriodLock.Query().OnlyX(f.x.ctx)
	lock.Update().SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(f.x.ctx)
	reissueAttendance78(t, f.x, other, old)
	f.verifyLink71(t, id, row.EpisodeKey)
}

// closeAttendance71 使用真实工作台当前跟进版本手工办结，重开不能把它当未结项。
func (f *dateFlow41) closeAttendance71(t *testing.T, id int64) {
	item := findItem43(t, f.reader, f.docket.CaseID, id)
	q := object{"caseId": fmt.Sprint(f.docket.CaseID), "followupId": item["id"], "expectedEdition": item["edition"], "expectedVersion": item["version"], "proofRef": "attendance-24", "requestId": "settle-24"}
	require.Equal(t, "CLOSED", postFollowup38(t, f.reader, followupCall38{"close", q}, 200)["status"])
}

// recheckStop71 首位核实人收权后不能落终止，继任者重新预览，同一请求并发重试。
func (f *dateFlow41) recheckStop71(t *testing.T, other *fixture) {
	old := f.stopPreview71(t)
	db, ctx := f.db.Client, f.x.ctx
	g := db.HcmDirectGrant.Query().Where(g71.ItemID("per.terminate"), g71.UserID(int64(f.x.checkerHR.User.UserID))).OnlyX(ctx)
	g.Update().SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	f.checker.call(t, approvalPath+"change", old, 403)
	require.Equal(t, "BLOCKED", originalExecution41(t, f.x, f.docket).State)
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().OnlyX(ctx).State)
	// 重新预览，按同一请求重放并回查唯一执行结果。
	q := endRequest(f.ready)
	q["reason"], q["executionVersion"] = old["reason"], old["executionVersion"]
	call := httpCall43{other, approvalPath + "change", pendingAction(t, other, q)}
	require.Equal(t, []int{200, 200}, raceHTTP43(t, call, call))
	decision := db.HcmPerDecision.Query().Where(d71.State("COMPLETED")).OnlyX(ctx)
	require.Equal(t, "TERMINATE", decision.Kind)
	require.Equal(t, "TERMINATED", originalExecution41(t, f.x, f.docket).State)
	f.x.returned0043(t, f.docket, decision)
}

// verifyLink71 逐项读取原报到、重新发单的真实日期和本次尚需接回的差异。
func (f *dateFlow41) verifyLink71(t *testing.T, id int64, episode string) {
	db, ctx := f.db.Client, f.x.ctx
	link := db.HcmPerEvidence.Query().Where(e71.EventKey("ENTRY_REISSUE")).OnlyX(ctx)
	var fact struct {
		Day       string  // 采用的真实日
		Episode   string  // 同一次报到
		Unsettled []int64 // 需要继续跟进的原事项
	}
	require.NoError(t, json.Unmarshal(link.Basis, &fact))
	require.Equal(t, episode, fact.Episode)
	require.Equal(t, f.x.firstDay, fact.Day)
	require.Empty(t, fact.Unsettled)
	require.Equal(t, id, db.HcmPerFollowup.Query().OnlyX(ctx).ID)
	require.Equal(t, "CLOSED", db.HcmPerFollowup.GetX(ctx, id).Status)
}

// alignRetention71 清除判定与模拟企业锁同用 25 日，避免把本次真实终止误当成未来事实。
func (f *dateFlow41) alignRetention71() {
	original := f.x.platform.Materials
	f.x.platform.Materials = func(tenant int64) data.SecretRepo {
		repo := original(tenant)
		repo.Uses = data.RetentionRepo{}.At(time.Now().Add(time.Duration(f.x.offset.Load()))).Uses()
		return repo
	}
}
