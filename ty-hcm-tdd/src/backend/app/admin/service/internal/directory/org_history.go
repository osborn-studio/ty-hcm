// Holo 根与原始节点是主数据，组织版本仅记录按业务日变化的属性。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

// orgHistory 事务内固定企业日历、平台组织与有效审批。
type orgHistory struct {
	roles.Editor                      // 当前权限与事务
	root         uint32               // 企业根
	today        string               // 当地业务日
	zone         string               // 企业时区
	key          string               // 受控人员键
	source       *orgSource           // 核准件目录
	rows         []orgperiod.Node     // 全部版本
	used         map[string]bool      // 已消费批准编号
	permits      map[string]orgPermit // 待办理依据
	approvals    []*api.OrgApproval   // 当前办理人可用核准件
}

// Tree 每次回查都以当前访问权为准。
func (u UserEditor) Tree(ctx context.Context, day string) (*api.OrgTree, error) {
	if err := u.Store.syncTree(ctx, u.Actor.TenantID, u.Actor.RequireShared); err != nil {
		return nil, err
	}
	var out *api.OrgTree
	op := roles.AccountOperation{Run: func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		ctx = viewer.NewSystemViewerContext(ctx)
		c := &command{kind: "org"}
		if err := u.authority(ctx, tx, c, false); err != nil {
			return err
		}
		// 锁内读取当前权限和组织版本，避免把历史组织误当成历史访问权。
		h := orgHistory{Editor: roles.Editor{Actor: u.Actor, Tx: tx, AccountSnapshot: s}}
		if err := h.load(ctx, c.op.RootID); err != nil {
			return err
		}
		var err error
		out, err = h.namedTree(ctx, day, c.op.Codes)
		return err
	}}
	err := u.Access.WithAccounts(ctx, u.Actor, op)
	return out, err
}

// load 只接受当前企业开通根与初始账套。
func (h *orgHistory) load(ctx context.Context, root uint32) error {
	t := h.Actor.TenantID
	p, err := h.Tx.HcmProvision.Query().Where(hcmprovision.TenantID(int64(t)), hcmprovision.State("ACTIVE")).Only(ctx)
	if err != nil || root == 0 || p.RootOrgID != int64(root) || p.InitialBookID != h.Actor.BookID {
		return ErrForbidden
	}
	h.root, h.zone = root, p.TimeZone
	h.today, err = orgclock.Day(h.Now, h.zone)
	if err != nil {
		return ErrConflict
	}
	return h.restore(ctx, p)
}

// restore 开通根及企业日历已确定，再装入审批材料及历史版本。
func (h *orgHistory) restore(ctx context.Context, p *ent.HcmProvision) error {
	var err error
	h.source, err = readOrgSource(h.Actor.TenantID)
	if err != nil {
		return err
	}
	if h.source != nil && (h.source.BookID != p.InitialBookID || h.source.RootID != h.root) {
		return ErrConflict
	}
	if err = h.loadVersions(ctx, p.Kind); err != nil || h.source == nil {
		return err
	}
	if err = h.loadPermits(); err != nil {
		return err
	}
	return h.limitLegacy(ctx)
}

// loadVersions 切换成功后永远使用库中版本，不再回填文件里的原始清册。
func (h *orgHistory) loadVersions(ctx context.Context, kind string) error {
	rows, err := h.Tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(h.Actor.TenantID))).Order(ent.Asc(hcmorgversion.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	h.used = map[string]bool{}
	if len(rows) == 0 && h.source != nil {
		return h.seed(ctx, kind)
	}
	for _, row := range rows {
		h.rows = append(h.rows, orgactivation.Node(row))
		h.used[row.ApprovalID] = true
	}
	return nil
}

// seed 基线只补充明确核实过的分类和品牌，绝不按名称猜测组织。
func (h *orgHistory) seed(ctx context.Context, kind string) error {
	s := h.source
	tr, err := orgLoad(ctx, h.Tx.Client(), h.Actor.TenantID)
	if err != nil {
		return err
	}
	if len(tr.nodes) != len(s.Baseline) || len(s.Baseline) == 0 || s.BaselineOn > h.today {
		return ErrConflict
	}
	if _, err = orgclock.Start(s.BaselineOn, h.zone); err != nil {
		return ErrConflict
	}
	return h.classify(tr, kind)
}

// classify 分类不改变原编号或原始名称。
func (h *orgHistory) classify(tr *orgTree, kind string) error {
	s := h.source
	for _, v := range s.Baseline {
		n := tr.nodes[v.ID]
		if n == nil || n.Code != v.Code || v.ID == h.root && v.Kind != kind {
			return ErrConflict
		}
		h.rows = append(h.rows, orgperiod.Node{ID: v.ID, Kind: v.Kind, Brand: v.Brand, Code: n.Code, Name: n.Name, ParentID: n.ParentId, LeaderID: n.LeaderId, Status: n.Status, From: s.BaselineOn})
	}
	if orgperiod.Validate(h.rows, h.root) != nil {
		return ErrConflict
	}
	return nil
}

// loadPermits 原批准人、申请人和登录人的自然人身份相互核验。
func (h *orgHistory) loadPermits() error {
	cat, err := scopecatalog.Load(h.Actor.TenantID, h.Actor.BookID)
	if err != nil {
		return ErrConflict
	}
	h.key = cat.ManagerKey(h.Actor.UserID)
	return h.visiblePermits()
}

// visiblePermits 排除已办理、已过期及其他人员的批准。
func (h *orgHistory) visiblePermits() error {
	h.permits = map[string]orgPermit{}
	seen := map[string]bool{}
	for _, p := range h.source.Approvals {
		a, err := p.parse()
		if err != nil || seen[a.ApprovalId] {
			return ErrConflict
		}
		// 同一批准号只允许绑定一份材料，其他申请人也不能重复占用。
		seen[a.ApprovalId] = true
		if h.key != p.Applicant || h.used[a.ApprovalId] || p.Until != nil && !p.Until.After(h.Now) || a.EffectiveOn < h.today {
			continue
		}
		if _, err = orgclock.Start(a.EffectiveOn, h.zone); err != nil {
			return ErrConflict
		}
		h.permits[a.ApprovalId] = p
		h.approvals = append(h.approvals, a)
	}
	return nil
}

// orgDate 按日期列原样写入，不把当地零点转成前一个 UTC 日。
func orgDate(v string) time.Time {
	day, _ := time.Parse(time.DateOnly, v)
	return day
}
