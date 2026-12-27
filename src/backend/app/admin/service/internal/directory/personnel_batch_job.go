// 受理后任务只按真实批次从主库重新取锁，不能借用前台事务或缓存的处理结果。
package directory

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/roles"
)

// batchJob 只保存原批主键和原会话，账号资格由每次领取和完成时重新读取。
type batchJob struct {
	ID    int64       // 已提交的原批编号
	Actor roles.Actor // 原申请人
}

// lock 后台任务锁先后都按当前企业、原账套和申请人核对，数据库时钟在锁后读取。
func (j batchJob) lock(ctx context.Context, tx *ent.Tx) (roles.AccountSnapshot, error) {
	task := &ent.HcmPerBatch{ID: j.ID, TenantID: int64(j.Actor.TenantID)}
	version, e := roles.LockPersonnelJob(ctx, tx, task, j.owner)
	if e != nil {
		return roles.AccountSnapshot{}, e
	}
	var result []struct {
		ID    int64
		Stamp time.Time
	}
	// 锁后以同一查询复核账号、账套并读取数据库时刻。
	e = j.original(tx).Select(b.FieldID).Modify(func(s *sql.Selector) { s.AppendSelectAs("clock_timestamp()", "stamp") }).Scan(ctx, &result)
	if e != nil {
		return roles.AccountSnapshot{}, e
	}
	if len(result) != 1 || result[0].Stamp.IsZero() {
		return roles.AccountSnapshot{}, roles.ErrForbidden
	}
	return roles.AccountSnapshot{Now: result[0].Stamp, Guard: version}, nil
}

// original 批次不可串用相同请求号的其他账号和账套。
func (j batchJob) original(tx *ent.Tx) *ent.HcmPerBatchQuery {
	return tx.HcmPerBatch.Query().Where(b.ID(j.ID), b.TenantID(int64(j.Actor.TenantID)), b.BookID(j.Actor.BookID), b.OwnerID(int64(j.Actor.UserID)))
}

// owner 后台任务也要按平台顺序锁定原账号。
func (j batchJob) owner(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	ok, e := j.original(tx).Exist(ctx)
	if e != nil {
		return nil, e
	}
	if !ok || j.Actor.UserID == 0 {
		return nil, roles.ErrForbidden
	}
	return []uint32{j.Actor.UserID}, nil
}

// batchWork 回查服从原选账上下文，失效时不领取。事务异常不得自行补写。
func (s SelfAccess) batchWork(ctx context.Context, id int64, run func(*workSession) error) error {
	a := s.User
	if s.Files == nil || s.Files.db == nil || id < 1 || !a.SelectionEnabled || a.Choice == nil || !a.ContextCurrent() || a.MembershipID == 0 {
		return roles.ErrForbidden
	}
	// 只从原登录账号和批号确定任务，后台不沿用请求事务。
	j := batchJob{ID: id, Actor: s.personnelActor()}
	return roles.AttemptTransaction(ctx, s.Files.db, func(tx *ent.Tx) error {
		v, e := j.lock(ctx, tx)
		if e != nil {
			return e
		}
		w := &workSession{ctx: ctx, subject: a, Editor: roles.Editor{Tx: tx, Actor: j.Actor, AccountSnapshot: v}}
		if e = run(w); e != nil {
			return e
		}
		// 批处理期间登录上下文失效时，整笔事务回滚。
		if !a.ContextCurrent() {
			return roles.ErrForbidden
		}
		return nil
	}).Err
}

// importWork 每笔重新核实门店和本人绑定后再领取或完成预检。
func (j *importRun) importWork(ctx context.Context, s SelfAccess, run func(*importSession) error) error {
	return s.batchWork(ctx, j.task, func(w *workSession) error {
		x := &importSession{workSession: w, object: j.id}
		if e := x.check(s, "import"); e != nil {
			return e
		}
		return run(x)
	})
}

// exportWork 只在后台事务中提供当前原批次对应的名册会话。
func (j *exportRun) exportWork(ctx context.Context, s SelfAccess, run func(*rosterSession) error) error {
	return s.batchWork(ctx, j.task, func(w *workSession) error {
		return run(&rosterSession{workSession: w, rows: map[string]*rosterLine{}, stores: map[string]bool{}})
	})
}
