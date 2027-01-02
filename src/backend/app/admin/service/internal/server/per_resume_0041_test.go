// 改期批准后的自动入职中断，后台按同一份查验依据接着办，不要求任何人再确认一次。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
)

// amended41 查验人提出的改期已经批准、后面的入职没有办成的单据。
type amended41 struct {
	*dateFlow41        // 原单和办理人
	child       object // 改期回执
}

// amend41 批准改期，期间让指定的一步失败一次。改期已经提交，页面收到的状态码由调用方核对。
func amend41(t *testing.T, code int, fail func(*ent.Client, *atomic.Bool)) *amended41 {
	t.Helper()
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	f.signVisit(t, f.reader, f.report42(t, f.x.firstDay, "到岗登记"))
	q := f.input(0, "date-resume")
	child := f.reader.call(t, datePath41+"submit", q, 200)
	approve := pendingAction(t, f.checker, approvalAction(dateDeskItem41(t, f.x, child), "APPROVE"))
	// 改期照常批准，只有后面的入职中断。
	failed := &atomic.Bool{}
	fail(f.x.db.Client, failed)
	f.checker.call(t, approvalPath+"change", approve, code)
	require.True(t, failed.Load())
	require.Equal(t, "APPLIED", f.read(t, q)["state"])
	return &amended41{f, child}
}

// failOnce 只让第一次写入失败，事务随之整体回滚。
func failOnce(failed *atomic.Bool) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !failed.Swap(true) {
				return nil, errors.New("合成入职事务中断")
			}
			return next.Mutate(ctx, m)
		})
	}
}

// failRegister 只让续办的第一步失败一次，改期批准本身照常提交。
func failRegister(db *ent.Client, failed *atomic.Bool) {
	hook := failOnce(failed)
	db.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			key, _ := m.Field(hcmcommand.FieldRequestKey)
			if text, _ := key.(string); len(text) > 10 && text[:10] == "date-auto-" {
				return hook(next).Mutate(ctx, m)
			}
			return next.Mutate(ctx, m)
		})
	})
}

// age 把原单和改期的落实时间都改早两分钟。
func (a *amended41) age(t *testing.T) {
	t.Helper()
	db, ctx := a.x.db.Client, a.x.ctx
	ageExecution(t, db, originalExecution41(t, a.x, a.docket).ID)
	n := db.HcmExecution.Update().Where(hcmexecution.RevisionID(childRevision41(t, a.x, a.child))).
		SetFinishedAt(time.Now().UTC().Add(-2 * time.Minute)).SaveX(ctx)
	require.Equal(t, 1, n)
}

// autoCommands 改期续办登记过的命令，同一次改期最多一条。
func (a *amended41) autoCommands(t *testing.T) int {
	t.Helper()
	return a.x.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKeyHasPrefix("date-auto-")).CountX(a.x.ctx)
}

// requireEntered 新日期当天只入职一次，操作人仍是查验人。
func (a *amended41) requireEntered(t *testing.T) {
	t.Helper()
	a.checkEntry(t, a.child)
	require.Equal(t, 1, a.autoCommands(t))
	db, ctx := a.x.db.Client, a.x.ctx
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKeyHasPrefix("date-auto-")).OnlyX(ctx)
	for _, row := range resumeEvents(t, db) {
		requireResumeEvent(t, row, cmd)
	}
	a.x.untouched(t)
	require.Equal(t, 1, db.HcmPerEmployment.Query().Where(j.RevisionID(a.before.ID)).CountX(ctx))
}

// TestPER0041ResumeChecking 续办已经登记、正式入职中断的，后台沿用原登记办完。
func TestPER0041ResumeChecking(t *testing.T) {
	a := amend41(t, 200, func(db *ent.Client, failed *atomic.Bool) { db.HcmPerEmployment.Use(failOnce(failed)) })
	require.Equal(t, "CHECKING", originalExecution41(t, a.x, a.docket).State)
	a.x.untouched(t)
	// 满一分钟后用原登记办完。
	a.age(t)
	a.x.resumed(t)
	require.Len(t, resumeEvents(t, a.x.db.Client), 1)
	a.requireEntered(t)
}

// TestPER0041ResumeUnregistered 改期获批后第一步就中断的，没有留下命令，后台补登记后办完。
func TestPER0041ResumeUnregistered(t *testing.T) {
	a := amend41(t, 503, failRegister)
	e := originalExecution41(t, a.x, a.docket)
	require.Equal(t, "READY", e.State)
	require.EqualValues(t, 0, e.AttemptNo)
	require.Zero(t, a.autoCommands(t))
	a.x.untouched(t)
	require.Zero(t, a.autoCommands(t))
	// 满一分钟后先补登记再办完。
	a.age(t)
	a.x.resumed(t)
	a.requireEntered(t)
}

// TestPER0041ResumeUnregisteredRevoked 查验人的到岗办理权已收回时不代办，原单转受阻。
func TestPER0041ResumeUnregisteredRevoked(t *testing.T) {
	a := amend41(t, 503, failRegister)
	db, ctx := a.x.db.Client, a.x.ctx
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute"), hcmdirectgrant.UserID(int64(a.x.maker.User.UserID))).OnlyX(ctx)
	r := directRequest(t, a.x.fixture, float64(g.UserID), "REVOKE")
	r["recordId"], r["recordVersion"] = g.ID, g.Version
	directCommit(t, a.x.fixture, r)
	a.age(t)
	a.x.resumed(t)
	// 没有派发过，受阻依据登记在查验人名下。
	e := originalExecution41(t, a.x, a.docket)
	require.Equal(t, "BLOCKED", e.State)
	require.EqualValues(t, 0, e.AttemptNo)
	require.Zero(t, db.HcmPerEmployment.Query().Where(j.RevisionID(a.before.ID)).CountX(ctx))
	require.Equal(t, 1, a.autoCommands(t))
}

// TestPER0041ResumeMaker 经办人提出的改期没有查验依据，到了新日期也只等到岗确认，后台不代办。
func TestPER0041ResumeMaker(t *testing.T) {
	f := beginDate41(t, 1)
	q := f.input(0, "date-maker")
	child := f.reader.call(t, datePath41+"submit", q, 200)
	f.approve(t, child)
	a := &amended41{f, child}
	a.age(t)
	a.x.untouched(t)
	e := originalExecution41(t, a.x, a.docket)
	require.Equal(t, "READY", e.State, fmt.Sprint(e.AttemptNo))
	require.Zero(t, a.autoCommands(t))
}

// TestPER0041ResumeKeys 密钥没有登记时核对不了密封资料，单据保持核对中，不能误记成受阻。
func TestPER0041ResumeKeys(t *testing.T) {
	a := amend41(t, 200, func(db *ent.Client, failed *atomic.Bool) { db.HcmPerEmployment.Use(failOnce(failed)) })
	a.age(t)
	before, installed := originalExecution41(t, a.x, a.docket), a.x.platform.Materials
	a.x.platform.Materials = func(tenant int64) data.SecretRepo {
		store := installed(tenant)
		store.Keys = nil
		return store
	}
	n, err := a.x.resumeOnce(t.Context())
	require.ErrorIs(t, err, data.ErrPERDependency)
	require.Zero(t, n)
	requirePostponed(t, a.x.db.Client, before)
	// 登记好密钥后照常办完。
	a.x.platform.Materials = installed
	a.x.resumed(t)
	a.requireEntered(t)
}
