// 预览和确认均执行同一事务。预览成功后整笔回滚，确认时同时核对申请与证据。
package directory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/proto"
)

var errEditorTrial = errors.New("回滚用户整单预览")

// editorRequest 仅在一次请求期间持有，不在内存缓存口令或核准材料。
type editorRequest struct {
	UserEditor                            // 已核验的办理人
	cmd        command                    // 原目录入口
	input      *api.UserEdit              // 私有副本
	impact     *api.UserEditImpact        // 可见影响
	receipt    *identity.DirectoryReceipt // 最终受理回执
	write      bool                       // 本次是否正式办理
	proof      string                     // 全部受理依据的摘要
}

// Edit 预览的事务回滚后方可保留短期摘要。
func (u UserEditor) Edit(ctx context.Context, in *api.UserEdit, write bool) (*api.UserEditImpact, *identity.DirectoryReceipt, error) {
	if err := validateEditor(in); err != nil {
		return nil, nil, err
	}
	x := &editorRequest{UserEditor: u, input: proto.Clone(in).(*api.UserEdit), write: write}
	if err := x.prepare(); err != nil {
		return nil, nil, err
	}
	// 回滚后的试算凭据才可供正式确认使用。
	err := x.transact(ctx)
	if !write && errors.Is(err, errEditorTrial) {
		err = u.Access.ReviewEditor(u.Actor, x.proof, false)
	}
	if err != nil {
		return nil, nil, err
	}
	return x.impact, x.receipt, nil
}

// prepare 新建口令在取得行锁前散列，重放摘要绑定整个原始申请。
func (x *editorRequest) prepare() error {
	x.cmd = command{kind: "user", input: x.input.Directory}
	if err := x.cmd.prepare(x.Store); err != nil {
		return err
	}
	digest, err := x.editorHash(x.input)
	if err != nil {
		return err
	}
	x.cmd.op.Workspace, x.cmd.digest = true, digest
	return normalizeEditor(x.input)
}

// authority 再次核对令牌、成员、身份代次、当前选择和两个目录的实际权限。
func (u UserEditor) authority(ctx context.Context, tx *ent.Tx, c *command, role bool) error {
	if !u.Actor.RequireShared || !u.Store.Workspace || !u.Actor.Admin {
		return ErrForbidden
	}
	if err := u.Store.authorize(ctx, tx, u.Token, c); err != nil {
		return err
	}
	a, op := u.Actor, c.op
	if !op.Admin || op.ActorID != a.UserID || op.TenantID != a.TenantID || op.BookID != a.BookID ||
		op.ActorMemberID != a.MembershipID || op.ActorEpoch != a.Epoch || role && !Allowed(op.Codes, "role", true) {
		return ErrForbidden
	}
	return nil
}

// execute 授权控制行之后锁定企业目录，再按当前权限处理重放、试算和确认。
func (x *editorRequest) execute(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	_, err := tx.Tenant.Query().Where(tenant.ID(x.Actor.TenantID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	// 目录锁内再次核验授权，不能以管理角色替代。
	if err = x.authority(ctx, tx, &x.cmd, x.input.Administrator != nil || len(x.input.Allocations) > 0); err != nil {
		return err
	}
	e := roles.Editor{Actor: x.Actor, Tx: tx, AccountSnapshot: s, Digest: x.cmd.digest}
	if err = x.check(ctx, e); err != nil || x.receipt != nil {
		return err
	}
	return x.process(ctx, e)
}

// process 先执行平台关系，再执行身份和被明确选择的角色。
func (x *editorRequest) process(ctx context.Context, e roles.Editor) error {
	tx := e.Tx
	x.cmd.op.At = e.Now
	id, err := x.profile(ctx, tx)
	if err != nil {
		return err
	}
	// 本轮影响不得跨事务沿用。
	x.impact = &api.UserEditImpact{GuardVersion: e.Guard}
	if err = x.apply(ctx, e, id); err != nil {
		return err
	}
	if err = x.cmd.checkReservations(ctx, tx); err != nil {
		return err
	}
	return x.finish(ctx, e, id)
}

// check 已受理的同一请求仅回读，不重复比较首次受理之前的版本。
func (x *editorRequest) check(ctx context.Context, e roles.Editor) error {
	prior, err := x.cmd.replay(ctx, e.Tx)
	if err != nil {
		return err
	}
	// 回查既有账号只返回当前仍可见的结果。
	if prior != nil {
		if !x.write {
			return ErrConflict
		}
		if _, err = editorRow(ctx, e, prior.Id); err == nil {
			x.receipt = prior
		}
		return err
	}
	return x.versions(ctx, e)
}

// versions 受理前核对企业、身份和目录三个并发版本。
func (x *editorRequest) versions(ctx context.Context, e roles.Editor) error {
	if e.Guard != x.input.GuardVersion {
		return ErrConflict
	}
	// 新建没有历史账号版本。
	if id := x.cmd.op.ID; id != 0 {
		row, err := editorRow(ctx, e, id)
		if err != nil {
			return err
		}
		if row.Epoch != x.input.AccountVersion {
			return ErrConflict
		}
	}
	return x.cmd.match(ctx, e.Tx.Client())
}

// profile 掩码为空时不触碰通用资料。新账号先记录归属，确保后续身份核验使用真实账套。
func (x *editorRequest) profile(ctx context.Context, tx *ent.Tx) (uint32, error) {
	op := x.profileOperation()
	if op.ID > 0 && len(op.Mask) == 0 {
		return op.ID, nil
	}
	id, err := saveUser(ctx, tx, op)
	if err == nil && op.ID == 0 {
		err = recordCreatedAccount(ctx, tx, op, id)
	}
	return id, err
}

// freeze 新账号的临时编号和凭据散列均不参与业务影响比较。
func (x *editorRequest) freeze(person, assignments, administrator string) error {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(x.impact)
	if err != nil {
		return err
	}
	parts := fmt.Sprintf("%s/%s/%s/%s/%x", x.cmd.digest, person, assignments, administrator, sha256.Sum256(raw))
	x.proof = fmt.Sprintf("%x", sha256.Sum256([]byte(parts)))
	return nil
}

// finish 审计、版本推进及下游业务必须一同成功，预览一律不提交。
func (x *editorRequest) finish(ctx context.Context, e roles.Editor, id uint32) error {
	if x.write {
		if err := x.Access.ReviewEditor(x.Actor, x.proof, true); err != nil {
			return err
		}
	}
	if err := e.Tx.HcmTenantGuard.UpdateOneID(int64(x.Actor.TenantID)).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	// 审计与流程使用同一事务，试算也须完整走完。
	row, err := x.cmd.audit(ctx, e.Tx, id)
	if err != nil {
		return err
	}
	if !x.write {
		return errEditorTrial
	}
	x.receipt = receipt(row)
	return nil
}

// transact 预览与确认每次在新的事务内复核，丢弃已回滚的影响摘要和临时账号编号。
func (x *editorRequest) transact(ctx context.Context) error {
	op := x.cmd.target()
	op.Write = true
	for retry := 0; ; retry++ {
		next := *x
		op.Run = next.execute
		attempt := x.Access.TryAccounts(ctx, x.Actor, op)
		if attempt.CommitUnknown {
			return x.lookup(ctx)
		}
		if !attempt.Retryable() {
			*x = next
			return attempt.BusinessError()
		}
		// 已知回滚只在同一请求内共用一次预算。
		if retry >= roles.RetryLimit {
			return roles.ErrConflict
		}
	}
}

// lookup 提交回执未知时只查已提交的账号和目录受理，不能再次进入编辑步骤。
func (x *editorRequest) lookup(ctx context.Context) error {
	return x.Access.WithAccounts(ctx, x.Actor, roles.AccountOperation{Run: func(c context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		c = viewer.NewSystemViewerContext(c)
		if err := x.authority(c, tx, &x.cmd, x.input.Administrator != nil || len(x.input.Allocations) > 0); err != nil {
			return err
		}
		prior, err := x.cmd.replay(c, tx)
		if err != nil {
			return err
		}
		if prior == nil {
			return ErrConflict
		}
		// 对已经失去访问权的账号不能回显旧受理编号。
		e := roles.Editor{Actor: x.Actor, Tx: tx, AccountSnapshot: s, Digest: x.cmd.digest}
		if _, err = editorRow(c, e, prior.Id); err == nil {
			x.receipt = prior
		}
		return err
	}})
}
