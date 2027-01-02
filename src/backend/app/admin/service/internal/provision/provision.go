// 所有企业、成员、账套、映射和成功回执只允许同一事务提交。
package provision

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// opening 是单笔核准申请的事务上下文。
type opening struct {
	in     Input     // 经核准的企业和管理员资料
	tx     *ent.Tx   // 本次申请唯一事务
	digest string    // 核准申请比对摘要
	now    time.Time // 核验时刻
	result Receipt   // 提交成功后才能返回
}

// Apply 办理经受控平台确认的开通申请，未提交时不返回任何有效编号。
func Apply(ctx context.Context, db *ent.Client, in Input) (Receipt, error) {
	if db == nil {
		return Receipt{}, ErrInvalid
	}
	digest, err := Digest(in)
	if err != nil {
		return Receipt{}, err
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := db.Tx(ctx)
	if err != nil {
		return Receipt{}, ErrUnavailable
	}
	defer cleanup.Finish(tx.Rollback)
	s := &opening{in: in, tx: tx, digest: digest}
	row, err := s.run(ctx)
	return row, classify(err)
}

// run 同一请求只查回执，不更新口令、角色和管理授权。
func (s *opening) run(ctx context.Context) (Receipt, error) {
	if err := s.lock(ctx); err != nil {
		return Receipt{}, err
	}
	s.now = time.Now().UTC()
	found, err := s.received(ctx)
	if err != nil {
		return Receipt{}, err
	}
	// 只有新申请可以建立资源。
	if !found {
		if err = s.create(ctx); err != nil {
			return Receipt{}, err
		}
	}
	if err = s.tx.Commit(); err != nil {
		return Receipt{}, ErrUnavailable
	}
	return s.result, nil
}

// received 摘要不一致的重试不能重新接管已开通资料。
func (s *opening) received(ctx context.Context) (bool, error) {
	p, err := s.tx.HcmProvision.Query().Where(hcmprovision.RequestKey(s.in.RequestKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, ErrUnavailable
	}
	if p.Digest != s.digest || p.State != "ACTIVE" {
		return false, ErrReview
	}
	s.result = Receipt{p.TenantID, p.RootOrgID, p.InitialBookID, p.AdminUserID, p.State}
	return true, nil
}

// create 四个预设独立于赋权，初始权限只有一个核准的管理范围。
func (s *opening) create(ctx context.Context) error {
	if !s.validNew() {
		return ErrInvalid
	}
	if err := s.enterprise(ctx); err != nil {
		return err
	}
	// 预设沿用受保护编码和当前权限，冲突时禁止覆盖。
	if err := roles.EnsurePresetsInTx(ctx, s.tx, uint32(s.result.TenantID)); err != nil {
		return err
	}
	if err := s.initialBook(ctx); err != nil {
		return err
	}
	return s.record(ctx)
}

// record 组织映射期限与首管有效期相互独立，初始映射不设置截止日期。
func (s *opening) record(ctx context.Context) error {
	r, in := s.result, s.in
	if err := s.mapRoot(ctx); err != nil {
		return err
	}
	// 只有全新的企业没有旧授权，已有企业仍要走安装时的清点。
	if in.TenantID == 0 {
		if err := grantbasis.VerifyOpened(ctx, s.tx, r.TenantID); err != nil {
			return err
		}
	}
	// 初次激活与核准资料同时提交。
	s.result.State = "ACTIVE"
	return s.tx.HcmProvision.Create().SetTenantID(r.TenantID).SetRootOrgID(r.RootOrgID).SetInitialBookID(r.InitialBookID).
		SetAdminUserID(r.AdminUserID).SetState(s.result.State).SetKind(in.Kind).SetTimeZone(in.TimeZone).
		SetCustomerKey(in.CustomerKey).SetRequestKey(in.RequestKey).SetOperator(in.Operator).SetEvidence(in.Evidence).SetDigest(s.digest).Exec(ctx)
}
