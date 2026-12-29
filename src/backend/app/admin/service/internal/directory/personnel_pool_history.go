// 同根单据的历史当事人回避，对原键、别名及绑定更替前后均生效。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	involvement "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	revision "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// poolParties 只取回避所需的标识，不查询另一账套的申请内容。
type poolParties struct {
	tenant  int64               // 同一企业。
	roots   []int64             // 同组原单。
	cases   map[int64]int64     // 原单到根单。
	parties map[int64][]string  // 根单参与人和身份关系起点。
	edges   map[string][]string // 别名、同账号历次绑定、正式档案的双向联系。
	people  []int64             // 关联正式档案。
}

// poolHistory 一次性装载当前页面所涉的回避依据。
func (x *workSession) poolHistory(rows []*ent.HcmPerDocket, tickets map[int64]*approvalTicket) error {
	h := poolParties{tenant: int64(x.Actor.TenantID), cases: map[int64]int64{}, parties: map[int64][]string{}, edges: map[string][]string{}}
	for _, d := range rows {
		h.roots = append(h.roots, d.RootCaseID)
	}
	// 历史身份若未能读取，不得视作无关联。
	if err := h.load(x); err != nil {
		return err
	}
	return h.assignExclusions(x, rows, tickets)
}

// assignExclusions 按根单逐一排除曾经参与办理的自然人。
func (h *poolParties) assignExclusions(x *workSession, rows []*ent.HcmPerDocket, tickets map[int64]*approvalTicket) error {
	for _, d := range rows {
		t := tickets[d.CaseID]
		if t.pool == nil {
			continue
		}
		aliases, err := t.routeAliases()
		if err != nil {
			return err
		}
		t.pool.excluded = h.exclusions(d, aliases)
		// 复用 0016 已核实的原创建、历任经办和实际提出人，不把指派人视作接手者。
		for _, m := range x.team.Members {
			if t.owners.excluded(m.Person, aliases) {
				t.pool.excluded[m.Person] = true
			}
		}
	}
	return nil
}

// load 固定次数批量查询历史链，不按每笔待办查库。
func (h *poolParties) load(x *workSession) error {
	rows, err := x.Tx.HcmPerDocket.Query().Where(docket.TenantID(h.tenant), docket.RootCaseIDIn(h.roots...)).
		Select(docket.FieldCaseID, docket.FieldRootCaseID, docket.FieldSubjectKey, docket.FieldPersonID, docket.FieldOwnerBindingID).All(x.ctx)
	if err != nil {
		return err
	}
	for _, d := range rows {
		h.cases[d.CaseID] = d.RootCaseID
		h.add(d.RootCaseID, d.SubjectKey, poolBindingKey(d.OwnerBindingID))
		// 已建档人员还需关联正式人员键，未建档登记仍保留原主体。
		if d.PersonID != nil {
			h.people = append(h.people, *d.PersonID)
			h.add(d.RootCaseID, fmt.Sprintf("\x00p:%d", *d.PersonID))
		}
	}
	if err = h.participants(x); err != nil {
		return err
	}
	return h.identities(x)
}

// participants 已办接收或批准不等于经办，否则会误拦同人第二步。
func (h *poolParties) participants(x *workSession) error {
	rows, err := x.Tx.HcmPerInvolvement.Query().Where(involvement.TenantID(h.tenant), involvement.RootCaseIDIn(h.roots...)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if slices.Contains([]string{"RECEIVE", "APPROVE", "APPROVER", "APPROVED", "RETURN", "WITHDRAW", "SUSPEND", "REASSIGN", "EXCEPTION_RETURN", "REVIEW", "CHECK", "CHECK_NAME", "INSPECT", "INSPECTOR"}, r.RoleCode) {
			continue
		}
		h.add(r.RootCaseID, r.RolePersonKey, valueOf(r.RolePrincipalKey), poolBindingKey(r.RoleBindingID))
		if r.RoleCode != "TAKEOVER" {
			h.add(r.RootCaseID, r.ActorKey, valueOf(r.PrincipalKey), poolBindingKey(r.BindingID))
		}
	}
	// 早期受理可能尚无参与记录，另取旧版真实经办与提交绑定。
	return h.revisions(x)
}

// revisions 同一根的历次修订和本人专用入口均产生回避关系。
func (h *poolParties) revisions(x *workSession) error {
	var ids []int64
	for id := range h.cases {
		ids = append(ids, id)
	}
	rows, err := x.Tx.HcmRevision.Query().Where(revision.TenantID(h.tenant), revision.CaseIDIn(ids...)).
		Select(revision.FieldCaseID, revision.FieldOwnerBindingID, revision.FieldSubmitterBindingID).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		h.add(h.cases[r.CaseID], poolBindingKey(r.OwnerBindingID), poolBindingKey(valueOf(r.SubmitterBindingID)))
	}
	return h.selfParticipants(x, ids)
}

// selfParticipants 本人入口的账号和历史绑定也属于本单回避依据。
func (h *poolParties) selfParticipants(x *workSession, ids []int64) error {
	self, err := x.Tx.HcmPerEntryAccess.Query().Where(access.TenantID(h.tenant), access.CaseIDIn(ids...)).
		Select(access.FieldCaseID, access.FieldBindingID, access.FieldUserID).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range self {
		h.add(h.cases[r.CaseID], poolBindingKey(valueOf(r.BindingID)), fmt.Sprintf("\x00u:%d", r.UserID))
	}
	return nil
}

// identities 只处理本企业成员的历史身份，失去审批权不解除曾经办的回避。
func (h *poolParties) identities(x *workSession) error {
	people, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(h.tenant), person.IDIn(h.people...)).Select(person.FieldPersonKey).All(x.ctx)
	if err != nil {
		return err
	}
	for _, p := range people {
		h.link(fmt.Sprintf("\x00p:%d", p.ID), p.PersonKey)
	}
	return h.linkAccounts(x)
}

// linkAccounts 沿企业成员批量关联原账号和曾用绑定，不以登录名判断同一人。
func (h *poolParties) linkAccounts(x *workSession) error {
	users, err := x.Tx.Membership.Query().Where(membership.TenantID(x.Actor.TenantID)).Select(membership.FieldUserID).All(x.ctx)
	if err != nil {
		return err
	}
	var ids []int64
	for _, u := range users {
		if u.UserID != nil {
			ids = append(ids, int64(*u.UserID))
		}
	}
	// 现用和已结束的绑定都保留在回避关系中。
	bindings, err := x.Tx.HcmPersonBinding.Query().Where(binding.UserIDIn(ids...)).Select(binding.FieldUserID, binding.FieldPersonKey).All(x.ctx)
	if err != nil {
		return err
	}
	for _, b := range bindings {
		h.link(poolBindingKey(b.ID), b.PersonKey)
		h.link(fmt.Sprintf("\x00u:%d", b.UserID), b.PersonKey)
	}
	return nil
}

// poolBindingKey 不把可空列解释为共同的身份。
func poolBindingKey(id int64) string {
	if id <= 0 {
		return ""
	}
	return fmt.Sprintf("\x00b:%d", id)
}

// add 缺省委托人不形成关联。
func (h *poolParties) add(root int64, keys ...string) {
	for _, key := range keys {
		if key != "" {
			h.parties[root] = append(h.parties[root], key)
		}
	}
}

// link 曾绑定和已核别名均双向回避。
func (h *poolParties) link(a, b string) {
	h.edges[a] = append(h.edges[a], b)
	h.edges[b] = append(h.edges[b], a)
}

// exclusions 仅对本单生效的拟合并关系不写入其他单的关系图。
func (h poolParties) exclusions(d *ent.HcmPerDocket, aliases map[string]string) map[string]bool {
	// 共享整批的只读关系图，别名只追加到当前单独立的邻接表。
	extra := poolParties{edges: make(map[string][]string, len(aliases))}
	for old, current := range aliases {
		extra.link(old, current)
	}
	queue := slices.Clone(h.parties[d.RootCaseID])
	seen := map[string]bool{}
	// 访问过的身份不重复展开。
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		if !seen[key] {
			seen[key] = true
			queue = append(queue, h.edges[key]...)
			queue = append(queue, extra.edges[key]...)
		}
	}
	return seen
}
