// 定时循环须按数据库时刻领取到期任务并真正停用待激活专号。
package main

import (
	"context"
	"crypto/rand"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	membership "go-wind-admin/app/admin/service/internal/data/ent/membership"
	u "go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// expiryClockTest 在真实查询结果上给数据库控制行时刻加偏移。
type expiryClockTest struct {
	offset atomic.Int64 // 相对数据库时刻的纳秒偏移
}

// shift 只改控制行返回的时刻，不替换企业、版本或业务事实。
func (c *expiryClockTest) shift(next ent.Querier) ent.Querier {
	return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
		v, err := next.Query(ctx, q)
		rows, ok := v.([]struct {
			Version int64     // 实际控制行
			Stamp   time.Time // 数据库时钟
		})
		if err == nil && ok && len(rows) == 1 && !rows[0].Stamp.IsZero() {
			rows[0].Stamp = rows[0].Stamp.Add(time.Duration(c.offset.Load()))
		}
		return v, err
	})
}

// TestPersonnelEntryExpiryLoopStopsDueAccount 定时循环按数据库时刻领取任务并停用到期账号。
func TestPersonnelEntryExpiryLoopStopsDueAccount(t *testing.T) {
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 初始化真实企业、账套和管理成员。
	if err := bootstrap(ctx, db); err != nil {
		t.Fatal("初始化失败", err)
	}
	userID := seedExpiryLoopEntry(t, db, ctx)
	// 数据库时刻提前两小时，仅数据库时钟判定任务到期。
	clock := &expiryClockTest{}
	db.Client.HcmTenantGuard.Intercept(ent.InterceptFunc(clock.shift))
	clock.offset.Store(int64(2 * time.Hour))
	entryExpiryEnableWrites(t)
	stop, running := startPersonnelEntryExpiry(db.Client)
	if !running {
		stop()
		t.Fatal("定时循环未启动")
	}
	defer stop()
	// 等待真实循环领取并确认任务并停用账号。
	waitExpiryLoopDone(t, db, ctx, userID)
}

// expiryLoopSeed 保存生成待激活到期任务所需的企业事实。
type expiryLoopSeed struct {
	db        *localdb.Database // 隔离测试库
	ctx       context.Context   // 系统视图上下文
	now       time.Time         // 当前办理时刻
	bookID    int64             // 账套编号
	memberID  uint32            // 签发成员
	commandID int64             // 办理命令
	caseID    int64             // 原单编号
}

// seedExpiryLoopEntry 通过正式发单和取消流程生成一条到期任务，下一小时到期。
func seedExpiryLoopEntry(t *testing.T, db *localdb.Database, ctx context.Context) uint32 {
	t.Helper()
	seed := newExpiryLoopSeed(t, db, ctx)
	userID := seed.register(t)
	seed.cancel(t, userID)
	return userID
}

// newExpiryLoopSeed 真实建立命令、绑定、原单和修订，满足入口外键。
func newExpiryLoopSeed(t *testing.T, db *localdb.Database, ctx context.Context) expiryLoopSeed {
	t.Helper()
	now := time.Now().UTC()
	book := db.Client.HcmBook.Query().OnlyX(ctx)
	member := db.Client.Membership.Query().Where(membership.IsPrimary(true)).OnlyX(ctx)
	// 办理命令和当前绑定是登记事务的前置依据。
	cmd := seedExpiryCommand(t, db, ctx, book.ID)
	binding := db.Client.HcmPersonBinding.Create().SetUserID(int64(*member.UserID)).SetPersonKey("operator-" + rand.Text()[:6]).
		SetBoundAt(now).SetEvidenceRef("proof").SaveX(ctx)
	seed := expiryLoopSeed{db: db, ctx: ctx, now: now, bookID: book.ID, memberID: member.ID, commandID: cmd.ID}
	// 原单和修订在新事务建立后再用于登记。
	seed.caseID = seed.createCase(t, binding.ID)
	return seed
}

// seedExpiryCommand 建立登记和通知投递引用的办理命令。
func seedExpiryCommand(t *testing.T, db *localdb.Database, ctx context.Context, bookID int64) *ent.HcmCommand {
	t.Helper()
	return db.Client.HcmCommand.Create().SetTenantID(1).SetBookID(bookID).SetActorKey("user:1").SetActionCode("PER_ENTRY_ISSUE").
		SetObjectKey("entry-test").SetRequestKey(rand.Text()).SetRequestDigest(strings.Repeat("a", 64)).SetTraceID(rand.Text()).
		SetOutcome("COMPLETED").SetResultRef("entry-test").SaveX(ctx)
}

// createCase 同事务写入当前修订，满足原单当前修订延迟外键。
func (s expiryLoopSeed) createCase(t *testing.T, bindingID int64) int64 {
	t.Helper()
	// 原单与修订必须同一事务提交。
	tx, err := s.db.Client.Tx(s.ctx)
	if err != nil {
		t.Fatal("开启原单事务失败", err)
	}
	caseRow := tx.HcmCase.Create().SetTenantID(1).SetBookID(s.bookID).SetBusinessCode("PER").
		SetObjectKey("case-" + rand.Text()).SetCompanyKey("co1").SetCurrentNo(1).SaveX(s.ctx)
	// 当前修订引用原单和真实经办绑定。
	tx.HcmRevision.Create().SetTenantID(1).SetBookID(s.bookID).SetCaseID(caseRow.ID).SetRevisionNo(1).
		SetOwnerMemberID(int64(s.memberID)).SetOwnerBindingID(bindingID).SetFormKey("entry").SetFormVersion("v1").
		SetPayload([]byte("{}")).SetSnapshot([]byte("{}")).SetApprovalState("DRAFT").SaveX(s.ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal("提交原单失败", err)
	}
	return caseRow.ID
}

// register 经正式登记入口建立待激活账号和入口。
func (s expiryLoopSeed) register(t *testing.T) uint32 {
	t.Helper()
	tx, err := s.db.Client.Tx(s.ctx)
	if err != nil {
		t.Fatal("开启登记事务失败", err)
	}
	// 登记输入只使用已存在的受理依据和合成账号。
	_, err = data.RegisterEntry(s.ctx, tx, data.EntryRegistration{Tenant: 1, Book: s.bookID, Case: s.caseID, Command: s.commandID,
		Issuer: s.memberID, Company: "co1", Key: "reg-" + rand.Text(), Subject: "subject-" + rand.Text(),
		VerifiedRef: "verified", BodyDigest: strings.Repeat("b", 64), ScopeDigest: strings.Repeat("c", 64),
		Login: "join-" + rand.Text(), Name: "待激活", At: s.now})
	if err != nil {
		t.Fatal("登记失败", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal("提交登记失败", err)
	}
	access := s.db.Client.HcmPerEntryAccess.Query().Where(entry.State("PENDING")).OnlyX(s.ctx)
	return uint32(access.UserID)
}

// cancel 通过正式取消入口生成下一小时到期的停用任务。
func (s expiryLoopSeed) cancel(t *testing.T, userID uint32) {
	t.Helper()
	access := s.db.Client.HcmPerEntryAccess.Query().Where(entry.UserID(int64(userID)), entry.State("PENDING")).OnlyX(s.ctx)
	epoch := s.db.Client.HcmAccountEpoch.GetX(s.ctx, access.UserID)
	tx, err := s.db.Client.Tx(s.ctx)
	if err != nil {
		t.Fatal("开启取消事务失败", err)
	}
	// 取消时刻取三十天前，使截止和任务落在一小时后。
	at := s.now.Add(time.Hour - 30*24*time.Hour)
	err = data.CancelEntry(s.ctx, tx, data.EntryExpiry{Tenant: 1, User: userID, Epoch: epoch.Version,
		Access: access.ID, Version: access.Version, Command: s.commandID, At: at})
	if err != nil {
		t.Fatal("取消失败", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal("提交取消失败", err)
	}
}

// waitExpiryLoopDone 轮询任务确认和账号停用结果。
func waitExpiryLoopDone(t *testing.T, db *localdb.Database, ctx context.Context, userID uint32) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		row := db.Client.User.GetX(ctx, userID)
		taskCount := db.Client.HcmPerDelivery.Query().Where(d.Kind("ENTRY_EXPIRY"), d.State("CONFIRMED")).CountX(ctx)
		if row.Status != nil && *row.Status == u.StatusDisabled && taskCount == 1 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("定时循环未按数据库时刻领取并停用到期账号")
}
