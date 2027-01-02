// 变更按租户串行核对版本和幂等请求，业务写入与审计保持同一事务。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/directorychange"
	// 令牌与锁资格来自当前服务端会话。
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/proto"
	"strconv"
)

// command 封装目标资源、原请求和业务操作。
type command struct {
	kind   string               // 目标资源
	input  *api.DirectoryChange // 原请求
	op     Operation            // 认证后的操作
	digest string               // 请求摘要
}

// writers 按契约选择唯一写入服务。
var writers = map[string]func(context.Context, *ent.Tx, *Operation) (uint32, error){
	"org": saveOrgUnit, "position": savePosition, "role": saveRole, "user": saveUser,
}

// Change 验证会话后，在同一数据库事务串行处理本企业的目录编辑。
func (s *Store) Change(ctx context.Context, token, kind string, in *api.DirectoryChange) (*api.DirectoryReceipt, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	a, err := s.auth.Resolve(ctx, token)
	if err != nil {
		return nil, err
	}
	if err = s.syncTree(ctx, a.TenantID, a.SelectionEnabled); err != nil {
		return nil, err
	}
	if err = validateChange(kind, in); err != nil {
		return nil, err
	}
	// 进入事务前完成昂贵的口令散列。
	c := &command{kind: kind, input: in}
	if err = c.prepare(s); err != nil {
		return nil, err
	}
	return s.transact(ctx, token, c, a)
}

// transact 按账号、企业授权、企业行的顺序串行化写入，原业务侧的预览与授权受同一控制。
func (s *Store) transact(ctx context.Context, token string, c *command, a identity.Actor) (*api.DirectoryReceipt, error) {
	c.op.Workspace = s.Workspace
	for retry := 0; ; retry++ {
		// 原命令每轮独立复制，不能沿用上一事务生成的编号或权限。
		current := *c
		out, result := s.directoryAttempt(ctx, token, &current, a)
		if result.CommitUnknown {
			return s.readDirectoryReceipt(ctx, token, c, a)
		}
		if !result.Retryable() {
			return out, result.Err
		}
		if retry >= roles.RetryLimit {
			return nil, ErrConflict
		}
	}
}

// directoryAttempt 账号、会话、角色授权均须在等待写锁后重新核对。
func (s *Store) directoryAttempt(ctx context.Context, token string, c *command, a identity.Actor) (*api.DirectoryReceipt, roles.WorkAttempt) {
	var out *api.DirectoryReceipt
	result := roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error {
		if err := c.lock(ctx, tx, a); err != nil {
			return err
		}
		if err := s.authorize(ctx, tx, token, c); err != nil {
			return err
		}
		var err error
		// 业务审计成功后由事务控制层统一提交。
		out, err = c.commit(ctx, tx)
		return err
	})
	if result.Err != nil {
		return nil, result
	}
	return out, result
}

// readDirectoryReceipt 未知提交时仅查原号。主库查空不再发起变更。
func (s *Store) readDirectoryReceipt(ctx context.Context, token string, c *command, a identity.Actor) (*api.DirectoryReceipt, error) {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	if err = c.lock(ctx, tx, a); err != nil {
		return nil, err
	}
	if err = s.authorize(ctx, tx, token, c); err != nil {
		return nil, err
	}
	// 未找到记录不能推断原命令已回滚。
	out, err := c.replay(ctx, tx)
	if err == nil && out == nil {
		return nil, ErrConflict
	}
	return out, err
}

// lock 独立目录和整合模式统一先取账号、登录名和企业控制行，随后才能锁原目录企业行。
func (c *command) lock(ctx context.Context, tx *ent.Tx, a identity.Actor) error {
	actor := roles.Actor{UserID: a.UserID, TenantID: a.TenantID}
	if err := roles.LockDirectory(ctx, tx, actor, c.target()); err != nil {
		return err
	}
	_, err := tx.Tenant.Query().Where(tenant.ID(a.TenantID)).ForUpdate().Only(ctx)
	return err
}

// target 只有用户操作需要额外锁定目标账号，开户时按登录名排队。
func (c *command) target() roles.AccountOperation {
	var target roles.AccountOperation
	if c.kind == "user" {
		target.TargetID = c.op.ID
		if c.op.ID == 0 {
			target.Username = c.op.Data.Username
		}
	}
	return target
}

// prepare 对传输密文仅保留整个请求摘要，实际登录凭据使用不可逆散列。
func (c *command) prepare(s *Store) error {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(c.input)
	if err != nil {
		return ErrInvalid
	}
	hash := sha256.Sum256(b)
	c.digest = hex.EncodeToString(hash[:])
	// 只有新建用户可携带初始口令。
	c.op = Operation{Data: c.input.Data, Mask: c.input.UpdateMask, ID: c.input.Id}
	if c.kind == "user" && c.op.ID == 0 {
		c.op.PasswordHash, err = s.auth.OnboardPassword(c.op.Data.Password)
		if err != nil {
			return ErrInvalid
		}
	} else if c.op.Data.Password != "" {
		return ErrInvalid
	}
	return nil
}

// authorize 写事务获得租户锁后核对即时权限，防止等待期间撤权。
func (s *Store) authorize(ctx context.Context, tx *ent.Tx, token string, c *command) error {
	a, err := s.auth.Resolve(ctx, token)
	if err != nil {
		return err
	}
	v, codes, err := resolveView(ctx, tx.Client(), a)
	if err != nil {
		return err
	}
	// 角色分配的重放也必须校验两个入口的权限。
	if !Allowed(codes, c.kind, true) || c.roleEdit() && !Allowed(codes, "role", true) {
		return ErrForbidden
	}
	c.op.ActorID, c.op.TenantID = a.UserID, a.TenantID
	c.op.Admin, c.op.Codes = a.Admin, codes
	if a.SelectionEnabled {
		c.op.BookID, c.op.ActorEpoch, c.op.ActorMemberID, c.op.RootID = a.BookID, a.Epoch, a.MembershipID, v.root
	}
	return c.guardScope(ctx, tx.Client(), a, v)
}

// roleEdit 用户开户未授角色时无需额外的角色维护权限。
func (c *command) roleEdit() bool {
	if c.kind != "user" || !c.op.Workspace {
		return false
	}
	if c.op.ID == 0 {
		return len(c.op.Data.RoleIds) > 0
	}
	return c.op.Has("roleIds")
}

// replay 同一操作者相同请求仅返回第一次提交的回执。
func (c *command) replay(ctx context.Context, tx *ent.Tx) (*api.DirectoryReceipt, error) {
	row, err := tx.DirectoryChange.Query().Where(directorychange.TenantID(c.op.TenantID),
		directorychange.ActorID(c.op.ActorID), directorychange.RequestKey(c.input.RequestKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.Resource != c.kind || row.Digest != c.digest {
		return nil, ErrConflict
	}
	return receipt(row), nil
}

// match 编辑时仅允许提交当前对象的最新版本。
func (c *command) match(ctx context.Context, db *ent.Client) error {
	if c.op.ID == 0 {
		return nil
	}
	row := &api.DirectoryItem{Id: c.op.ID}
	err := loadVersions(ctx, db, []*api.DirectoryItem{row}, objectKey{c.op.TenantID, c.kind})
	if err != nil {
		return err
	}
	if row.Version != c.input.ExpectedVersion {
		return ErrConflict
	}
	return nil
}

// commit 新建与更新分派明确，不存在的更新目标不可补建。
func (c *command) commit(ctx context.Context, tx *ent.Tx) (*api.DirectoryReceipt, error) {
	prev, err := c.replay(ctx, tx)
	if err != nil || prev != nil {
		return prev, err
	}
	if err = c.protectHistory(ctx, tx.Client()); err != nil {
		return nil, err
	}
	if err = c.match(ctx, tx.Client()); err != nil {
		return nil, err
	}
	// 同一资源具有唯一的保存入口。
	save := writers[c.kind]
	if save == nil {
		return nil, ErrInvalid
	}
	id, err := save(ctx, tx, &c.op)
	if err != nil {
		return nil, err
	}
	return c.finish(ctx, tx, id)
}

// finish 业务修改、企业版本和目录审计同一事务落库。幂等重放不重复推进。
func (c *command) finish(ctx context.Context, tx *ent.Tx, id uint32) (*api.DirectoryReceipt, error) {
	if c.op.BookID > 0 && c.kind == "user" && c.op.ID == 0 {
		if err := recordCreatedAccount(ctx, tx, &c.op, id); err != nil {
			return nil, err
		}
	}
	if err := c.checkReservations(ctx, tx); err != nil {
		return nil, err
	}
	if err := c.checkTreeChange(ctx, tx); err != nil {
		return nil, err
	}
	return c.record(ctx, tx, id)
}

// record 目录登记和企业版本同一事务提交。
func (c *command) record(ctx context.Context, tx *ent.Tx, id uint32) (*api.DirectoryReceipt, error) {
	if c.op.Workspace {
		if err := tx.HcmTenantGuard.UpdateOneID(int64(c.op.TenantID)).AddVersion(1).Exec(ctx); err != nil {
			return nil, err
		}
	}
	// 目录审计编号同时是下一次提交使用的期望版本。
	row, err := c.audit(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return receipt(row), nil
}

// audit 只写标识、操作与摘要，审计失败后整个事务回滚。
func (c *command) audit(ctx context.Context, tx *ent.Tx, id uint32) (*ent.DirectoryChange, error) {
	action := "create"
	if c.input.Id != 0 {
		action = "update"
	}
	return tx.DirectoryChange.Create().SetTenantID(c.op.TenantID).SetActorID(c.op.ActorID).
		SetObjectID(id).SetResource(c.kind).SetAction(action).
		SetRequestKey(c.input.RequestKey).SetDigest(c.digest).Save(ctx)
}

// receipt 只回传不丢精度的版本和写入对象编号。
func receipt(row *ent.DirectoryChange) *api.DirectoryReceipt {
	return &api.DirectoryReceipt{Id: row.ObjectID, Version: strconv.FormatInt(row.ID, 10)}
}
