// 新版原清单要能跨事务恢复，同时禁止旧协议改类型读取。
package directory

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// file64 保持客户受理、数据库任务、成品领取三次相互独立的事务。
type file64 struct {
	ctx   context.Context // 合成任务身份
	db    *ent.Client     // 独立库
	trial *exportTrial    // 当前授权
	job   *exportRun      // 原单
	actor roles.Actor     // 实际受理账号和账套
}

// newFile64 用现有受理入口保存清单，随后按原批领取。
func newFile64(t *testing.T) *file64 {
	t.Helper()
	return configuredFile64(t, trialExport(t))
}

// configuredFile64 首次受理前确定真实观察范围，之后不得换列、换人或改快照。
func configuredFile64(t *testing.T, trial *exportTrial) *file64 {
	t.Helper()
	ctx, db := data60(t)
	db.HcmPersonBinding.Create().SetID(1).SetUserID(1).SetPersonKey("合成人甲").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	db.Membership.Create().SetID(1).SetTenantID(1).SetUserID(1).SetStatus("ACTIVE").ExecX(ctx)
	f := &file64{ctx: ctx, db: db, trial: trial, actor: roles.Actor{TenantID: 1, BookID: 2, UserID: 1, MembershipID: 1, SelectionEnabled: true, Choice: selectedBook60(2)}}
	if _, e := start64(t, db, f.trial, "retrieve-64"); e != nil {
		t.Fatal("受理", e)
	}
	f.job = &exportRun{request: "retrieve-64", task: db.HcmPerBatch.Query().OnlyIDX(ctx)}
	if e := f.work(func(x *rosterSession) error { return x.claimExport(SelfAccess{}, f.job) }); e != nil {
		t.Fatal("领取", e)
	}
	return f
}

// session 已核过身份的合成人员会话复用实际批次、原件及可见性核对。
func (f *file64) session(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) *rosterSession {
	x := &rosterSession{workSession: &workSession{ctx: ctx, Editor: roles.Editor{Actor: f.actor, Tx: tx, AccountSnapshot: v}}}
	x.access = personnelRead{q: policy.Request{Tenant: 1, Actor: "合成人甲"}, db: tx.Client()}
	return x
}

// work 生成前按原批和原申请人重取任务锁。
func (f *file64) work(run func(*rosterSession) error) error {
	return roles.AttemptTransaction(f.ctx, f.db, func(tx *ent.Tx) error {
		v, e := (batchJob{ID: f.job.task, Actor: f.actor}).lock(f.ctx, tx)
		if e != nil {
			return e
		}
		return run(f.session(f.ctx, tx, v))
	}).Err
}

// TestPER0064Resume 新事务能恢复本批已提交的私有清单，不能替换命令或者改为工资请求。
func TestPER0064Resume(t *testing.T) {
	f := newFile64(t)
	if e := f.job.readOriginal(); e != nil {
		t.Fatal("未恢复", e)
	}
	f.job.digest = orgDigest("另一个命令")
	if e := f.job.readOriginal(); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("替换受理意图", e)
	}
	f.job.kind = "PAYROLL"
	f.job.digest = f.db.HcmPerBatch.Query().OnlyX(f.ctx).Digest
	if e := f.job.readOriginal(); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("冒领工资", e)
	}
}

// read 每次领取均从人员锁和真实主库时刻恢复身份与行权限。
func (f *file64) read(run func(*rosterSession) error) error {
	op := roles.AccountOperation{Write: true}
	op.Run = func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		return run(f.session(ctx, tx, v))
	}
	return roles.New(f.db).WithWork(f.ctx, f.actor, op)
}

// access 授权内容按每次事务取得当时版本，只有夹具注入合成读数。
func (f *file64) access() SelfAccess {
	return SelfAccess{DailySource: func(_ context.Context, v roles.Editor) ExportRecheck {
		f.trial.grant.Quota.Now = v.Now
		return f.trial.check
	}}
}

// retrieve 重新定位原命令、成品及清单，两次核验之间读对象，与实际下载顺序一致。
func (f *file64) retrieve() ([]byte, error) {
	t := &exportDownloadTicket{query: &api.PersonnelExportDownloadRequest{RequestId: f.job.request}}
	e := f.locate(t)
	if e != nil {
		return nil, e
	}
	raw, manifest, e := t.readObjects()
	if e != nil {
		return nil, e
	}
	// 实物读取和清单核对之间不共享前一笔事务的授权。
	doc, e := t.envelope(manifest)
	if e != nil {
		return nil, e
	}
	if e = f.read(func(x *rosterSession) error { return x.confirmDownload(f.access(), t, doc) }); e != nil {
		return nil, e
	}
	return raw, nil
}

// locate 从原批进度取回领取所需凭据，不能用测试内存中的原件引用。
func (f *file64) locate(t *exportDownloadTicket) error {
	return f.read(func(x *rosterSession) error {
		p, err := x.progressExport(f.access(), f.job.request)
		if err != nil {
			return err
		}
		t.query.BatchId, t.query.Version, t.query.Digest = p.BatchId, p.Version, p.Digest
		return x.prepareDownload(f.access(), t)
	})
}

// TestPER0064StoredFile 成品跨事务领取，撤权后不得返回字节或重复写成功审计。
func TestPER0064StoredFile(t *testing.T) {
	f := newFile64(t)
	if e := f.job.readOriginal(); e != nil {
		t.Fatal(e)
	}
	if e := f.work(func(x *rosterSession) error { return x.finishExport(f.access(), f.job) }); e != nil {
		t.Fatal("生成", e)
	}
	// 通过原批查询重新取得下载凭证，按真实列序解包核对。
	raw, e := f.retrieve()
	if e != nil {
		t.Fatal("领取", e)
	}
	book, e := perfile.ReadWorkbook(raw)
	if e != nil || len(book) != 1 || len(book[0].Rows) != 3 || !slices.Equal(book[0].Rows[1], []string{"0007", "00012345"}) {
		t.Fatal("内容", e)
	}
	if !slices.Equal(f.trial.phases, []string{"CREATE", "GENERATE", "DOWNLOAD"}) {
		t.Fatal("未独立核对原人及原范围")
	}
	f.revoked(t)
}

// revoked 撤权后用原命令回取，不能写新的成功领取审计。
func (f *file64) revoked(t *testing.T) {
	t.Helper()
	n := f.db.HcmEvent.Query().CountX(f.ctx)
	f.trial.deny = "DOWNLOAD"
	raw, e := f.retrieve()
	if !errors.Is(e, roles.ErrForbidden) || len(raw) != 0 || f.db.HcmEvent.Query().CountX(f.ctx) != n {
		t.Fatal("撤权仍能领取", e)
	}
}

// TestPER0064GenerateClosed 不注入资料来源或生成时撤权，原批都不能生成。
func TestPER0064GenerateClosed(t *testing.T) {
	f := newFile64(t)
	if e := f.job.readOriginal(); e != nil {
		t.Fatal(e)
	}
	f.trial.deny = "GENERATE"
	for _, s := range []SelfAccess{{}, f.access()} {
		if e := f.work(func(x *rosterSession) error { return x.finishExport(s, f.job) }); !errors.Is(e, roles.ErrForbidden) {
			t.Fatal("失权未阻断", e)
		}
	}
	if f.db.HcmPerArtifact.Query().CountX(f.ctx) != 1 {
		t.Fatal("残留成品")
	}
}

// TestPER0064DailyGate 缺资料投影、原库或办理身份不能只登记一个无法履行的原批。
func TestPER0064DailyGate(t *testing.T) {
	f := newFile64(t)
	for _, s := range []SelfAccess{{}, f.access()} {
		reply, e := s.CreateDaily(f.ctx, DailyOrder{ID: "closed-64", Export: f.trial.request})
		if !errors.Is(e, roles.ErrForbidden) || reply != nil {
			t.Fatal("未装配即受理", e)
		}
	}
	if f.db.HcmPerBatch.Query().CountX(f.ctx) != 1 {
		t.Fatal("额外占额")
	}
}
