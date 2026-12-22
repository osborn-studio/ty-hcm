// 组织调整事务复用现有账号、企业与账套锁。预览不持久化业务、副作用或审计。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

var errOrgTrial = errors.New("回滚组织核准预演")

// orgRequest 持有本次审批与被修改的唯一节点。
type orgRequest struct {
	revisionID int64                      // 正在执行的原单修订
	mask       []string                   // 本次明确选择的字段
	orgHistory                            // 当前快照
	user       UserEditor                 // 入口权限
	cmd        command                    // Holo 操作
	intent     *api.OrgIntent             // 拟办申请
	decision   *api.OrgDecision           // 服务端核验的办理方式
	input      *api.OrgApplication        // 客户端只传编号
	write      bool                       // 正式提交
	review     *api.OrgReview             // 核准预览
	receipt    *identity.DirectoryReceipt // 已受理回执
	proof      string                     // 材料与影响摘要
	effective  time.Time                  // 生效时刻
	previous   orgperiod.Node             // 被关闭的前一版
	next       orgperiod.Node             // 核准新版本
	affected   []uint32                   // 改隶影响范围
}

// orgDigest 只对服务端定义的结构计算稳定摘要。
func orgDigest(values ...any) string {
	b, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// ChangeOrg 同一申请两次受理都从原核准输入开始校验。
func (u UserEditor) ChangeOrg(ctx context.Context, in *api.OrgApplication, write bool) (*api.OrgReview, *identity.DirectoryReceipt, error) {
	if in == nil || !validKey(in.ApprovalId) || !validKey(in.RequestKey) || in.GuardVersion <= 0 {
		return nil, nil, ErrInvalid
	}
	if err := u.Store.syncTree(ctx, u.Actor.TenantID, u.Actor.RequireShared); err != nil {
		return nil, nil, err
	}
	x := &orgRequest{user: u, input: in, write: write}
	x.cmd = command{kind: "org", input: &identity.DirectoryChange{RequestKey: in.RequestKey}, digest: orgDigest("org", u.Actor.BookID, in)}
	// 在账号、账套和企业写锁内对预览和提交执行同一套操作。
	x.cmd.op.Workspace = true
	err := u.Access.WithAccounts(ctx, u.Actor, roles.AccountOperation{Write: true, Run: x.execute})
	if !write && errors.Is(err, errOrgTrial) {
		err = u.Access.ReviewOrg(u.Actor, x.proof, false)
	}
	if err != nil {
		return nil, nil, err
	}
	return x.review, x.receipt, nil
}

// execute 会话、权限与企业版本均于取得写锁后复核。原请求重放不再获取新批准。
func (x *orgRequest) execute(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	_, err := tx.Tenant.Query().Where(tenant.ID(x.user.Actor.TenantID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if err = x.user.authority(ctx, tx, &x.cmd, false); err != nil {
		return err
	}
	// 只有复核了当前操作人和权限才能回读原申请。
	x.Editor = roles.Editor{Actor: x.user.Actor, Tx: tx, AccountSnapshot: s}
	if x.write {
		x.receipt, err = x.cmd.replay(ctx, tx)
		if x.receipt != nil || err != nil {
			return err
		}
	}
	return x.refresh(ctx)
}

// refresh 仅允许按最新的组织授权版本受理。
func (x *orgRequest) refresh(ctx context.Context) error {
	if x.Guard != x.input.GuardVersion {
		return ErrConflict
	}
	if err := x.load(ctx, x.cmd.op.RootID); err != nil {
		return err
	}
	if x.intent != nil {
		return x.projectIntent(ctx)
	}
	return x.process(ctx)
}

// process 哈希绑定核准原文、有效资料和可见影响，不含事务内临时分配的编号。
func (x *orgRequest) process(ctx context.Context) error {
	p, ok := x.permits[x.input.ApprovalId]
	if !ok || len(x.used) == 0 && x.source.Reviewer == x.key {
		return ErrConflict
	}
	a, err := p.parse()
	if err != nil {
		return err
	}
	before := orgDigest(x.rows, x.source, x.key, x.cmd.digest)
	if err = x.plan(ctx, a); err != nil {
		return err
	}
	x.proof = orgDigest(before, x.review)
	return x.confirm(ctx, p)
}

// confirm 预览写入同等数据后整笔回滚。
func (x *orgRequest) confirm(ctx context.Context, p orgPermit) error {
	var err error
	if x.write {
		if err = x.user.Access.ReviewOrg(x.Actor, x.proof, true); err != nil {
			return err
		}
	}
	if err = x.publish(ctx, p); err != nil {
		return err
	}
	if !x.write {
		return errOrgTrial
	}
	return nil
}
