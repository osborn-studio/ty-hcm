// 人事命令沿用真实登录、企业锁、授权目录和隔离 PostgreSQL，事务异常在受理边界注入。
package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010RollbackRetry 首两次已经写入原单，在写修订时模拟死锁和序列化失败。
func TestPER0010RollbackRetry(t *testing.T) {
	m := draftEnv(t)
	var attempts atomic.Int32
	// 只有整个事务回滚后才允许再次受理。
	m.db.Client.HcmRevision.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mu ent.Mutation) (ent.Value, error) {
			// 第二次失败也不得留下孤单。
			switch attempts.Add(1) {
			case 1:
				return nil, &pq.Error{Code: "40P01"}
			case 2:
				return nil, &pq.Error{Code: "40001"}
			}
			return next.Mutate(ctx, mu)
		})
	})
	q := draftCreate()
	m.reader.call(t, draftPath+"create", q, 200)
	checkPER0010Draft(t, m, q, attempts.Load() == 3)
}

// checkPER0010Draft 三次尝试或提交失联最多落一张原单、一个受理和一条业务事件。
func checkPER0010Draft(t *testing.T, m *matchEnv, q object, expected bool) {
	t.Helper()
	db, ctx := m.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 实际受理、事件和修订都指向同一结果。
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	event := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(ctx)
	rev := db.HcmRevision.Query().OnlyX(ctx)
	if !expected || db.HcmCase.Query().OnlyIDX(ctx) != rev.CaseID || event.ObjectKey != "revision:"+cmd.ResultRef {
		t.Fatal("命令重试留下了多份事实或不一致回执")
	}
}

// TestPER0010CommitLost 模拟数据库已提交但驱动没有收到结果，必须在新事务核权回读。
func TestPER0010CommitLost(t *testing.T) {
	m := draftEnv(t)
	var commits atomic.Int32
	// 注入点在真实提交以后，不能由业务闭包保留的结果推断成功。
	injectPER0010Commit(m.db.Client, lostPER0010Receipt(&commits))
	q := draftCreate()
	out := m.reader.call(t, draftPath+"create", q, 200)
	checkPER0010Draft(t, m, q, commits.Load() == 1 && out["state"] == "DRAFT")
}

// injectPER0010Commit 只给本次合成命令的真实事务追加回执故障。
func injectPER0010Commit(db *ent.Client, hook ent.CommitHook) {
	db.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mu ent.Mutation) (ent.Value, error) {
			tx, err := mu.(*ent.HcmCommandMutation).Tx()
			if err != nil {
				return nil, err
			}
			tx.OnCommit(hook)
			return next.Mutate(ctx, mu)
		})
	})
}

// lostPER0010Receipt 丢弃首次成功回执，故意带可重试的错误码，验证未知结果优先。
func lostPER0010Receipt(commits *atomic.Int32) ent.CommitHook {
	return func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if err := next.Commit(ctx, tx); err != nil {
				return err
			}
			// 返回序列化失败不能充当已回滚证明。
			commits.Add(1)
			return &pq.Error{Code: "40001"}
		})
	}
}

// TestPER0010NoteReceipt 备注受理必须按原绑定和原键再验权，失联、重放和换键都只能改一次。
func TestPER0010NoteReceipt(t *testing.T) {
	a, spec := liveRoster(t)
	q := noteInput(t, a, spec["arrivalDate"])
	var commits atomic.Int32
	injectPER0010Commit(a.db.Client, lostPER0010Receipt(&commits))
	// 保存后的旧页不再适用，但同键必须能按当前权限回查原结果。
	got := a.reader.call(t, rosterPath+"note", q, 200)
	again := a.reader.call(t, rosterPath+"note", q, 200)
	if got["version"] != "1" || again["version"] != got["version"] || commits.Load() != 1 {
		t.Fatal("重放未核准唯一版本")
	}
	checkPER0010Note(t, a, q, &commits)
}

// checkPER0010Note 核对命令的受理域和再次换键的办理结果。
func checkPER0010Note(t *testing.T, a *approvalEnv, q object, commits *atomic.Int32) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	cmd := a.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	job := a.db.Client.HcmPerEmployment.Query().OnlyIDX(ctx)
	if cmd.ActionCode != "PER_NOTE" || cmd.ObjectKey != fmt.Sprintf("EMPLOYMENT:%d", job) || cmd.ResultRef != fmt.Sprintf("%s:1", cmd.ObjectKey) {
		t.Fatal("受理域或工作备注版本错误")
	}
	// 换键不能绕过原快照和工作版本。
	q["requestId"] = rand.Text()
	a.reader.call(t, rosterPath+"note", q, 409)
	n := soleNote12(t, a)
	if commits.Load() != 1 || n.CommandID != cmd.ID || n.EmploymentID != job {
		t.Fatal("换键重复办理")
	}
}

// TestPER0010NoteAtomic 事件失败时，回执与事实均撤销，允许原请求重试。
func TestPER0010NoteAtomic(t *testing.T) {
	a, spec := liveRoster(t)
	q := noteInput(t, a, spec["arrivalDate"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmPerChange.Query().CountX(ctx)
	rejectPER0010Event(db)
	a.reader.call(t, rosterPath+"note", q, 503)
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string)))
	if cmd.ExistX(ctx) || db.HcmPerNote.Query().ExistX(ctx) || db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 || db.HcmPerChange.Query().CountX(ctx) != before {
		t.Fatal("失败后残留事实或回执")
	}
	a.reader.call(t, rosterPath+"note", q, 200)
}

// rejectPER0010Event 仅拒绝一笔事件，原号重试可正常写入。
func rejectPER0010Event(db *ent.Client) {
	var rejected atomic.Bool
	db.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, m ent.Mutation) (ent.Value, error) {
			// 只阻断一次真实事件写入。
			if !rejected.Swap(true) {
				return nil, errors.New("合成事件失败")
			}
			return next.Mutate(c, m)
		})
	})
}
