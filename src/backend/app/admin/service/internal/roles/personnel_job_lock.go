// 自管事务的后台作业只能通过服务端选取的持久任务定位企业，锁本身不代表办理授权。
package roles

import (
	"context"
	"math"

	"github.com/go-kratos/kratos/v2/transport"
	"github.com/tx7do/go-crud/viewer"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// personnelJob 限持久化的人事指令、交接投递、导出清理、迁出和资料清除，不接受自报企业或字符串任务名。
type personnelJob interface {
	*ent.HcmExecution | *ent.HcmPerDelivery | *ent.HcmPerArtifact | *ent.HcmPerBatch | *ent.HcmPerArchiveMap | *ent.HcmPerAsset | *ent.HcmPerRetention
}

// LockPersonnelJob 拒绝 HTTP、RPC 及人员请求。锁前后都核对任务实际归属，调用方还须核租约、状态及原办理资格。
// 只负责现有事务中的加锁，不构造登录人，不写入任务，不自动重发。
func LockPersonnelJob[T personnelJob](ctx context.Context, tx *ent.Tx, task T, related func(context.Context, *ent.Tx) ([]uint32, error)) (int64, error) {
	v, ok := viewer.FromContext(ctx)
	if _, request := transport.FromServerContext(ctx); request || !ok || !v.IsSystemContext() || v.UserID() != 0 || task == nil {
		return 0, ErrForbidden
	}
	job := jobScope(tx, task)
	if err := job.verify(ctx); err != nil {
		return 0, err
	}
	// 后台没有办理账号。如涉及原办理人等主体，必须通过 Related 预查并按同一顺序锁定。
	actor := Actor{TenantID: uint32(job.tenant)}
	version, ids, err := lockPersonnel(ctx, tx, actor, AccountOperation{Related: related})
	if err != nil {
		return 0, err
	}
	// Ent 的存在性查询会修改选择列，复核必须从独立的新查询开始。
	err = jobScope(tx, task).verify(ctx)
	if b, ok := any(task).(*ent.HcmPerBatch); err == nil && ok && related != nil {
		rememberPersonnel(ctx, tx, personnelOwner{tenant: actor.TenantID, batch: b.ID, related: ids})
	}
	return version, err
}

// jobIdentity 任务类型确定允许的表，存在性检查不持有后序业务行锁。
type jobIdentity struct {
	tenant int64                               // 受控任务的原企业。
	exists func(context.Context) (bool, error) // 按真实主键、企业和任务类别核对。
}

// verify 归属不匹配时不得以任务身份查询人员或继续写入。
func (j jobIdentity) verify(ctx context.Context) error {
	if j.tenant <= 0 || j.tenant > math.MaxUint32 || j.exists == nil {
		return ErrForbidden
	}
	ok, err := j.exists(ctx)
	if err == nil && !ok {
		return ErrForbidden
	}
	return err
}

// jobScope 真实任务号必须在本企业存在，组织审批指令不能借此获得人事处理入口。
func jobScope(tx *ent.Tx, source any) jobIdentity {
	switch x := source.(type) {
	case *ent.HcmExecution:
		return jobIdentity{x.TenantID, tx.HcmExecution.Query().Where(e.ID(x.ID), e.TenantID(x.TenantID), e.HandlerCodeHasPrefix("PER_")).Exist}
	case *ent.HcmPerDelivery:
		return jobIdentity{x.TenantID, tx.HcmPerDelivery.Query().Where(d.ID(x.ID), d.TenantID(x.TenantID)).Exist}
	case *ent.HcmPerBatch:
		return jobIdentity{x.TenantID, tx.HcmPerBatch.Query().Where(b.ID(x.ID), b.TenantID(x.TenantID)).Exist}
	case *ent.HcmPerArtifact:
		return jobIdentity{x.TenantID, tx.HcmPerArtifact.Query().Where(r.ID(x.ID), r.TenantID(x.TenantID)).Exist}
	// 清理和迁出按其原受控资料核对。
	case *ent.HcmPerArchiveMap:
		return jobIdentity{x.TenantID, tx.HcmPerArchiveMap.Query().Where(m.ID(x.ID), m.TenantID(x.TenantID)).Exist}
	case *ent.HcmPerAsset:
		return jobIdentity{x.TenantID, tx.HcmPerAsset.Query().Where(a.ID(x.ID), a.TenantID(x.TenantID)).Exist}
	case *ent.HcmPerRetention:
		return jobIdentity{x.TenantID, tx.HcmPerRetention.Query().Where(l.ID(x.ID), l.TenantID(x.TenantID)).Exist}
	}
	return jobIdentity{}
}
