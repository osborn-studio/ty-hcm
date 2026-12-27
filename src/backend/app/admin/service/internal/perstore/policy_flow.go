// 审批草案只允许固定一至两步。规则生效与政策核准在同一个事务内完成。
package perstore

import (
	"encoding/json"
	"math"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PolicyImpact 只把实际作用域传给本次事务中的待办复核，不传任意查询文本。
type PolicyImpact struct {
	Subtype  string     // 子类
	Company  string     // 签发的业务公司
	Employer string     // 名册或启用政策明示的实际雇主
	Books    []int64    // 适用业务账套
	Units    []int64    // 整体适用组织
	Position string     // 岗位或编制的稳定键
	Quota    string     // 按企业保护的实际额度键
	From     time.Time  // 变更起日
	Until    *time.Time // 首个不适用日，空为开放末段
}

// impact 关联名册的调整只检查相应岗位。
func (s policySpec) impact(x *policyDesk) PolicyImpact {
	v := PolicyImpact{Subtype: s.Subtype, Company: s.Company, Books: slices.Clone(s.Books),
		Units: slices.Clone(s.Units), From: x.next.ValidFrom, Until: x.next.ValidUntil}
	if s.enable != nil {
		v.Employer = s.enable.Employer
	}
	if s.post != nil {
		v.Position, v.Quota, v.Employer = s.post.Position, s.post.Quota, s.post.Employer
	}
	if s.capacity != nil {
		v.Position, v.Quota = s.capacity.Position, s.capacity.Quota
	}
	return v
}

// PolicyRoute 用于核对固定审批的当前团队资格。
type PolicyRoute struct {
	Key     string      // 同企业稳定业务键
	Form    string      // 办理表单
	Object  string      // 目录对象
	Org     int64       // 真实组织
	Company string      // 业务公司
	From    time.Time   // 生效日
	Steps   []flow.Node // 核实后的顺序与指派
}

// routePolicy 冻结经核准的表单、目录对象及节点。
type routePolicy struct {
	policyArea
	Form   string            `json:"formKey"`  // 服务端固定表单
	Object string            `json:"objectId"` // 当前目录标识
	Steps  []json.RawMessage `json:"steps"`    // 每个节点单独核实白名单
	nodes  []flow.Node       // 已核实节点
}

// parseRoute 仅允许现有七类表单，不支持自定义路由。
func (s policySpec) parseRoute(raw []byte) (policySpec, error) {
	q := &routePolicy{}
	if decode(raw, q) != nil || !keys(q.Object) || len(q.Units) != 1 {
		return policySpec{}, roles.ErrInvalid
	}
	actions, err := flow.PersonnelActions(q.Form, len(q.Steps))
	if err != nil {
		return policySpec{}, roles.ErrInvalid
	}
	for i, v := range q.Steps {
		// 以服务端固定步骤核对原件，不能用旧 review 替换接收确认。
		n, err := routeNode(v, i+1, actions[i])
		if err != nil {
			return policySpec{}, err
		}
		q.nodes = append(q.nodes, n)
	}
	s.route = q
	return s, nil
}

// routeNode 编号连续，资格和指派分别验证。
func routeNode(raw []byte, index int, action string) (flow.Node, error) {
	var n struct {
		Step   int    `json:"step"`          // 指派次序
		Action string `json:"qualification"` // 要求的处理资格
		Mode   string `json:"mode"`          // 固定模式
		Role   uint32 `json:"roleId"`        // 企业角色
		Person string `json:"personKey"`     // 固定指派时的人员
	}
	// 没有明示资格的节点不能签发。
	if decode(raw, &n) != nil || n.Step != index || n.Action != action {
		return flow.Node{}, roles.ErrInvalid
	}
	return flow.Node{Action: action, Code: action, Mode: n.Mode, RoleID: n.Role, PersonKey: n.Person}, nil
}

// publishFlow 准入和模板步骤分别核验，实际人员资格必须由当前团队授权证明。
func (x *policyDesk) publishFlow(s *routePolicy) error {
	n := x.next
	if x.Qualify == nil || x.Tenant > math.MaxUint32 || n.RevisionNo > math.MaxInt32 {
		return roles.ErrForbidden
	}
	req := PolicyRoute{Key: n.PolicyKey, Form: s.Form, Object: s.Object, Org: s.Units[0], Company: s.Company, From: n.ValidFrom, Steps: slices.Clone(s.nodes)}
	if !x.Qualify(req) {
		return roles.ErrForbidden
	}
	zone, err := time.LoadLocation(s.Zone)
	if err != nil {
		return err
	}
	// 开放末段以平台可表示的最后一天作为时刻上界。
	a := s.window(n, zone)
	if err = x.checkWindow(a); err != nil {
		return err
	}
	return x.insertFlow(a)
}

// window 业务日零时按账套时区换算，不能直接使用数据库日期的 UTC 时刻。
func (s *routePolicy) window(n *ent.HcmPerPolicy, zone *time.Location) flow.Rule {
	at := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone) }
	a := flow.Rule{TenantID: uint32(n.TenantID), BookID: s.Books[0], CompanyKey: s.Company, BusinessCode: "PER", FormKey: s.Form,
		Scope: []string{s.Object}, Nodes: s.nodes, Start: at(n.ValidFrom), End: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}
	if n.ValidUntil != nil {
		a.End = at(*n.ValidUntil)
	}
	return a
}

// checkWindow 只允许收口原核准版，不能覆盖原有旧表单，其他活动时段都要判交。
func (x *policyDesk) checkWindow(a flow.Rule) error {
	rows, err := x.tx.HcmFlowRule.Query().Where(r.TenantID(x.Tenant), r.BookID(x.Book), r.BusinessCode("PER"), r.RuleKey(x.key.key)).
		Order(ent.Asc(r.FieldRevisionNo, r.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	return x.flowWindows(a, rows)
}

// flowWindows 区分前版和普通历史。业务范围取核准的固定键，不按可变展示文本匹配。
func (x *policyDesk) flowWindows(a flow.Rule, rows []*ent.HcmFlowRule) error {
	old, closed := []flow.Rule{}, false
	for _, row := range rows {
		if row.CompanyKey != a.CompanyKey || row.FormKey != a.FormKey || int64(row.RevisionNo) >= x.next.RevisionNo {
			return roles.ErrConflict
		}
		// 原政策若已被签发就属于已采用，禁止借同日起作废。
		if x.prior != nil && int64(row.RevisionNo) == x.prior.RevisionNo {
			if !row.ValidFrom.Before(a.Start) || row.RevokedAt != nil {
				return roles.ErrConflict
			}
			closed = true
		} else if row.RevokedAt == nil {
			v := a
			v.Start, v.End = row.ValidFrom, row.ValidUntil
			old = append(old, v)
		}
	}
	return x.closeWindow(a, old, closed)
}

// closeWindow 先核实原签发版存在，未签发的旧规则不能冒充本次发布。
func (x *policyDesk) closeWindow(a flow.Rule, old []flow.Rule, closed bool) error {
	if err := flow.CheckRule(a, old); err != nil {
		return err
	}
	if x.prior == nil {
		return nil
	}
	if !closed {
		return roles.ErrConflict
	}
	return x.finishFlow(a)
}

// finishFlow 对应的原行必须仍开放且恰好一条。
func (x *policyDesk) finishFlow(a flow.Rule) error {
	count, err := x.tx.HcmFlowRule.Update().Where(r.TenantID(x.Tenant), r.BookID(x.Book), r.BusinessCode("PER"), r.RuleKey(x.key.key),
		r.RevisionNo(int32(x.prior.RevisionNo)), r.ValidUntilGT(a.Start)).SetValidUntil(a.Start).AddVersion(1).Save(x.ctx)
	if err != nil {
		return err
	}
	if count != 1 {
		return roles.ErrConflict
	}
	return nil
}

// insertFlow 原规则键与政策键和修订一一对应，原单按规则编号继续回读。
func (x *policyDesk) insertFlow(a flow.Rule) error {
	scope, err := json.Marshal(a.Scope)
	if err != nil {
		return err
	}
	nodes, err := json.Marshal(a.Nodes)
	if err != nil {
		return err
	}
	// 固定步骤和发布事件共用同一时钟。
	return x.tx.HcmFlowRule.Create().SetTenantID(x.Tenant).SetBookID(x.Book).SetRuleKey(x.key.key).SetRevisionNo(int32(x.next.RevisionNo)).
		SetCompanyKey(a.CompanyKey).SetBusinessCode(a.BusinessCode).SetFormKey(a.FormKey).SetScopeSpec(scope).SetNodes(nodes).
		SetValidFrom(a.Start).SetValidUntil(a.End).SetPublishedBy(x.User).SetPublishedAt(x.Now).Exec(x.ctx)
}
