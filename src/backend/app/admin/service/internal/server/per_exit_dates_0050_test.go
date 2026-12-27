// 离职办理和执行读取相同的核准锁期，改期只核对实际改写的日期。
package server_test

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// exitDates0050 用实际办理页版本查证原公司和雇佣。
type exitDates0050 struct {
	*closing0017                 // 实际入职及离职批准。
	page         data.DocketPage // 当前办理页。
	actor        roles.Actor     // 发起人。
}

// dateSource0050 登记和待确认安排沿用 0051 的合成数据，雇佣和批准由正式流程产生。
func dateSource0050(t *testing.T) *exitDates0050 {
	t.Helper()
	a := exitSetup(t)
	a.exitApproved(t, a.exitSource(t, exitList()))
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := a.db.Client.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)
	d, _ := a.exitRows0051(t, r, "PENDING")
	page := data.DocketPage{Case: d.CaseID, Revision: r.ID, Version: d.Version, OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch}
	return &exitDates0050{&closing0017{termEnv: a, row: r}, page, issueInput(t, a.approvalEnv, r).actor}
}

// read0050 每次独立取企业锁和原单，不复用前次的锁期快照。
func (a *exitDates0050) read0050(t *testing.T, aliases map[string]string) (per.ExitDateBasis, error) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	var b per.ExitDateBasis
	result := roles.AttemptTransaction(ctx, a.db.Client, func(tx *ent.Tx) error {
		d, err := a.page.Lock(ctx, tx, a.actor)
		if err != nil {
			return err
		}
		// 这份工作自昨日入职后没有其他生效变动。
		q := perstore.ExitDateReview{At: time.Now().UTC(), Aliases: aliases, Effective: []per.ExitMovement{}}
		b, err = q.Load(ctx, tx, d)
		return err
	})
	return b, result.Err
}

// dates0050 原工作没有预定止日，不得以待确认的离职日期裁切查锁范围。
func (a *exitDates0050) dates0050(t *testing.T) per.ExitDateBasis {
	t.Helper()
	b, err := a.read0050(t, map[string]string{})
	ensure(t, err)
	if b.First != a.day.AddDate(0, 0, -1).Format(time.DateOnly) || b.Until != "" {
		t.Fatal("未采用原雇佣期间", b)
	}
	return b
}

// TestPER0050LockBusiness 入职、异动、调动和其他公司的锁期不影响本次离职。
func TestPER0050LockBusiness(t *testing.T) {
	a := dateSource0050(t)
	a.lockBusiness(t, "ENTRY", a.day)
	a.lockBusiness(t, "MOVE", a.day)
	a.lockBusiness(t, "TRANSFER", a.day)
	a.companyLock0017(t, "co2", "EXIT", a.day)
	b := a.dates0050(t)
	if first, err := b.Check(b.First); err != nil || first != b.First || len(b.Locked) != 0 {
		t.Fatal("无关的锁期阻拦离职", b, first, err)
	}
	// 含当日、次日和较远的未知旧码，最早可填日必须经过最后一把适用锁。
	a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, -1))
	a.lockBusiness(t, "PER", a.day)
	a.lockBusiness(t, "OFFBOARD", a.day.AddDate(0, 0, 3))
	b = a.dates0050(t)
	if first, err := b.Check(b.First); !errors.Is(err, orgfacts.ErrConflict) || first != a.day.AddDate(0, 0, 4).Format(time.DateOnly) || len(b.Locked) != 3 {
		t.Fatal("遗漏适用的离职锁期", b, first, err)
	}
}

// TestPER0052LockBusiness 只重查改期或取消实际改写的部分，撤锁后再审不沿用旧结果。
func TestPER0052LockBusiness(t *testing.T) {
	a := dateSource0050(t)
	a.lockBusiness(t, "ENTRY", a.day)
	a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, -1))
	later := a.day.AddDate(0, 0, 3)
	lock := a.lockBusiness(t, "OFFBOARD", later)
	b := a.dates0050(t)
	ensure(t, b.CheckChange(b.First, later.AddDate(0, 0, -1).Format(time.DateOnly)))
	// 两种动作均须经过后段锁，只有未改写到它的短延期能办。
	for _, next := range []string{"", later.Format(time.DateOnly)} {
		if err := b.CheckChange(b.First, next); !errors.Is(err, orgfacts.ErrConflict) {
			t.Fatal("取消或延后时漏过历史锁", next, err)
		}
	}
	// 仅撤掉后段锁，截止前仍有离职锁，截止后另有入职锁。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	b = a.dates0050(t)
	ensure(t, b.CheckChange(b.First, ""))
	ensure(t, b.CheckChange(b.First, later.Format(time.DateOnly)))
}

// TestPER0050LockSigners 原核准双方若已归为同一人，不能拿该政策计算可填日期。
func TestPER0050LockSigners(t *testing.T) {
	a := dateSource0050(t)
	lock := a.lockBusiness(t, "EXIT", a.day)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	policy := db.HcmPerPolicy.GetX(ctx, lock.PolicyID)
	maker := db.HcmPersonBinding.GetX(ctx, *policy.MakerBindingID)
	checker := db.HcmPersonBinding.GetX(ctx, *policy.CheckerBindingID)
	b, err := a.read0050(t, map[string]string{checker.PersonKey: maker.PersonKey})
	if !errors.Is(err, flow.ErrConflict) || b.First != "" || len(b.Locked) != 0 {
		t.Fatal("核准人员已合并仍返回离职日期", b, err)
	}
	// 尚未核实别名不能等同于核实后没有归并。
	if _, err = a.read0050(t, nil); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("缺失别名快照仍能读取日期", err)
	}
}
