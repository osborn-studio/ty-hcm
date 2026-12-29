// 接手复用人事审批入口及命令域，不能通过换经办重开审批。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// takeover 先验协议再查本账原单，接手人也要在账号阶段锁定。
func (w Workflow) takeover(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if q.TakeoverMemberId == 0 || q.ExecutionVersion != "" || !orgText(q.Reason) || !actionProof(q, write) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	// 原单及相关改期由已有企业锁一次收齐。
	scope := &data.PERApprovalScope{Case: id, Takeover: q.TakeoverMemberId}
	err := w.runPERScope(ctx, scope, write, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return roles.ErrNotFound
		}
		out, err = rows[0].takeoverCommand(q, write)
		return err
	})
	return out, err
}

// actionProof 预览不得预置签署，写入必须同时具备请求号和签署。
func actionProof(q *api.PersonnelApprovalAction, write bool) bool {
	if write {
		return validKey(q.RequestId) && len(q.Proof) == 64
	}
	return q.RequestId == "" && q.Proof == ""
}

// docket 仅允许当前账套、公司与修订一致的登记原单。
func (t *approvalTicket) docket() (*ent.HcmPerDocket, error) {
	r := t.row
	row, err := t.Tx.HcmPerDocket.Query().Where(d.TenantID(r.TenantID), d.BookID(r.BookID), d.CaseID(r.CaseID)).Only(t.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 不能从组织或公司的另一份审批借用办理资格。
	if row.RevisionID != r.ID || row.CompanyKey != t.record.CompanyKey || fmt.Sprint(row.OrgID) != t.body.Store {
		return nil, ErrConflict
	}
	if _, err := t.docketCompanies(row); err != nil {
		return nil, err
	}
	return row, nil
}

// takeoverCommand 锁内先验处置权，重试不允许改用其他身份或其他目标。
func (t *approvalTicket) takeoverCommand(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	row, err := t.docket()
	if err != nil {
		return nil, err
	}
	if row == nil || row.CaseID != row.RootCaseID {
		return nil, roles.ErrNotFound
	}
	// 处置权与接手后的办理权不相互推定。
	if !t.permit(t.me, "takeover", "takeover", t.Value.State) {
		return nil, ErrForbidden
	}
	return t.acceptTakeover(q, row, write)
}

// acceptTakeover 命令重试重新验权，已办单不再次换代。
func (t *approvalTicket) acceptTakeover(q *api.PersonnelApprovalAction, row *ent.HcmPerDocket, write bool) (*api.PersonnelApprovalReceipt, error) {
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	if write {
		old, err := t.prior(req)
		if err != nil {
			return nil, err
		}
		if old != nil {
			return t.receipt(), nil
		}
	}
	return t.transferOwner(row, q, req)
}

// transferOwner 以预览所见的原单版、绑定、代次和目标为条件。
func (t *approvalTicket) transferOwner(row *ent.HcmPerDocket, q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if q.RevisionNo != fmt.Sprint(t.Value.Number) || q.ExpectedVersion != fmt.Sprint(t.Value.Version) || q.Generation != t.Value.Generation {
		return nil, ErrConflict
	}
	candidate := t.team.Members[q.TakeoverMemberId]
	if !t.permit(candidate, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	// 确定接手目标后再核对两侧当前资料版与全部必需字段。
	fields, err := t.handoverFields(row, candidate)
	if err != nil {
		return nil, err
	}
	op := &perstore.Takeover{Docket: row, Revision: t.row, Officer: workActor(t.me), Next: workActor(candidate), At: t.Now, Aliases: t.aliases}
	op.NameCopies = t.nameCopyHook(row)
	if err := t.takeoverHistory(op); err != nil {
		return nil, err
	}
	// 预览不输出原经办人和候选的个人资料。
	op.Basis = orgDigest(t.Guard, row.ID, row.Version, row.OwnerBindingID, row.OwnerEpoch, row.FillEpoch, row.MatchEpoch, row.Stage, row.BasisDigest, t.row.ID, t.Value.Version, op.Officer, op.Next, q.Reason, op.Names, op.Parties, op.Reviewers, fields, op.Stores, op.NameDigest)
	return t.checkTransfer(q, op, req)
}

// checkTransfer 签署验证与真实变更分开，预览不写入。
func (t *approvalTicket) checkTransfer(q *api.PersonnelApprovalAction, op *perstore.Takeover, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if err := t.prepareTakeover(op); err != nil {
		return nil, err
	}
	// 所有入职接手都要签署当前候选依据。
	if op.NameBasis != "" {
		op.Basis = orgDigest(op.Basis, op.NameBasis)
	}
	// 预览后事由发生变化必须重新核对。
	op.Basis = orgDigest(op.Basis, op.Cause)
	if q.Proof != "" && q.Proof != op.Basis {
		return nil, ErrConflict
	}
	if err := op.Prepare(); err != nil {
		return nil, err
	}
	if q.Proof == "" {
		out := t.receipt()
		out.Proof = op.Basis
		return out, nil
	}
	return t.commitTakeover(op, req, q.Reason)
}

// prepareTakeover 以历史绑定取原自然人，以现时授权判断能否继续办理。
func (t *approvalTicket) prepareTakeover(op *perstore.Takeover) error {
	d := op.Docket
	b, err := t.Tx.HcmPersonBinding.Get(t.ctx, d.OwnerBindingID)
	if err != nil {
		return err
	}
	op.Owner = flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: b.ID, PersonKey: b.PersonKey}
	op.Cause, err = t.handlerCause(op.Owner, b)
	if err != nil {
		return err
	}
	owner := t.team.Members[op.Owner.MemberID]
	// 跨店冲突只适用于原人身份已核实且仍有本店资格的场景。
	if op.Cause == "" && owner != nil && !t.coversCandidates(owner, op.Stores) {
		op.Cause, op.CrossScope = "CROSS_SCOPE", true
	}
	return nil
}

// commitTakeover 先建受理，再写条件更新、参与链和唯一事件。
func (t *approvalTicket) commitTakeover(op *perstore.Takeover, req flow.Request, reason string) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	op.ReasonID, err = perstore.RecordReason(t.ctx, t.Tx, cmd, reason)
	if err != nil {
		return nil, err
	}
	if err = op.Save(t.ctx, t.Tx, cmd); err != nil {
		return nil, err
	}
	// 原件和原因正文均不复制到事件。
	d := op.Docket
	audit := map[string]any{"owner": d.OwnerBindingID, "next": op.Next.BindingID, "stage": d.Stage, "creator": t.row.OwnerBindingID, "epoch": d.OwnerEpoch + 1}
	_, err = t.log(cmd, caseRef(d.CaseID), workLog{Revision: t.Value.Number, Before: d.Version, After: d.Version + 1, Reason: op.Cause, ReasonDigest: op.Basis, Receipt: audit})
	return t.receipt(), err
}

// takeoverHistory 在同一企业锁下重读所有实际参与者和候选核对来源。
func (t *approvalTicket) takeoverHistory(op *perstore.Takeover) error {
	if err := t.transferHistory(op); err != nil {
		return err
	}
	if t.row.FormKey == "entry" {
		return t.reviewLatestNames(op)
	}
	return t.readNameCandidates(op)
}

// transferHistory 查询与执行共享同一组参与和放行依据。
func (t *approvalTicket) transferHistory(op *perstore.Takeover) error {
	var err error
	op.Parties, err = perstore.LoadParties(t.ctx, t.Tx, op.Docket)
	if err != nil {
		return err
	}
	if err = op.ReadRelease(t.ctx, t.Tx); err != nil {
		return err
	}
	if err = op.ReadNames(t.ctx, t.Tx); err != nil {
		return err
	}
	return nil
}

// reviewLatestNames 以新组涉及的全部门店核验接手权限，再选独立核对人。
func (t *approvalTicket) reviewLatestNames(op *perstore.Takeover) error {
	rows, err := t.nameScope(op, op.Next)
	if err != nil {
		return err
	}
	// 核准唯一匹配和确实无人都不派同名任务。
	if len(rows) == 0 {
		return nil
	}
	t.nameReviewers(op, rows)
	// 首次派发也按同一候选全集留摘要，供核对页组比对和交结论。
	return t.nameStore().TakeoverNameSet(t.ctx, t.Tx, op, rows)
}

// nameScope 接手、送审、审批及确认生效均按经办人当前绑定核实本单和全部冲突门店。
func (t *approvalTicket) nameScope(op *perstore.Takeover, handler flow.Actor) ([]*ent.HcmPerPerson, error) {
	m := t.team.Members[handler.MemberID]
	if m == nil || workActor(m) != handler || !t.permit(m, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	rows, err := t.scopedNames(op)
	if err != nil {
		return nil, err
	}
	// 任务为空并不代表没有门店范围，尤其是核准原人唯一命中。
	if !t.coversCandidates(m, op.Stores) {
		return nil, ErrForbidden
	}
	return rows, nil
}

// scopedNames 正式单只在未开始填写或本事务刚复核了无待核组时无需再次查源。
func (t *approvalTicket) scopedNames(op *perstore.Takeover) ([]*ent.HcmPerPerson, error) {
	if t.body.Issued != nil && len(op.Names) == 0 {
		// ConfirmNames 已按最新密封资料装入全部相关门店，唯一命中仍须核权。
		if op.NameBasis != "" || t.unfilledIssue(op.Docket) {
			return nil, nil
		}
	}
	return t.latestNames(op)
}

// unfilledIssue 首次发单仅有核准安排，尚无本人资料、历史档案或查重结论。
func (t *approvalTicket) unfilledIssue(d *ent.HcmPerDocket) bool {
	if d.Stage != "FILL" || d.PersonID != nil || d.MatchEpoch != 1 || t.row.RevisionNo != 1 {
		return false
	}
	// 不把解析失败或已密封部分字段的办理稿视为空稿。
	var f data.FormContent
	return json.Unmarshal(d.Form, &f) == nil && f.Offer == t.body.Issued.Offer && f.Revision == 0 && len(f.Fields) == 0 && f.Truth == 0
}

// latestNames 自填来源按本单密封资料重建，其他来源仍读核准目录。
func (t *approvalTicket) latestNames(op *perstore.Takeover) ([]*ent.HcmPerPerson, error) {
	op.InProgress = CandidateDockets(t.ctx, t.Tx, t.row.TenantID)
	m, ok, err := t.entryMatch(op)
	if err != nil {
		return nil, err
	}
	// 有密封姓名证件的自填来源不套外部核准目录。
	if ok {
		return t.rebuildDirectNames(op, m)
	}
	return t.approvedNames(op)
}

// rebuildDirectNames 按本单已核姓名证件重建整组候选。
func (t *approvalTicket) rebuildDirectNames(op *perstore.Takeover, m data.EntryNameMatch) ([]*ent.HcmPerPerson, error) {
	h := perstore.FirstMatch{Outcome: m.State, People: m.People, Source: op.Docket.BasisDigest, Version: t.row.Version}
	return m.People, op.RebuildDirectNames(t.ctx, t.Tx, h)
}

// approvedNames 按当前业务日、门店和执行回执确认在办登记。
func (t *approvalTicket) approvedNames(op *perstore.Takeover) ([]*ent.HcmPerPerson, error) {
	version, err := per.RecordID(t.body.Version)
	if err != nil {
		return nil, ErrConflict
	}
	// 业务日按门店时区解释后再定位核准目录。
	date, err := orgclock.Day(t.Now, t.team.Book.TimeZone)
	if err != nil {
		return nil, err
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, err
	}
	q := perstore.Lookup{Tenant: t.row.TenantID, Book: t.row.BookID, Day: day, Store: t.body.Store, Key: t.body.Key, Version: version}
	return op.RebuildNames(t.ctx, t.Tx, q, t.body.Digest)
}

// readNameCandidates 批量取得整个候选组，缺失或重复均不允许转办。
func (t *approvalTicket) readNameCandidates(op *perstore.Takeover) error {
	if len(op.Names) == 0 {
		return nil
	}
	var ids []int64
	for _, v := range op.Names {
		ids = append(ids, *v.CandidateID)
	}
	rows, err := t.Tx.HcmPerPerson.Query().Where(p.TenantID(t.row.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(t.ctx)
	if err != nil {
		return err
	}
	// 候选编号与原组必须一一对应，不能用部分可见人员缩小回避范围。
	if len(rows) != len(ids) {
		return ErrConflict
	}
	if err = t.candidateStores(op, rows); err != nil {
		return err
	}
	t.nameReviewers(op, rows)
	return t.nameStore().TakeoverNameSet(t.ctx, t.Tx, op, rows)
}

// nameCopyHook 正式接管时在命令事务内为新代复制候选原件，未接资料仓储时不写。
func (t *approvalTicket) nameCopyHook(d *ent.HcmPerDocket) func(context.Context, *ent.Tx, *ent.HcmCommand, []*ent.HcmPerReview) error {
	store := t.nameStore()
	if store.Keys == nil {
		return nil
	}
	return func(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, rows []*ent.HcmPerReview) error {
		return store.CopyNameOriginals(ctx, tx, data.NameCopyInput{Cmd: cmd, Docket: d, Rows: rows})
	}
}

// nameStore 只借用本次审批的企业资料库，不接收外部标记或姓名。
func (t *approvalTicket) nameStore() data.SecretRepo {
	if a, ok := t.approvalViews.(interface{ NameSourceStore() data.SecretRepo }); ok {
		return a.NameSourceStore()
	}
	switch a := t.approvalViews.(type) {
	case OriginalAccess:
		return a.Store
	case *OriginalAccess:
		if a != nil {
			return a.Store
		}
	}
	return data.SecretRepo{}
}

// nameReviewers 逐人复算同一授权，避开本人、候选和整条经办链。
func (t *approvalTicket) nameReviewers(op *perstore.Takeover, rows []*ent.HcmPerPerson) {
	denied := []string{op.Docket.SubjectKey, op.Next.PersonKey}
	for _, v := range rows {
		denied = append(denied, v.PersonKey)
	}
	denied = append(denied, op.Parties.Handlers...)
	blocked := map[string]bool{}
	for _, key := range denied {
		blocked[t.partyRoot(key)] = true
	}
	// 先排除关联自然人，再独立核实其是否覆盖整组候选。
	for _, member := range t.team.Members {
		if blocked[t.partyRoot(member.Person)] {
			continue
		}
		op.Reviewers = append(op.Reviewers, t.scopedNameSources(member, op.Stores)...)
	}
	// 映射迭代顺序不得影响预览签署。
	slices.SortFunc(op.Reviewers, func(a, b perstore.NameSource) int { return strings.Compare(a.Digest, b.Digest) })
}

// partyRoot 比对当前核准的合并别名，不改变历史记录。
func (t *approvalTicket) partyRoot(key string) string {
	if root := t.aliases[key]; root != "" {
		return root
	}
	return key
}

// nameSources 检查核对动作、步骤、期间和三项必看资料。
func (t *approvalTicket) nameSources(m *scopeproof.Colleague) []perstore.NameSource {
	req := t.approvalRequest(m, "checkName", "name", "VERIFY")
	req.Flow = "review"
	req.Fields = map[string]string{"name": "read", "identity.number": "read", "identity.photo": "original"}
	items := personnelItems(t.team.Catalog)
	var out []perstore.NameSource
	for _, row := range m.Rows {
		it := items[row.ItemID]
		if it.Action != req.Action || row.ObjectID != t.body.Object || row.Kind != "STORE" || row.Key != t.body.Store || row.Group != "" {
			continue
		}
		// 在同一来源内核全本步查阅字段，不能把缺项借给其他授权补足。
		profile, err := scopecatalog.NormalizeProfile(it.Profile)
		if err != nil || profile.Node != req.Node || !approvalAllowed(req, profile, row) {
			continue
		}
		source := fmt.Sprintf("direct:%d:grant:%d", row.DirectID, row.GrantID)
		out = append(out, perstore.NameSource{Actor: workActor(m), Source: source, Digest: orgDigest(workActor(m), row, profile)})
	}
	return out
}
