// 正式新人模板按照当前经办、绑定、门店和双签版本预发登记。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
	"strings"
)

// HireTemplate 首次预发和原号重送都要求当前模板仍然有效。
func (s SelfAccess) HireTemplate(ctx context.Context, in *api.IntakeRequest) (out *api.IntakeReply, err error) {
	if in.Count < 1 || in.Count > perfile.MaxRows {
		return nil, roles.ErrInvalid
	}
	err = s.fileWork(ctx, in.ObjectId, true, func(x *importSession) error {
		t, e := perstore.LoadImportTemplate(ctx, x.Tx.Client(), x.intakeLookup(in.TemplateKey), perfile.HireLayout)
		if e != nil {
			return e
		}
		keys, e := x.intakeKeys(in, t)
		if e != nil {
			return e
		}
		// 先生成有效工作簿，再提交登记和事件。
		raw, e := perfile.HireLayout.Template(keys)
		out = &api.IntakeReply{State: "ISSUED", Content: raw}
		return e
	})
	return out, err
}

// intakeLookup 不接受客户端提供企业、账套、日期和门店键。
func (x *importSession) intakeLookup(key string) perstore.Lookup {
	return perstore.Lookup{Tenant: x.access.q.Tenant, Book: x.Actor.BookID, Store: x.store, Day: x.validToday(), Key: key}
}

// intakeKeys 回读按首次发放顺序，已使用的登记也不得换号。
func (x *importSession) intakeKeys(in *api.IntakeRequest, t perstore.ImportTemplateRef) ([]string, error) {
	q := x.request("", in.RequestId, x.objectKey(), []any{in, t.Revision})
	q.ActionCode = "PER_INTAKE_TEMPLATE"
	c, err := x.prior(q)
	if err != nil {
		return nil, err
	}
	scope := orgDigest(q.ActorKey, q.ObjectKey, q.RequestKey, t.Revision)
	if c != nil {
		return x.readIntakeKeys(scope, t.ID, int(in.Count))
	}
	// 预发范围与命令一起固化。
	c, err = x.record(q, scope, "COMPLETED")
	if err != nil {
		return nil, err
	}
	if _, err = x.log(c, q.ObjectKey, workLog{Receipt: t.ID}); err != nil {
		return nil, err
	}
	return x.allocateIntake(scope, t, int(in.Count))
}

// readIntakeKeys 不能以同一请求领取第二册。
func (x *importSession) readIntakeKeys(scope string, id int64, n int) ([]string, error) {
	rows, err := x.Tx.HcmPerRegistration.Query().Where(reg.TenantID(x.access.q.Tenant), reg.IssueBookID(x.Actor.BookID),
		reg.IssuerMember(int64(x.Actor.MembershipID)), reg.TemplateID(id), reg.ScopeDigest(scope)).Order(ent.Asc(reg.FieldID)).All(x.ctx)
	if err != nil || len(rows) != n {
		return nil, roles.ErrConflict
	}
	keys := make([]string, n)
	for i, r := range rows {
		keys[i] = r.RegKey
	}
	return keys, nil
}

// allocateIntake 按批写入随机预发号，分段限制数据库参数总数，任一失败整册撤回。
func (x *importSession) allocateIntake(scope string, t perstore.ImportTemplateRef, n int) ([]string, error) {
	keys := make([]string, n)
	writes := make([]*ent.HcmPerRegistrationCreate, n)
	for i := range keys {
		k := rand.Text()
		keys[i] = k
		writes[i] = x.Tx.HcmPerRegistration.Create().SetTenantID(x.access.q.Tenant).SetIssueBookID(x.Actor.BookID).
			SetIssuerMember(int64(x.Actor.MembershipID)).SetTemplateID(t.ID).SetCompanyKey(t.Company).
			SetScopeDigest(scope).SetRegKey(k).SetSubjectKey(k).SetState("ISSUED")
	}
	// 使用同一事务分段写入。
	for start := 0; start < n; start += 1000 {
		if err := x.Tx.HcmPerRegistration.CreateBulk(writes[start:min(start+1000, n)]...).Exec(x.ctx); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// IntakeJob 由可信上传命令还原，无需前端重复提交原文件参数。
type IntakeJob struct {
	Intake  ImportIntake    // 已签认模板和首次声明
	Repo    data.UploadRepo // 受控资料和复核回调
	Access  SelfAccess      // 当前会话
	Object  string          // 目录对象
	Company string          // 签认公司
}

// NewIntake 在上传仓库加锁前核对发起身份并定位原声明。
func (s SelfAccess) NewIntake(ctx context.Context, in *api.IntakeRequest, vault data.SecretRepo, begin bool) (job IntakeJob, err error) {
	err = s.fileWork(ctx, in.ObjectId, begin, func(x *importSession) error {
		c, e := x.intakeCommand(in, begin)
		if e != nil {
			return e
		}
		vault.Session = x.Actor
		job = IntakeJob{Access: s, Object: in.ObjectId, Repo: data.UploadRepo{Store: vault}}
		if e = job.restore(x, c); e != nil {
			return e
		}
		job.Repo.Guard = job.guard
		return nil
	})
	return job, err
}

// intakeCommand 只有申请首传时能登记原始意图，后续必须找到同主体原命令。
func (x *importSession) intakeCommand(in *api.IntakeRequest, begin bool) (*ent.HcmCommand, error) {
	q := x.request("", in.RequestId, x.objectKey(), in)
	q.ActionCode = "PER_INTAKE_FILE"
	if !begin {
		c, err := x.priorRow(q)
		if err != nil || c.ObjectKey != q.ObjectKey {
			return nil, roles.ErrForbidden
		}
		return c, nil
	}
	c, err := x.prior(q)
	if err != nil || c != nil {
		return c, err
	}
	return x.newDeclaration(q, in)
}

// newDeclaration 首传声明与事件同事务提交。
func (x *importSession) newDeclaration(q flow.Request, in *api.IntakeRequest) (*ent.HcmCommand, error) {
	// 先验完整声明，拒绝无效命令占号。
	result, err := x.intakeDeclaration(in)
	if err != nil {
		return nil, err
	}
	c, err := x.record(q, result, "COMPLETED")
	if err != nil {
		return nil, err
	}
	_, err = x.log(c, q.ObjectKey, workLog{Receipt: c.ID})
	return c, err
}

// intakeDeclaration 只记录受控引用、总字节数和文件摘要。
func (x *importSession) intakeDeclaration(in *api.IntakeRequest) (string, error) {
	n, err := strconv.ParseInt(in.Size, 10, 64)
	if err != nil || n < 1 || n > perfile.MaxFile || fmt.Sprint(n) != in.Size {
		return "", roles.ErrInvalid
	}
	raw, err := hex.DecodeString(in.Digest)
	if err != nil || len(raw) != 32 || in.Digest != strings.ToLower(in.Digest) {
		return "", roles.ErrInvalid
	}
	ref, err := perstore.LoadImportTemplate(x.ctx, x.Tx.Client(), x.intakeLookup(in.TemplateKey), perfile.HireLayout)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d/%d/%s", ref.ID, n, in.Digest), nil
}

// restore 恢复首传声明，换版后不得把旧登记当成新版。
func (j *IntakeJob) restore(x *importSession, c *ent.HcmCommand) error {
	p := data.UploadPlan{Tenant: c.TenantID, Book: x.Actor.BookID, Member: int64(x.Actor.MembershipID), Binding: x.binding,
		Actor: x.access.q.Actor, Command: c.ID, Target: orgDigest(c.ObjectKey, c.RequestKey), Category: "IMPORT", Sequence: 1, Extension: "xlsx"}
	if _, err := fmt.Sscanf(c.ResultRef, "%d/%d/%s", &p.Edition, &p.Size, &p.Digest); err != nil {
		return roles.ErrConflict
	}
	row, err := x.Tx.HcmPerPolicy.Get(x.ctx, p.Edition)
	if err != nil || row.TenantID != c.TenantID {
		return roles.ErrConflict
	}
	// 必须重新命中当期签认版。
	q := x.intakeLookup(row.PolicyKey)
	t, err := perstore.LoadImportTemplate(x.ctx, x.Tx.Client(), q, perfile.HireLayout)
	if err != nil || p.Edition != t.ID {
		return roles.ErrConflict
	}
	j.Company = t.Company
	j.Intake = ImportIntake{Upload: p, Lookup: q, Layout: perfile.HireLayout, Scope: c.ObjectKey}
	return nil
}

// current 在受控仓库统一锁内重新核对身份、绑定和实际目标。
func (j IntakeJob) current(ctx context.Context, tx *ent.Tx) (*importSession, error) {
	a := j.Repo.Store.Session
	now, err := roles.CurrentTime(ctx, tx, a.TenantID)
	if err != nil {
		return nil, err
	}
	w := &workSession{ctx: ctx, subject: j.Access.User, Editor: roles.Editor{Tx: tx, Actor: a, AccountSnapshot: roles.AccountSnapshot{Now: now}}}
	x := &importSession{workSession: w, object: j.Object}
	if err = x.check(j.Access, "import"); err != nil || x.objectKey() != j.Intake.Scope || !x.validToday().Equal(j.Intake.Lookup.Day) {
		return nil, roles.ErrForbidden
	}
	return x, nil
}

// guard 仓库内再次查签认来源，不以切换前的会话放行。
func (j IntakeJob) guard(ctx context.Context, tx *ent.Tx, p data.UploadPlan) error {
	x, err := j.current(ctx, tx)
	if err != nil || p != j.Intake.Upload || p.Actor != x.access.q.Actor {
		return roles.ErrForbidden
	}
	t, err := perstore.LoadImportTemplate(ctx, tx.Client(), j.Intake.Lookup, j.Intake.Layout)
	if err != nil || t.ID != p.Edition || t.Company != j.Company {
		return roles.ErrConflict
	}
	return nil
}
