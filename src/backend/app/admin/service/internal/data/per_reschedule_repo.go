// 入职改期只看原单已批修订和其关联改期，先查改期执行再查原单执行，不按页面状态推断。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// 改期在原单上的办理进度。审批在途、待落实、受阻和已落实分开，待岗时可再次申请。
const (
	DateApproving = "DATE_APPROVING" // 关联改期在审批
	DatePending   = "DATE_PENDING"   // 已批准，新日尚未落实或结果未知
	DateBlocked   = "DATE_BLOCKED"   // 新日落实受阻
	DateApproved  = "DATE_APPROVED"  // 新日已落实，按新代办理
)

// RescheduleScope 一次改期的企业账套与原单号，仓储方法共用避免参数散落。
// 入口层按已选账套和原单构造，判定层不另建第二套标识。
type RescheduleScope struct {
	Tenant int64 // 企业标识
	Book   int64 // 账套标识
	Case   int64 // 原入职单号
}

// rescheduleScope 保留包内旧名，仓储与用例继续按同一类型办理。
type rescheduleScope = RescheduleScope

// valid 三个标识缺一不可，拒绝把别的账套或别的单号带进改期。
func (s RescheduleScope) valid() bool {
	return s.Tenant > 0 && s.Book > 0 && s.Case > 0
}

// DateStageChange 日期进度从哪一阶段前进到哪一阶段，由调用方按已读结果给出。
type DateStageChange struct {
	From string // 页面读到的当前阶段
	To   string // 本次要写入的阶段
}

// dateStageChange 保留仓储包内旧名。
type dateStageChange = DateStageChange

// RescheduleQuery 按请求号回读时的操作人和请求号。
type RescheduleQuery struct {
	Actor   string // 提交改期的经办
	Request string // 请求号
}

// rescheduleQuery 保留仓储包内旧名。
type rescheduleQuery = RescheduleQuery

// RescheduleRoot 一次锁内装载的原单、已批修订、原执行和关联改期。
// 改期与原入职是两条修订和两条执行，任何一侧缺失都不能进入改期判定。
type RescheduleRoot struct {
	Doc       *ent.HcmPerDocket      // 原入职单当前办理
	Rev       *ent.HcmRevision       // 原批准修订
	Exec      *ent.HcmExecution      // 原入职执行
	Instr     *ent.HcmPerInstruction // 原执行当前未封指令代
	Child     *ent.HcmPerDocket      // 同根未结束的关联改期，可为空
	ChildRev  *ent.HcmRevision       // 关联改期当前修订，可为空
	AmendExec *ent.HcmExecution      // 已批准改期执行，可为空
}

// DateState 关联改期进度只按入库结果归并，未知组合返回空串。
func (x RescheduleRoot) DateState() string {
	// 没有子单就是尚未申请改期。
	if x.Child == nil || x.ChildRev == nil {
		return "NONE"
	}
	// 修订状态先归并审批侧进度，其余交给执行状态。
	switch x.ChildRev.ApprovalState {
	case "DRAFT":
		return "DRAFT"
	case "PENDING", "BLOCKED":
		return "APPROVING"
	// 退回、撤回和作废都已有结论，不再算在办。
	case "RETURNED":
		return "RETURNED"
	case "WITHDRAWN":
		return "WITHDRAWN"
	case "VOID":
		return "VOID"
	case "APPROVED":
		return x.approvedState()
	}
	return ""
}

// approvedState 已批改期按自身执行状态区分在办、落实和结束，缺少执行不能算已批。
func (x RescheduleRoot) approvedState() string {
	a := x.AmendExec
	// 已批却没有执行说明落实记录缺失，不能当作可办理。
	if a == nil {
		return ""
	}
	// 执行未完成前只算已批未落实，开工后按执行自身状态回报。
	switch a.State {
	case "READY":
		return "APPROVED"
	case "CHECKING":
		return "CHECKING"
	case "BLOCKED":
		return "BLOCKED"
	case "APPLIED":
		return "APPLIED"
	case "TERMINATED":
		return "TERMINATED"
	}
	return ""
}

// LoadReschedule 预览、提交和回读共用同一装载顺序，所有原单行按主键升序取锁。
func LoadReschedule(ctx context.Context, tx *ent.Tx, s rescheduleScope) (*RescheduleRoot, error) {
	if tx == nil || !s.valid() {
		return nil, flow.ErrInvalid
	}
	// 先按同根取锁，再判定原单和关联改期。
	docs, err := lockRootDockets(ctx, tx, s)
	if err != nil {
		return nil, err
	}
	doc := rootDocket(docs, s.Case)
	rev, err := lockRevision(ctx, tx, s, doc)
	if err != nil {
		return nil, err
	}
	// 关联改期只认未结束的一笔，结束后才允许再申请。
	child, childRev, err := openDateChild(ctx, tx, s, docs)
	if err != nil {
		return nil, err
	}
	return assembleRoot(ctx, tx, s, &RescheduleRoot{Doc: doc, Rev: rev, Child: child, ChildRev: childRev})
}

// assembleRoot 补齐两条执行和原执行指令代，改期执行先于原单执行读取。
func assembleRoot(ctx context.Context, tx *ent.Tx, s rescheduleScope, root *RescheduleRoot) (*RescheduleRoot, error) {
	amend, err := loadAmendExecution(ctx, tx, s, root.ChildRev)
	if err != nil {
		return nil, err
	}
	exec, err := lockEntryExecution(ctx, tx, s, root.Rev)
	if err != nil {
		return nil, err
	}
	instr, err := openInstruction(ctx, tx, s, exec)
	if err != nil {
		return nil, err
	}
	root.AmendExec, root.Exec, root.Instr = amend, exec, instr
	return root, nil
}

// lockRootDockets 同根原单和全部关联单按主键升序一次取锁，避免改期与入职互相等待。
func lockRootDockets(ctx context.Context, tx *ent.Tx, s rescheduleScope) ([]*ent.HcmPerDocket, error) {
	root, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CaseID(s.Case)).Select(d.FieldRootCaseID).Only(ctx)
	if err != nil {
		return nil, conflictError(err)
	}
	// 子单可能与原单不同单号，但同根即受同一顺序的锁保护。
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.RootCaseID(root.RootCaseID)).
		Order(ent.Asc(d.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, flow.ErrConflict
	}
	return rows, nil
}

// rootDocket 原单必须是本单根、未建立工作关系的入职办理。
func rootDocket(rows []*ent.HcmPerDocket, caseID int64) *ent.HcmPerDocket {
	for _, row := range rows {
		if row.CaseID == caseID && row.RootCaseID == caseID && row.Kind == "ENTRY" && row.EmploymentID == nil && row.RevisionID > 0 {
			return row
		}
	}
	return nil
}

// lockRevision 改期依据只能是原单已批修订，草稿和退回稿不能借改期跳过审批。
func lockRevision(ctx context.Context, tx *ent.Tx, s rescheduleScope, doc *ent.HcmPerDocket) (*ent.HcmRevision, error) {
	if doc == nil {
		return nil, flow.ErrConflict
	}
	row, err := lockRevisionOf(ctx, tx, s, doc)
	if err != nil {
		return nil, err
	}
	if row.ApprovalState != "APPROVED" {
		return nil, flow.ErrConflict
	}
	return row, nil
}

// lockRevisionOf 修订必须属于同一账套和同一单号，防止跨单改期。
func lockRevisionOf(ctx context.Context, tx *ent.Tx, s rescheduleScope, doc *ent.HcmPerDocket) (*ent.HcmRevision, error) {
	row, err := tx.HcmRevision.Query().Where(r.TenantID(s.Tenant), r.BookID(s.Book), r.ID(doc.RevisionID), r.CaseID(doc.CaseID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, conflictError(err)
	}
	return row, nil
}

// openDateChild 同根只允许一笔未结束的改期，已结束的子单保留历史但不再拦截。
func openDateChild(ctx context.Context, tx *ent.Tx, s rescheduleScope, docs []*ent.HcmPerDocket) (*ent.HcmPerDocket, *ent.HcmRevision, error) {
	var child *ent.HcmPerDocket
	var childRev *ent.HcmRevision
	for _, row := range docs {
		// 只处理同根子单，原单和其他业务单跳过。
		if row.CaseID == s.Case || row.Kind != "ENTRY_DATE" {
			continue
		}
		rev, done, err := openChild41(ctx, tx, s, row)
		if err != nil {
			return nil, nil, err
		}
		// 已结束的子单不影响下一笔改期。
		if done {
			continue
		}
		// 两笔同时未结束无法判定本次改期归属，交调用方重读。
		if child != nil {
			return nil, nil, flow.ErrConflict
		}
		child, childRev = row, rev
	}
	return child, childRev, nil
}

// openChild41 读一笔子单的修订和执行，返回修订和是否已结束。
func openChild41(ctx context.Context, tx *ent.Tx, s rescheduleScope, row *ent.HcmPerDocket) (*ent.HcmRevision, bool, error) {
	rev, err := lockRevisionOf(ctx, tx, s, row)
	if err != nil {
		return nil, false, err
	}
	exec, err := loadAmendExecution(ctx, tx, s, rev)
	if err != nil {
		return nil, false, err
	}
	return rev, dateChildClosed(rev, exec), nil
}

// dateChildClosed 退回、撤回和作废无执行即结束；已批须有成功回执或独立终止证据。
func dateChildClosed(rev *ent.HcmRevision, exec *ent.HcmExecution) bool {
	switch rev.ApprovalState {
	case "RETURNED", "WITHDRAWN", "VOID":
		return true
	case "APPROVED":
		if exec == nil {
			return false
		}
		// 落实以成功回执加结果引用为准，终止以独立证据且无回执为准。
		applied := exec.State == "APPLIED" && textOf(exec.ReceiptKey) != "" && textOf(exec.ResultRef) != ""
		stopped := exec.State == "TERMINATED" && textOf(exec.EvidenceRef) != "" && textOf(exec.ReceiptKey) == "" && textOf(exec.ResultRef) == ""
		return applied || stopped
	default:
		return false
	}
}

// loadAmendExecution 改期执行按修订唯一读取，未批准时没有执行。
func loadAmendExecution(ctx context.Context, tx *ent.Tx, s rescheduleScope, childRev *ent.HcmRevision) (*ent.HcmExecution, error) {
	if childRev == nil {
		return nil, nil
	}
	row, err := tx.HcmExecution.Query().Where(e.TenantID(s.Tenant), e.BookID(s.Book), e.RevisionID(childRev.ID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, conflictError(err)
	}
	return row, nil
}

// lockEntryExecution 原执行须仍可受理改期，已生效和已终止的不再切换。
func lockEntryExecution(ctx context.Context, tx *ent.Tx, s rescheduleScope, rev *ent.HcmRevision) (*ent.HcmExecution, error) {
	row, err := tx.HcmExecution.Query().Where(e.TenantID(s.Tenant), e.BookID(s.Book), e.RevisionID(rev.ID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, conflictError(err)
	}
	if row.State != "READY" && row.State != "BLOCKED" {
		return nil, flow.ErrConflict
	}
	return row, nil
}

// openInstruction 原执行必须有且仅有一条未封指令代，历史代不参与新改期。
func openInstruction(ctx context.Context, tx *ent.Tx, s rescheduleScope, exec *ent.HcmExecution) (*ent.HcmPerInstruction, error) {
	row, err := tx.HcmPerInstruction.Query().Where(i.TenantID(s.Tenant), i.BookID(s.Book), i.ExecutionID(exec.ID), i.SealedAtIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, conflictError(err)
	}
	if row.Generation < 1 || row.EffectiveDay.IsZero() {
		return nil, flow.ErrConflict
	}
	return row, nil
}

// SetDateStage 原单日期进度按当前阶段条件更新，旧页不能覆盖已前进的办理。
func SetDateStage(ctx context.Context, tx *ent.Tx, s rescheduleScope, c DateStageChange) (*ent.HcmPerDocket, error) {
	if tx == nil || !s.valid() || !dateStage(c.From) || !dateStage(c.To) || c.From == c.To {
		return nil, flow.ErrInvalid
	}
	return advanceDateStage(ctx, tx, s, c)
}

// advanceDateStage 条件更新失败即旧页或已被其他请求改写，由调用方重读。
func advanceDateStage(ctx context.Context, tx *ent.Tx, s rescheduleScope, c dateStageChange) (*ent.HcmPerDocket, error) {
	n, err := tx.HcmPerDocket.Update().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CaseID(s.Case), d.Stage(c.From)).
		SetStage(c.To).AddVersion(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, flow.ErrConflict
	}
	return tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.BookID(s.Book), d.CaseID(s.Case)).Only(ctx)
}

// dateStage 只接受待岗和改期自身进度，其他环节不得借改期改写。
func dateStage(stage string) bool {
	switch stage {
	case "ARRIVAL", "ARRIVAL_PLAN", DateApproving, DatePending, DateBlocked, DateApproved,
		"DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return true
	}
	return false
}

// ReadRescheduleCommand 回读同一请求号的改期受理，未知请求不得返回别的关联单。
func ReadRescheduleCommand(ctx context.Context, db *ent.Client, s rescheduleScope, q RescheduleQuery) (*ent.HcmCommand, error) {
	if db == nil || !s.valid() || q.Actor == "" || q.Request == "" {
		return nil, flow.ErrInvalid
	}
	row, err := db.HcmCommand.Query().Where(m.TenantID(s.Tenant), m.BookID(s.Book), m.ActorKey(q.Actor), m.RequestKey(q.Request)).Only(ctx)
	if err != nil {
		return nil, conflictError(err)
	}
	return row, nil
}

// textOf 只在比较是否为空时使用，不构造新的业务值。
func textOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// conflictError 把缺失和重复都归入需要重读的冲突，不向调用方回传驱动原文。
func conflictError(err error) error {
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return flow.ErrConflict
	}
	return err
}
