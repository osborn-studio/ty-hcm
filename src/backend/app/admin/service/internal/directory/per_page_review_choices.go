// 四种核对使用各自原始资格，处置人不能指定任意成员。
package directory

import (
	"fmt"
	"slices"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardRedispatch 将换卡服务的原单复验与升代接入同一业务事务。
type CardRedispatch func(*ProfileSession, int64, *ent.HcmPerReview) (CardReviewPlan, error)

// CardReviewPlan 不向处置人交付原卡的可读信息。
type CardReviewPlan struct {
	Sources []data.CardSource // 通过原单校验的实际来源
	Apply   func() error      // 仅在提交且预览凭据匹配时调用
}

// reviewPlan 按原来源集合计算凭据，确认时必须逐项一致。
type reviewPlan struct {
	*reviewSet
	ids   []uint32          // 核对成员
	basis string            // 当前来源与原件摘要
	apply func(int64) error // 本次原子换代
}

// reviewActionKind 禁止从客户端任意拼接动作或其他业务。
func reviewActionKind(action string) string {
	kind := strings.TrimPrefix(action, "RETURN_")
	if kind != action && reviewKind(kind) {
		return kind
	}
	if action == "REASSIGN_NAME" || action == "REASSIGN_CARD" {
		return strings.TrimPrefix(action, "REASSIGN_")
	}
	return ""
}

// reviewPage 按本单独立处置授权读取本次完整候选，不返回可手选号。
func (x *workSession) reviewPage(w Workflow, id int64, q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	g, err := x.locateReview(id, q.Action, 0)
	if err != nil {
		return nil, err
	}
	if !g.matches(q.RevisionNo, q.ExpectedVersion, q.Generation) {
		return nil, ErrConflict
	}
	p, err := g.plan(w)
	if err != nil {
		return nil, err
	}
	// 核权后才分页。
	out, err := g.candidateSlice(q, p.items())
	if err != nil {
		return nil, err
	}
	out.Actions = p.actions()
	return out, nil
}

// locateReview 不依赖审批表单类型，仍只认当前企业、账套、修订及回避链。
func (x *workSession) locateReview(id int64, kind string, prior int64) (*reviewSet, error) {
	if x.blockedMenu() == nil {
		return nil, ErrForbidden
	}
	owners, err := x.caseOwners(map[int64]*ent.HcmCase{id: {ID: id}})
	if err != nil {
		return nil, err
	}
	if owners[id] == nil {
		return nil, roles.ErrNotFound
	}
	// 原册与动态名单共用本次业务日。
	s, err := x.reviewStaff(owners[id].docket, kind)
	if err != nil {
		return nil, err
	}
	return x.authorizedReview(s, owners, kind, prior)
}

// authorizedReview 原单经办人不能通过直接输入已知编号探测资格。
func (x *workSession) authorizedReview(s *oldStaffSession, owners map[int64]*caseOwners, kind string, prior int64) (*reviewSet, error) {
	groups, err := x.reviewSets(s, owners, prior)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if g.kind == kind && g.authorized() {
			return g, nil
		}
	}
	return nil, ErrForbidden
}

// reviewStaff 只有原号核对才需额外加载原店资料权限。
func (x *workSession) reviewStaff(doc *ent.HcmPerDocket, kind string) (*oldStaffSession, error) {
	s := &oldStaffSession{OldStaffAccess: OldStaffAccess{SelfAccess: SelfAccess{User: x.subject}}, ctx: x.ctx, tx: x.Tx, team: x.team, me: x.me, now: x.Now}
	if err := s.loadContext(); err != nil {
		return nil, err
	}
	if kind == "OLD_STAFF" {
		return s, s.loadFields([]string{doc.CompanyKey})
	}
	return s, nil
}

// matches 浏览与执行使用相同定位，不能借上一代处置下一代。
func (g *reviewSet) matches(no, version string, generation int32) bool {
	return no == fmt.Sprint(g.row.RevisionNo) && version == fmt.Sprint(g.owners.docket.Version) && generation == g.rows[0].Generation
}

// plan 动态资格补足后立即可核，只有冻结待办需显式重派。
func (g *reviewSet) plan(w Workflow) (*reviewPlan, error) {
	p := &reviewPlan{reviewSet: g}
	switch g.kind {
	case "NAME":
		return p, p.namePlan()
	case "CARD":
		return p, p.cardPlan(w)
	default:
		p.ids = g.dynamic()
	}
	return p, nil
}

// namePlan 原池仍有效时拒绝再次派发，最新同名组按整组覆盖重算。
func (p *reviewPlan) namePlan() error {
	tickets, err := p.workSession.nameTickets(p.record.ID)
	if err != nil {
		return err
	}
	if len(tickets) != 1 || tickets[0].row.ID != p.row.ID {
		return ErrConflict
	}
	return p.prepareName(tickets[0])
}

// prepareName 只有本代未决或待重派的组才允许重算。
func (p *reviewPlan) prepareName(t *approvalTicket) error {
	d := t.owners.docket
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	rows, err := in.active(d)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(rows, needsNameProof) {
		return ErrConflict
	}
	// 与原经办重派共用最新资料和核对来源。
	st, err := in.rebuild(d, rows)
	if err != nil {
		return err
	}
	p.apply = func(cmd int64) error {
		in.cmd = cmd
		return in.applyRefresh(d, st)
	}
	return p.nameChoices(d, st)
}

// nameChoices 本次仍能接单的原来源应继续核对。
func (p *reviewPlan) nameChoices(d *ent.HcmPerDocket, st nameRefreshState) error {
	if data.NameOutcome(st.set.Rows) != "CANDIDATES" {
		return ErrConflict
	}
	src, err := DispatchNameReviewers(p.ctx, p.Tx, data.NameDispatch{Docket: d, Set: st.set, At: p.Now})
	if err != nil {
		return err
	}
	// 候选变化后必须整组重建。
	for _, pool := range p.pools {
		if !st.changed && liveNamePool(pool, src) {
			return ErrConflict
		}
	}
	for _, s := range src {
		p.ids = append(p.ids, s.Actor.MemberID)
	}
	p.basis = orgDigest(st.set.Digest(), src)
	return nil
}

// cardPlan 重查在职范围、原卡及本人和原经办，原件变动不提供重派。
func (p *reviewPlan) cardPlan(w Workflow) error {
	d := p.owners.docket
	if w.ReviewCard == nil || d.Kind != "CARD" || d.PersonID == nil || len(p.rows) != 1 {
		return ErrConflict
	}
	plan, err := w.ReviewCard(&ProfileSession{x: p.workSession}, *d.PersonID, p.rows[0])
	if err != nil {
		return err
	}
	for _, s := range plan.Sources {
		p.ids = append(p.ids, uint32(s.Member))
	}
	p.apply = func(int64) error { return plan.Apply() }
	p.basis = orgDigest(plan.Sources)
	return nil
}

// actions 没人时才允许例外退回，动态队列补权后由合格人直接接单。
func (p *reviewPlan) actions() []string {
	if len(p.ids) == 0 && p.resolvePermit("exception_return") {
		return []string{"RETURN_" + p.kind}
	}
	if len(p.ids) > 0 && p.apply != nil && p.resolvePermit("recover") {
		return []string{"REASSIGN_" + p.kind}
	}
	return nil
}

// items 按根身份去重，只交付本单相关门店的显示名称。
func (p *reviewPlan) items() []*api.ReassignmentCandidate {
	var out []*api.ReassignmentCandidate
	seen := map[string]bool{}
	slices.Sort(p.ids)
	for _, id := range p.ids {
		m := p.team.Members[id]
		if m == nil || seen[fieldPerson(m.Person, p.aliases)] {
			continue
		}
		seen[fieldPerson(m.Person, p.aliases)] = true
		item := &api.ReassignmentCandidate{Name: m.Name, CanApprove: true}
		// 范围不从整个授权对象全集展开。
		for _, r := range m.Rows {
			if r.Kind == "STORE" && r.Key == p.body.Store && r.ObjectName != "" && !slices.Contains(item.Scopes, r.ObjectName) {
				item.Scopes = append(item.Scopes, r.ObjectName)
			}
		}
		out = append(out, item)
	}
	return out
}
