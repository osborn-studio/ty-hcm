// 原单和修订按企业、账套批量装载，不把人事载荷交给组织表单。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"time"
	// 复用待办的代次、路由和受理决定。
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// approvalPayload 未提交的原始载荷也能按相同字段回读。
type approvalPayload struct {
	entryPayload                // 原草稿
	SourceSystem string         // 原始核准来源域
	Progress     *flow.Revision // 受理后冻结的身份与审批进度
	Approved     flow.Actor     // 最终决定人
}

// approvalTicket 公共工作台的原单和任务只作持久化容器。
type approvalTicket struct {
	recheckDue     bool                    // 清单已比对，本人经办的关联单要先补核再批。
	entryPlanDay   string                  // 原执行已落实的改期业务日，未改期时为空。
	nameRefresh    *nameRefreshState       // 当前锁内重查发现旧结论失效，仅可升代补核。
	nameRetry      bool                    // 当前入职单受阻，送审重试只补派核对。
	auto           *dateContinuation       // 仅本次实际改期成功时产生
	pairReason     string                  // 只在首次登记的受理事务内交给企业密封设施。
	pairReview     *api.RecordPairReview   // 本次经办或独立核对，不能随修订保存临时号码。
	pair           *recordCheck            // 当前事务内重建的归属清单。
	relation       *relationWork           // 仅供当前锁内送审、批准和执行使用
	continued      []*ent.HcmPerSeat       // 锁内重验后的同岗原实占，审批之前不切段
	exitSegments   []*ent.HcmPerSegment    // 同一工作的兼岗、支援及自然止日。
	showExitReason bool                    // 本次动作及企业、门店资料版都准读。
	exitDate       string                  // 仅锁内离职及已确认回执使用的实际生效日。
	exitReview     *exitReview             // 关联终审在本事务内重查的原离职。
	*ticket                                // 平台原单、修订、任务、指令
	body           approvalPayload         // 人事申请
	rulesPER       []*workRule             // 人事规则版本
	fixed          *workRule               // 当前应使用版本
	aliases        map[string]string       // 同企业已核准的人员合并
	day            time.Time               // 实际到岗业务日
	seat           perstore.SeatProof      // 受控预占依据
	proof          string                  // 服务器生成的预览摘要
	pool           *personnelTaskPool      // 有当版登记的多人任务及当前来源。
	docketBasis    *docketSnapshot         // 送审时锁内重读，预览和入库必须一致。
	substitution   *replacementCheck       // 本事务已复核的替代依据。
	owners         *caseOwners             // 同根历代经办及现时办理身份。
	receiving      *api.PersonnelDraftData // 接收确认的限定回执，原号回查也不能展示整份异动。
	endSite        *endStoreSite           // 提前结束由服务端按目标段反查的接收门店与目录对象。
	endErr         error                   // 提前结束目标段预检的系统错误，不得伪装成无权。
}

// approvalTickets 仅读当前修订，工作台和具体办理复用同一选账限定。
func (x *workSession) approvalTickets(id int64) ([]*approvalTicket, error) {
	a := x.Actor
	q := x.Tx.HcmCase.Query().Where(hcmcase.TenantID(int64(a.TenantID)), hcmcase.BookID(a.BookID), hcmcase.BusinessCode("PER"))
	if id > 0 {
		q.Where(hcmcase.ID(id))
	}
	cases, err := q.All(x.ctx)
	if err != nil || len(cases) == 0 {
		return nil, err
	}
	byID := map[int64]*ent.HcmCase{}
	ids := make([]int64, 0, len(cases))
	// 同一批条件下读取，避免逐单查库。
	for _, r := range cases {
		byID[r.ID] = r
		ids = append(ids, r.ID)
	}
	return x.approvalBatch(ids, byID, nil, id == 0)
}

// approvalRows 审批只允许明确的人事表单和版本。
func (x *workSession) approvalRows(ids []int64, byID map[int64]*ent.HcmCase) ([]*approvalTicket, error) {
	return x.approvalBatch(ids, byID, nil, false)
}

// approvalBatch 列表混有未发起稿时，两类修订共用本次按账套核实的经办链。
func (x *workSession) approvalBatch(ids []int64, byID map[int64]*ent.HcmCase, owners map[int64]*caseOwners, page bool) ([]*approvalTicket, error) {
	if x.me == nil {
		return nil, ErrForbidden
	}
	rows, err := x.approvalQuery(ids, byID, page).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 非门店入口未预取经办链时再按原单装配。
	if owners == nil {
		owners, err = x.caseOwners(byID)
		if err != nil {
			return nil, err
		}
	}
	if page {
		x.deskOwners = owners
	}
	return x.currentApprovals(rows, byID, owners)
}

// approvalQuery 单笔办理继续使用完整原件，列表只回传可用字段和当版记录。
func (x *workSession) approvalQuery(ids []int64, byID map[int64]*ent.HcmCase, page bool) *ent.HcmRevisionQuery {
	q := x.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(int64(x.Actor.TenantID)), hcmrevision.BookID(x.Actor.BookID),
		hcmrevision.FormKeyIn("entry", "term", "transfer", "secondment", "exit", "resolution", "history", "profile"), hcmrevision.FormVersion("1")).Order(ent.Desc(hcmrevision.FieldID))
	if !page {
		return q.Where(hcmrevision.CaseIDIn(ids...)).Modify(joinBlockedNumber).HcmRevisionQuery
	}
	return q.Where(pageVersions(ids, byID)).Select(pageApprovalColumns()...).Modify(joinBlockedNumber).HcmRevisionQuery
}

// currentApprovals 历史修订不参与当前指派。
func (x *workSession) currentApprovals(rows []*ent.HcmRevision, byID map[int64]*ent.HcmCase, owners map[int64]*caseOwners) ([]*approvalTicket, error) {
	var out []*approvalTicket
	for _, r := range rows {
		c := byID[r.CaseID]
		// 未发起的页面草稿不具备正式安排，不参与审批工作台装配。
		if r.RevisionNo != c.CurrentNo || pendingPageDraft(r, owners[c.ID]) {
			continue
		}
		// 单据必须与库内关联身份一致。
		t := &approvalTicket{ticket: &ticket{workSession: x, record: c, row: r}, owners: owners[c.ID]}
		if !t.decode() || r.FormKey != t.body.form() || ((r.FormKey == "transfer" || r.FormKey == "secondment") && t.body.Term.Target == nil && !endAssignment(t.body.Term.Axis)) {
			return nil, ErrConflict
		}
		out = append(out, t)
	}
	return out, x.approvalBasis(out)
}

// decode 持久化载荷中的状态、身份和修订须与行列一致。
func (t *approvalTicket) decode() bool {
	r := t.row
	if string(r.Payload) == "{}" && r.FormKey == "entry" {
		return t.issuedDraft()
	}
	if json.Unmarshal(r.Payload, &t.body) != nil || t.body.Data == nil || r.SubjectKey == nil || *r.SubjectKey != t.body.Store || t.body.Segment == "" {
		return false
	}
	owner := flow.Actor{MemberID: uint32(r.OwnerMemberID), BindingID: r.OwnerBindingID, PersonKey: t.body.Owner}
	// 草稿用现经办，冻结后仍用提交时记录，同一行的原创建绑定不动。
	if t.owners != nil && t.owners.docket.OwnerEpoch > 1 {
		owner = t.owners.forRevision(r)
		if owner.BindingID == 0 || t.owners.docket.RevisionID != r.ID || (r.ApprovalState == "DRAFT" && int64(owner.MemberID) != t.owners.docket.OwnerMember) {
			return false
		}
		if r.ApprovalState == "DRAFT" {
			t.body.Owner = owner.PersonKey
		}
	}
	return t.decodeProgress(owner)
}

// decodeProgress 检查冻结申请的提交者和本次修订是否一致。
func (t *approvalTicket) decodeProgress(owner flow.Actor) bool {
	r := t.row
	t.Value = flow.Revision{Number: r.RevisionNo, Version: r.Version, Owner: owner, State: r.ApprovalState}
	// 仅未送审草稿和作废草稿没有审批进度。
	if r.ApprovalState == "DRAFT" || r.ApprovalState == "VOID" {
		return t.body.Progress == nil && r.FlowRuleID == nil
	}
	if t.body.Progress == nil || r.FlowRuleID == nil || r.SubmitterBindingID == nil {
		return false
	}
	v := *t.body.Progress
	t.Value = v
	return v.Number == r.RevisionNo && v.Version == r.Version && v.State == r.ApprovalState && v.Owner == owner && v.Submitter == owner &&
		*r.SubmitterBindingID == owner.BindingID && v.Frozen.RuleID == *r.FlowRuleID && r.AcceptNo != nil
}

// approvalBasis 批量回查规则、委托、原任务及执行状态。
func (x *workSession) approvalBasis(all []*approvalTicket) error {
	if len(all) == 0 {
		return nil
	}
	rules, err := x.approvalRules()
	if err != nil {
		return err
	}
	// 回避信息与当前企业人员同时取得。
	aliases, err := x.approvalAliases()
	if err != nil {
		return err
	}
	if err = x.approvalDelegates(); err != nil {
		return err
	}
	return x.attachApprovals(all, rules, aliases)
}

// attachApprovals 不在循环中查任务或指令。
func (x *workSession) attachApprovals(all []*approvalTicket, rules []*workRule, aliases map[string]string) error {
	ids := make([]int64, 0, len(all))
	byID := map[int64]*ticket{}
	for _, t := range all {
		t.rulesPER, t.aliases = rules, aliases
		ids = append(ids, t.row.ID)
		byID[t.row.ID] = t.ticket
	}
	// 新旧任务先按真实修订和池化标志分离。
	if err := x.attach(ids, byID); err != nil {
		return err
	}
	if err := x.attachEntryDays(all); err != nil {
		return err
	}
	if err := x.attachExitStores(all); err != nil {
		return err
	}
	return x.attachPools(all)
}

// selectRule 新送审选择唯一生效窗口，旧单按不可更换的冻结行处理。
func (t *approvalTicket) selectRule() error {
	for _, r := range t.rulesPER {
		if r.rule.FormKey != t.row.FormKey || r.rule.CompanyKey != t.record.CompanyKey || r.rule.Scope[0] != t.body.Object {
			continue
		}
		if !t.ruleApplies(r) {
			continue
		}
		// 规则不能绕过门店实际稳定键。
		if t.fixed != nil || r.row.RuleKey != personnelRuleKey(t.row.FormKey, r.rule.CompanyKey, t.body.Store) {
			return ErrConflict
		}
		t.fixed = r
	}
	if t.fixed == nil || !t.matchesFrozen() {
		return ErrConflict
	}
	if t.pool != nil && t.row.FlowRuleID != nil {
		return t.preparePool()
	}
	return nil
}

// ruleApplies 冻结规则不因后续发布或窗口到期自动替换。
func (t *approvalTicket) ruleApplies(r *workRule) bool {
	if t.row.FlowRuleID != nil {
		return *t.row.FlowRuleID == r.row.ID
	}
	return !t.Now.Before(r.rule.Start) && t.Now.Before(r.rule.End) && (r.row.RevokedAt == nil || t.Now.Before(*r.row.RevokedAt))
}

// matchesFrozen 不仅检查规则行号，还核对受理时目标、来源、原人及表单。
func (t *approvalTicket) matchesFrozen() bool {
	if t.row.FlowRuleID == nil {
		return true
	}
	var snap struct {
		SourceSystem string       // 核准来源保持不变
		Rule         flow.Rule    // 发布窗口和节点
		Entry        entryPayload // 原稿
		Owner        flow.Actor   // 经办人
		Submitter    flow.Actor   // 原提交人
		Basis        flow.Basis   // 受理依据
	}
	// 仅使用提交事务保存的原始受理资料。
	if json.Unmarshal(t.row.Snapshot, &snap) != nil || !t.frozenNodes(len(snap.Rule.Nodes)) || !t.frozenWindow(snap.Rule.End) {
		return false
	}
	// 快照的时间由数据库和 JSON 分别读入，按统一序列化值复核。
	matchesActors := snap.Owner == t.Value.Owner && snap.Submitter == t.Value.Submitter
	return snap.SourceSystem != "" && snap.SourceSystem == t.body.SourceSystem && matchesActors && orgDigest(snap.Basis, snap.Rule, snap.Entry) == orgDigest(t.Value.Frozen, t.fixed.rule, t.body.entryPayload)
}

// frozenWindow 仅认可原开放版被签发的相邻后继收口，不允许借此改变已冻结节点或原有限窗口。
func (t *approvalTicket) frozenWindow(end time.Time) bool {
	r := *t.fixed
	if end.Equal(r.rule.End) {
		return true
	}
	if r.row.Version <= 1 || !end.Equal(time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)) || !r.rule.End.Before(end) {
		return false
	}
	// 同一规则、法人、表单和范围，且后继版本恰在已核准的收口日生效。
	for _, next := range t.rulesPER {
		if next.row.RuleKey == r.row.RuleKey && next.row.RevisionNo > r.row.RevisionNo && next.rule.Start.Equal(r.rule.End) &&
			next.rule.FormKey == r.rule.FormKey && next.rule.CompanyKey == r.rule.CompanyKey && next.rule.Scope[0] == r.rule.Scope[0] {
			r.rule.End = end
			t.fixed = &r
			return true
		}
	}
	return false
}

// useNodes 本单只替换独立规则副本，绝不改写其他单据共享的发布版本。
func (t *approvalTicket) useNodes(nodes []flow.Node) {
	r := *t.fixed
	r.rule.Nodes = nodes
	t.fixed = &r
}

// frozenNodes 仅按受理步数取原发布版本。旧版两步原样验摘要，重查不按现在的门店重选。
func (t *approvalTicket) frozenNodes(count int) bool {
	if count < 1 || count != int(t.Value.Frozen.Steps) {
		return false
	}
	if count == len(t.fixed.rule.Nodes) {
		return true
	}
	// 只有包含接收和终审的两步规则允许实际只走最后的终审。
	nodes, err := flow.PersonnelNodes(t.row.FormKey, t.fixed.rule.Nodes, false)
	if err != nil || count != len(nodes) {
		return false
	}
	t.useNodes(nodes)
	return true
}
