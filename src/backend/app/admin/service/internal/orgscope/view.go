// 组织历史和账套映射在本次权限读取事务内只批量加载一次。
package orgscope

import (
	"context"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// Query 仅接收调用者在事务内核准过的企业和启用账套。
type Query struct {
	TenantID uint32    // 企业编号
	At       time.Time // 会话核验时刻
	Books    []int64   // 当前允许核验的账套
}

// period 最近一次归属变更与下一次已预约变更，零值表示该方向无界限。
type period struct {
	changed time.Time // 旧授权不可跨过此时刻复活
	next    time.Time // 当前范围按此时刻提前截止
}

// View 保留生效日历和平台投影的交集，不能脱离构造它的事务。
type View struct {
	tenant     int64                       // 企业编号
	current    map[uint32]orgperiod.Node   // 指定时刻的核准组织
	published  map[int64]bool              // 已投影的组织版本
	boundaries map[uint32]period           // 每个节点自身的归属变更
	mappings   map[int64][]*ent.HcmBookOrg // 账套实际覆盖范围
	people     personIndex                 // 本企业有效绑定与账套核准人员的交集
}

// Load 尚未接入组织版本的企业继续使用原受控目录，已有版本时必须核对真实映射。
func Load(ctx context.Context, db *ent.Client, q Query) (*View, error) {
	if ctx == nil || db == nil || q.TenantID == 0 || q.At.IsZero() || len(q.Books) == 0 {
		return nil, ErrInvalid
	}
	tenant := int64(q.TenantID)
	rows, err := db.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(tenant)).Order(ent.Asc(hcmorgversion.FieldValidFrom)).
		Select(versionColumns()...).All(ctx)
	if err != nil {
		return nil, err
	}
	v := &View{tenant: tenant, published: map[int64]bool{}, boundaries: map[uint32]period{}, mappings: map[int64][]*ent.HcmBookOrg{}}
	// 即使没有组织历史，指定人员也需有有效身份依据。
	if err = v.loadPeople(ctx, db, q); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return v, nil
	}
	return v.loadTree(ctx, db, q, rows)
}

// versionColumns 预约版和历史版都参与断档核验，不读取审批证据及操作账号。
func versionColumns() []string {
	return []string{hcmorgversion.FieldID, hcmorgversion.FieldOrgID, hcmorgversion.FieldParentID, hcmorgversion.FieldLeaderID,
		hcmorgversion.FieldMergeID, hcmorgversion.FieldKind, hcmorgversion.FieldBrand, hcmorgversion.FieldName, hcmorgversion.FieldCode,
		hcmorgversion.FieldStatus, hcmorgversion.FieldValidFrom, hcmorgversion.FieldValidUntil,
		hcmorgversion.FieldEffectiveAt, hcmorgversion.FieldApprovalID, hcmorgversion.FieldAppliedAt}
}

// loadTree 核准组织目录启用后只从本租户加载组织版本。
func (v *View) loadTree(ctx context.Context, db *ent.Client, q Query, rows []*ent.HcmOrgVersion) (*View, error) {
	// 只认原开账时核准的企业根和公司日历。
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(v.tenant), hcmprovision.State("ACTIVE")).Only(ctx)
	if err != nil {
		return nil, err
	}
	if err = v.history(p, q.At, rows); err != nil {
		return nil, err
	}
	return v, v.links(ctx, db, q)
}

// links 账套映射记录的是精确时刻，不能把账套当地日误作公司组织生效日。
func (v *View) links(ctx context.Context, db *ent.Client, q Query) error {
	links, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(v.tenant), hcmbookorg.BookIDIn(q.Books...),
		hcmbookorg.Business("HR"), hcmbookorg.PurposeIn("PRIMARY", "SUMMARY"), hcmbookorg.ValidFromLTE(q.At),
		hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(q.At))).All(ctx)
	if err != nil {
		return err
	}
	// 同企业不同账套分开保留，即使覆盖的是同一个组织。
	for _, link := range links {
		v.mappings[link.BookID] = append(v.mappings[link.BookID], link)
	}
	return nil
}

// history 按企业日历复核每个生效时刻，同日父子切换只计算一次日界。
func (v *View) history(p *ent.HcmProvision, at time.Time, rows []*ent.HcmOrgVersion) error {
	day, err := orgclock.Day(at, p.TimeZone)
	if err != nil || int64(uint32(p.RootOrgID)) != p.RootOrgID {
		return ErrInvalid
	}
	nodes, err := v.versions(p.TimeZone, at, rows)
	if err != nil {
		return err
	}
	v.current, err = orgperiod.At(nodes, uint32(p.RootOrgID), day)
	return err
}

// versions 按节点依次记录前后版本和已核准的归属边界。
func (v *View) versions(zone string, at time.Time, rows []*ent.HcmOrgVersion) ([]orgperiod.Node, error) {
	nodes := make([]orgperiod.Node, 0, len(rows))
	prev := map[uint32]orgperiod.Node{}
	starts := map[string]time.Time{}
	// 基线和预约均按服务端记录的原始企业日历处理。
	for _, r := range rows {
		n := orgactivation.Node(r)
		if !consistent(r, n) || !sameDay(starts, n.From, zone, r.EffectiveAt) {
			return nil, ErrInvalid
		}
		v.track(r, prev[n.ID], n, at)
		prev[n.ID] = n
		nodes = append(nodes, n)
	}
	return nodes, v.gaps(nodes, zone, at)
}

// gaps 版本断档时提前到旧版截止日收回授权，连续的改名或负责人变更不影响原授权。
func (v *View) gaps(nodes []orgperiod.Node, zone string, at time.Time) error {
	next := map[uint32]string{}
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		following := next[n.ID]
		next[n.ID] = n.From
		// 前后两版首尾相接时无需提前收回授权。
		if n.Until == following {
			continue
		}
		if n.Until == "" || following != "" && n.Until > following {
			return ErrInvalid
		}
		if err := v.expire(n, zone, at); err != nil {
			return err
		}
	}
	return nil
}

// expire 当前时刻之前的断档由后继版的签发界限拦截。
func (v *View) expire(n orgperiod.Node, zone string, at time.Time) error {
	end, err := orgclock.Start(n.Until, zone)
	if err != nil {
		return ErrInvalid
	}
	if end.After(at) {
		p := v.boundaries[n.ID]
		p.next = earlier(p.next, end)
		v.boundaries[n.ID] = p
	}
	return nil
}

// consistent 禁止越界的大编号被截断后刚好与本企业其他节点相同。
func consistent(r *ent.HcmOrgVersion, n orgperiod.Node) bool {
	return int64(n.ID) == r.OrgID && (r.ParentID == nil || int64(n.ParentID) == *r.ParentID) &&
		(r.MergeID == nil || int64(n.MergeID) == *r.MergeID) && (r.LeaderID == nil || int64(n.LeaderID) == *r.LeaderID)
}

// sameDay 每个本地日期只计算一个起始时刻。
func sameDay(starts map[string]time.Time, day, zone string, effective time.Time) bool {
	if _, seen := starts[day]; !seen {
		t, err := orgclock.Start(day, zone)
		if err != nil {
			return false
		}
		starts[day] = t
	}
	return starts[day].Equal(effective)
}

// track 记录原有分配不得跨越的最近归属变动。改名和更换负责人不截断已有授权。
func (v *View) track(r *ent.HcmOrgVersion, before, n orgperiod.Node, at time.Time) {
	v.published[r.ID] = r.AppliedAt != nil && !r.AppliedAt.After(at)
	baseline := before.ID == 0 && r.ApprovalID == "baseline-"+strconv.FormatInt(r.OrgID, 10)
	if baseline || !moved(before, n) && before.Until == n.From {
		return
	}
	current := v.boundaries[n.ID]
	// 晚于日界提交的变动还需排除当天变更前已签发的授权。
	if r.EffectiveAt.After(at) {
		current.next = earlier(current.next, r.EffectiveAt)
	} else {
		current.changed = r.EffectiveAt
		if r.AppliedAt != nil && r.AppliedAt.After(current.changed) {
			current.changed = *r.AppliedAt
		}
	}
	v.boundaries[n.ID] = current
}
