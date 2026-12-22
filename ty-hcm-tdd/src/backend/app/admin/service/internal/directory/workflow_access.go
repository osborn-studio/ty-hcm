package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"strings"
)

// allow 每个动作都要求同一条真实授权同时覆盖业务、对象、时段与字段。
func (t *ticket) allow(m *scopeproof.Colleague, action string) bool {
	if m == nil || t.Scope == 0 {
		return false
	}
	for _, i := range t.team.Catalog.Items {
		if i.Resource != "organization" || i.Action != action {
			continue
		}
		for _, r := range m.Rows {
			if r.ItemID != i.ID || r.ObjectID != t.Form.ObjectId || r.Key != fmt.Sprint(t.Scope) || r.Group != "" {
				continue
			}
			if t.allowedRow(m, i, r) {
				return true
			}
		}
	}
	return false
}

// allowedRow 目录配置了流程、状态和字段用途时必须逐项命中。
func (t *ticket) allowedRow(m *scopeproof.Colleague, i scopecatalog.Item, r scopeproof.Row) bool {
	p, err := scopecatalog.NormalizeProfile(i.Profile)
	if err != nil {
		return false
	}
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now, Date: t.history.today,
		Menu: i.Resource, Action: i.Action, Actor: m.Person, Maker: t.Value.Owner.PersonKey, State: "STATELESS", Objects: []string{r.ObjectID}}
	if day := t.Form.GetOrganization().GetEffectiveOn(); day != "" {
		q.Date = day
	}
	t.requireFields(&q, i, p)
	g := policy.Grant{Tenant: q.Tenant, Book: r.BookID, Member: q.Member, From: q.At, Until: r.Until, First: r.First, Last: r.Last, Enabled: true,
		Menu: i.Resource, Action: i.Action, Flow: p.Flow, Node: p.Node, State: p.States, Fields: p.Fields, Ceiling: q.Objects, Objects: q.Objects}
	return policy.Allows(q, []policy.Grant{g})
}

// workUse 按实际输出用途校验字段能力。
func workUse(action string) string {
	switch action {
	case "create", "move", "update", "merge", "disable":
		return "write"
	case "download":
		return "export"
	}
	return "read"
}

// actionNode 退回必须命中当前冻结步骤。
func (t *ticket) actionNode(action string) string {
	if action == "return" {
		return t.stepAction()
	}
	return action
}

// owner 经办人发生重新绑定时禁止沿用旧身份。
func (t *ticket) owner() bool { return t.Value.Owner == workActor(t.me) && t.canStart(t.me) }

// canStart 改隶需同时有原门店和接收方的权限。
func (t *ticket) canStart(m *scopeproof.Colleague) bool {
	if !t.allow(m, strings.ToLower(t.Form.Business)) {
		return false
	}
	org := t.Form.Organization
	if org == nil {
		return true
	}
	if t.Form.Business == "MERGE" {
		return org.MergeId != 0 && t.canReceive(m, org.MergeId)
	}
	return t.Form.Business != "MOVE" || org.ParentId == 0 || t.canReceive(m, org.ParentId)
}

// canReceive 接收方是同一账套授权的有效父组织。
func (t *ticket) canReceive(m *scopeproof.Colleague, id uint32) bool {
	for _, s := range t.scopes() {
		if s.Business == "CREATE" && s.OrgId == id {
			copy := t.blank(s)
			return copy.allow(m, "create")
		}
	}
	return false
}

// blank 草稿不接收客户端提供的申请身份。
func (x *workSession) blank(s *api.WorkChoice) *ticket {
	t := &ticket{workSession: x}
	t.Scope = s.OrgId
	t.Form = &api.WorkForm{Business: s.Business, ObjectId: s.Id}
	t.Value = flow.Revision{State: "DRAFT", Number: 1, Version: 1, Owner: workActor(x.me)}
	return t
}

// managers 固定范围的当前负责人取自 Holo 生效树。
func (t *ticket) managers() []string {
	h := t.history
	tree, err := orgperiod.At(h.rows, h.root, h.today)
	if err != nil {
		return nil
	}
	leader := tree[t.Scope].LeaderID
	for _, m := range t.team.Members {
		if leader > 0 && m.UserID == leader {
			return []string{m.Person}
		}
	}
	return nil
}

// requireFields 核对字段用途和审批节点。
func (t *ticket) requireFields(q *policy.Request, i scopecatalog.Item, p scopecatalog.Profile) {
	if i.Profile != nil {
		q.State = t.Value.State
		if p.Flow != "" {
			q.Flow, q.Node = i.Action, t.actionNode(i.Action)
		}
		if len(p.Fields) > 0 || i.Action == "download" {
			q.Fields = map[string]string{"organization": workUse(i.Action)}
		}
	}
}
