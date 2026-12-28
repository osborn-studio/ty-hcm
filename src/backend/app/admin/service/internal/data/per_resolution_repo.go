// 合并、拆回按企业锁内固定顺序取得两份档案及归属清单。禁止直接对外投影。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// ResolutionPair 原申请确定两份档案，拆回时从保留人转回原归属。
type ResolutionPair struct {
	Tenant int64  // 企业
	From   int64  // 转出人
	To     int64  // 接受人
	Kind   string // 合并或拆回
}

// ResolutionFacts 仅供同一事务内复查，身份证件和工资卡只加载引用。
type ResolutionFacts struct {
	BlockingRevision int64                   `json:"-"` // 仅用于同事务回查已核实的阻断单据，不直接对外展示。
	From             *ent.HcmPerPerson       // 转出档
	To               *ent.HcmPerPerson       // 接受档
	Jobs             []*ent.HcmPerEmployment // 历次雇佣
	Segments         []*ent.HcmPerSegment    // 全部任职段
	Bindings         []*ent.HcmPersonBinding // 原账号和当前账号
	Dockets          []*ent.HcmPerDocket     // 原单，按状态复核冲突
	PendingReviews   map[int64]bool          `json:"-"` // 换卡修订是否仍有待办核对
	Uses             []*ent.HcmPerStaffUse   // 历次工作号和公司主号
	Owners           []*ent.HcmPerStaffOwner // 首次认领依据
	Profiles         []*ent.HcmPerProfile    // 已封存的版本引用
	Retentions       []*ent.HcmPerRetention  // 使用权及清除期限
	Handoffs         []*ent.HcmPerHandoff    // 相关交接清单
}

// resolutionLock 批量装载期间只用本次事务，不在列表中逐项查库。
type resolutionLock struct {
	ResolutionPair                 // 已核企业及方向
	ctx            context.Context // 当前上下文
	tx             *ent.Tx         // 持有企业锁
	facts          ResolutionFacts // 原始记录
}

// LockResolutionPair 不依赖当前登录账套过滤工作，调用方逐项验双份范围。
func LockResolutionPair(ctx context.Context, tx *ent.Tx, q ResolutionPair) (*ResolutionFacts, error) {
	if tx == nil || q.Tenant <= 0 || q.From <= 0 || q.To <= 0 || q.From == q.To || q.Kind != "MERGE" && q.Kind != "SPLIT" {
		return nil, roles.ErrInvalid
	}
	l := resolutionLock{ResolutionPair: q, ctx: ctx, tx: tx}
	for _, load := range []func() error{l.pair, l.jobs, l.workDetails, l.dockets, l.bindings, l.numbers, l.profiles} {
		if err := load(); err != nil {
			return nil, err
		}
	}
	return &l.facts, nil
}

// pair 一并查出已指向任一方的下级别名，避免对已并档重复操作。
func (l *resolutionLock) pair() error {
	rows, err := l.tx.HcmPerPerson.Query().Where(p.TenantID(l.Tenant), p.Or(
		p.IDIn(l.From, l.To), p.CanonicalIDIn(l.From, l.To))).Order(ent.Asc(p.FieldID)).ForUpdate().All(l.ctx)
	if err != nil {
		return err
	}
	return l.selectPair(rows)
}

// selectPair 缺失与越权按同一错误处理。
func (l *resolutionLock) selectPair(rows []*ent.HcmPerPerson) error {
	for _, r := range rows {
		switch r.ID {
		case l.From:
			l.facts.From = r
		case l.To:
			l.facts.To = r
		}
	}
	// 任一方缺失不向发起人透露另一方详情。
	if l.facts.From == nil || l.facts.To == nil {
		return roles.ErrForbidden
	}
	if len(rows) != 2 || !l.direction() {
		return roles.ErrConflict
	}
	return nil
}

// direction 仅可把当前保留人的原别名拆回。
func (l *resolutionLock) direction() bool {
	a, b := l.facts.From, l.facts.To
	if a.State != "ACTIVE" || a.CanonicalID != nil {
		return false
	}
	if l.Kind == "MERGE" {
		return b.State == "ACTIVE" && b.CanonicalID == nil
	}
	return b.State == "MERGED" && b.CanonicalID != nil && *b.CanonicalID == a.ID
}

// bindings 平台人员键没有企业列，复用全局绑定锁，上层仍须核清全部成员与账号代次。
func (l *resolutionLock) bindings() error {
	rows, err := l.tx.HcmPersonBinding.Query().Where(binding.PersonKeyIn(l.facts.From.PersonKey, l.facts.To.PersonKey)).
		Order(ent.Asc(binding.FieldID)).ForUpdate().All(viewer.NewSystemViewerContext(l.ctx))
	l.facts.Bindings = rows
	return err
}
