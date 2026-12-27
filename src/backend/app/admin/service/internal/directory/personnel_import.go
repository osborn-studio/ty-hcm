// 文件权限独立核对，同一实际发起人和门店才能查原件。
package directory

import (
	"context"
	"crypto/sha256"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// ImportTemplate 下载对象没有任何既有人员资料。
func (s SelfAccess) ImportTemplate(ctx context.Context, in *api.PersonnelImportTemplateRequest) (*api.PersonnelImportFileReply, error) {
	return readPersonnel(ctx, s, func(_ context.Context, r personnelRead) (*api.PersonnelImportFileReply, error) {
		if _, ok := r.matchStore(in.ObjectId, "import"); !ok {
			return nil, roles.ErrForbidden
		}
		data, err := perfile.Template(in.Tab, in.Format)
		if err != nil {
			return nil, roles.ErrInvalid
		}
		return importFile(in.Tab+"-"+perfile.Version+"."+in.Format, data), nil
	})
}

// importFile 回应只带受控名称、原始字节、模板版本与摘要。
func importFile(name string, data []byte) *api.PersonnelImportFileReply {
	return &api.PersonnelImportFileReply{Name: name, Version: perfile.Version, Content: data, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
}

// importSession 的业务快照只在锁内使用。
type importSession struct {
	*workSession
	access        personnelRead
	binding       int64
	object, store string
}

// fileWork 复用企业账户锁、原命令和事件事务。
func (s SelfAccess) fileWork(ctx context.Context, id string, write bool, run func(*importSession) error) error {
	return s.fileAction(ctx, id, fileAccess{"import", write}, run)
}

// fileAccess 在统一文件锁内选择所需资格。
type fileAccess struct {
	action string // 所需动作
	write  bool   // 是否写入
}

// fileAction 各文件动作分别匹配真实资格。
func (s SelfAccess) fileAction(ctx context.Context, id string, access fileAccess, run func(*importSession) error) error {
	a := s.User
	if !a.ContextCurrent() || !a.SelectionEnabled || a.MembershipID == 0 {
		return roles.ErrForbidden
	}
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, BookID: a.BookID, Epoch: a.Epoch, Choice: a.Choice, SelectionEnabled: true}
	op := roles.AccountOperation{Write: access.write}
	op.Run = func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		x := &workSession{ctx: ctx, subject: a, Editor: roles.Editor{Tx: tx, Actor: actor, AccountSnapshot: v}}
		// 每次回查重取身份，不沿用预检时的账号权限。
		job := &importSession{workSession: x, object: id}
		if err := job.check(s, access.action); err != nil {
			return err
		}
		return run(job)
	}
	return s.Store.WithWork(ctx, actor, op)
}

// check 绑定号和目录中的真实门店同样参与受理。
func (x *importSession) check(s SelfAccess, action string) error {
	r, err := s.personnelSnapshot(x.ctx, x.Tx.Client(), x.Now)
	if err != nil {
		return err
	}
	store, ok := r.matchStore(x.object, action)
	if !ok {
		return roles.ErrForbidden
	}
	x.store, x.access = store, r
	// 账户重新绑定后不能继承原人的文件。
	x.binding, err = x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.Actor.UserID)),
		hcmpersonbinding.PersonKey(r.q.Actor), hcmpersonbinding.BoundAtLTE(x.Now), hcmpersonbinding.EndedAtIsNil()).OnlyID(x.ctx)
	return err
}

// validToday 业务日期使用账套日，不按机器所在时区推断。
func (x *importSession) validToday() time.Time {
	date, _ := time.Parse(time.DateOnly, x.access.q.Date)
	return date
}
