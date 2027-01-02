// 正式入职、终止和离职流程接正式清除记录和正式逐处核对。业务事实不手插，结论不预置。
// 暂存清理作业也由准备人和核对人正式登记，不往库里直接插。
package server_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/app/admin/service/internal/service"
)

// formalLedger 在正式库上首次启用清除记录。
func formalLedger(t *testing.T, x *formal0037) *data.PurgeLedger {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	require.NoError(t, os.Mkdir(dir, 0700))
	store, err := purgelog.Open(dir)
	require.NoError(t, err)
	for _, tenant := range x.keys.Tenants() {
		created, err := data.RegisterPurgeLedger(x.ctx, x.db.Client, store, tenant)
		require.NoError(t, err)
		require.True(t, created)
	}
	return data.NewPurgeLedger(store, x.keys)
}

// ledgerSweep 执行一轮正式清除。不在清除范围的资料仍报待处理，其他错误不接受。
func ledgerSweep(t *testing.T, x *formal0037, j *data.PurgeLedger, at time.Time) int {
	t.Helper()
	n, err := service.RunDuePurgesWith(x.ctx, x.db.Client, x.keys, service.DuePurgeDeps{At: at, Journal: j})
	if err != nil {
		require.True(t, errors.Is(err, data.ErrPurgePending), "%v", err)
	}
	return n
}

// registerSweep 由准备人和核对人正式登记暂存清理作业。授权只有一天，要在推进日期之前办。
func registerSweep(t *testing.T, x *formal0037) {
	t.Helper()
	x.confirmDraft11(t, x.maker, x.checkerHR, sweepDraft27(t, x.approvalEnv, 1, true))
}

// sweepParts 按登记好的作业清掉已归单的上传分块，与每分钟的后台任务相同。
func sweepParts(t *testing.T, x *formal0037, at time.Time) {
	t.Helper()
	done, err := service.RunDueUploadSweeps(x.ctx, x.db.Client, x.keys, at)
	require.NoError(t, err)
	require.Positive(t, done)
}

// purgedCount 指定资料中密文已经不在的件数。
func purgedCount(x *formal0037, ids []int64) int {
	return x.db.Client.HcmPerSecret.Query().Where(s.IDIn(ids...), s.EraseState("PURGED"), s.PurgedAtNotNil(), s.CipherIsNil(), s.ObjectKeyIsNil()).CountX(x.ctx)
}

// TestLedgerFormalHTTP 未到岗终止满三十天后，证件和银行卡的密文按正式核对清除。
func TestLedgerFormalHTTP(t *testing.T) {
	c := newCleanup56(t)
	registerSweep(t, c.x)
	j := formalLedger(t, c.x)
	day, err := time.Parse(time.DateOnly, c.x.today0037())
	require.NoError(t, err)
	ids := c.viewable(t)
	// 三十天内一件都不清。
	c.x.choose0037(t, day.AddDate(0, 0, 10).Format(time.DateOnly))
	require.Zero(t, ledgerSweep(t, c.x, j, time.Now().Add(time.Duration(c.x.offset.Load())).UTC()))
	require.Zero(t, purgedCount(c.x, ids))
	c.x.choose0037(t, day.AddDate(0, 0, 31).Format(time.DateOnly))
	at := time.Now().Add(time.Duration(c.x.offset.Load())).UTC()
	// 号码先清掉。上传分块还在时，两份原件到期也不清。
	require.Positive(t, ledgerSweep(t, c.x, j, at))
	require.Zero(t, purgedCount(c.x, ids))
	sweepParts(t, c.x, at)
	require.Equal(t, len(ids), ledgerSweep(t, c.x, j, at))
	require.Equal(t, len(ids), purgedCount(c.x, ids))
	// 不可逆标记仍在，重跑不再清除。
	require.Equal(t, c.markers, c.x.db.Client.HcmPerSecret.Query().Where(s.MarkerNotNil()).CountX(c.x.ctx))
	require.Zero(t, ledgerSweep(t, c.x, j, at.Add(time.Hour)))
	c.readCleared(t, day)
}

// viewable 清除前，经办人打开原单能看到两份照片。返回全部证卡原件的编号。
func (c *cleanup56) viewable(t *testing.T) []int64 {
	t.Helper()
	page := c.openEntry(t)
	require.Len(t, page["originals"], 2)
	require.NotContains(t, cfgJSON(t, page["cleared"]), "已清除")
	ids := make([]int64, 0, len(c.assets))
	for _, asset := range c.assets {
		ids = append(ids, asset.SecretID)
	}
	return ids
}

// openEntry 经办人从页面接口打开已终止的原单。
func (c *cleanup56) openEntry(t *testing.T) object {
	t.Helper()
	return c.a.officer.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(c.a.docket.CaseID), "purpose": "DETAIL"}, 200)
}

// readCleared 经办人重新打开原单，两种照片都显示已清除，也不再给查看入口。日期调回登录授权还有效的当天。
func (c *cleanup56) readCleared(t *testing.T, day time.Time) {
	t.Helper()
	c.x.choose0037(t, day.Format(time.DateOnly))
	page := c.openEntry(t)
	cleared := page["cleared"].(object)
	for _, category := range []string{"ID_BOTH", "BANK_CARD"} {
		require.Contains(t, cleared[per.OriginalField(category)], "已清除")
	}
	require.Empty(t, page["originals"])
}

// formalLeaver 同一人先后入职两家公司，第一份工作已确认离职。返回离职办理和仍在职的工作。
func formalLeaver(t *testing.T) (*formalExit52, *ent.HcmPerEmployment) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(items []object) []object { return followupHandleExtend(formalExitCatalog52(items)) }})
	registerSweep(t, x)
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	a.grant52(t, a.maker.User.UserID, "handle")
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	return a, second
}

// TestLedgerFormalExit 两家公司各有一份工作。第一份离职结清满六个月后清除，另一份在职的资料仍能打开。
func TestLedgerFormalExit(t *testing.T) {
	a, second := formalLeaver(t)
	x := a.formal0037
	// 首次启用后，未结清和没到期都不清。
	j := formalLedger(t, x)
	due, err := (per.RetentionClock{Zone: a.book.TimeZone}).Work(a.last.Format(time.DateOnly), per.ExitCorrection{})
	require.NoError(t, err)
	require.Zero(t, ledgerSweep(t, x, j, due.At))
	a.checkRetained56(t)
	pending := x.db.Client.HcmPerFollowup.Query().Where(f.EmploymentID(a.job.ID), f.Routing("MANUAL"), f.Status("VERIFY"), f.ClosedAtIsNil(),
		f.Edition(1), f.SupersededAtIsNil(), f.ProofRefNEQ("")).Order(ent.Asc(f.FieldID)).IDsX(x.ctx)
	a.settledInput56(t, a.settlementItems56(t, pending))
	require.Zero(t, ledgerSweep(t, x, j, due.At.Add(-time.Nanosecond)))
	a.checkRetained56(t)
	// 同一工作的号码先清掉。两份原件的上传分块还在，即使到期也不清。
	require.Positive(t, ledgerSweep(t, x, j, due.At))
	a.checkRetained56(t)
	// 分块由每分钟的暂存清理任务先行清掉。
	sweepParts(t, x, due.At)
	// 到期后两份原件都清掉，另一公司的两份仍能用原密钥打开。
	require.Equal(t, 2, ledgerSweep(t, x, j, due.At))
	require.Equal(t, 2, purgedCount(x, a.originals56(t, a.job)))
	a.openOther56(t, second)
	require.Zero(t, ledgerSweep(t, x, j, due.At.Add(time.Hour)))
}
