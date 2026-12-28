// 计期只能使用调用方在当前业务锁内取得的事实，按企业批量核验，不反向申请业务锁。
package data

import (
	"context"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
)

// RetentionRepo 零值使用服务器当前时点，一批只取一次。
type RetentionRepo struct {
	now func() time.Time // 隔离验证可固定核对时点
}

// At 指定调度方的判定时点，未设置时使用服务端当前时刻。
func (clock RetentionRepo) At(at time.Time) RetentionRepo {
	if at.IsZero() {
		return clock
	}
	clock.now = func() time.Time { return at }
	return clock
}

// Classify 只接受同一企业、不重复的当前用途版号。
func (clock RetentionRepo) Classify(ctx context.Context, tx *ent.Tx, keys []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	if tx == nil || len(keys) == 0 || keys[0].Tenant <= 0 {
		return nil, errSecret
	}
	ids := make([]int64, len(keys))
	// 只读已锁用途，不加载任何密文。
	for i, k := range keys {
		if k.Tenant != keys[0].Tenant || k.ID <= 0 || k.Version <= 0 {
			return nil, errSecret
		}
		ids[i] = k.ID
	}
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(keys[0].Tenant), u.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, errSecretFault
	}
	if len(rows) != len(keys) {
		return nil, errSecret
	}
	return clock.classify(ctx, tx, rows, keys)
}

// retentionBatch 仅存本次事务内的原始事实，不跨事务缓存结论。
type retentionBatch struct {
	reports        map[int64]bool              // 已核实上传归属和原截止的问题报告
	archived       map[int64]bool              // 已封闭且有受控迁出凭据的用途
	retentionHolds                             // 逐日事项、暂缓和更正
	retentionWork                              // 同批工作及确认依据
	tenant         int64                       // 企业
	at             time.Time                   // 判定时点
	zones          map[int64]string            // 账套时区
	cases          map[int64]*ent.HcmCase      // 原单
	dockets        map[int64]*ent.HcmPerDocket // 当前办理
	revisions      map[int64]*ent.HcmRevision  // 当前修订
	executions     map[int64]*ent.HcmExecution // 修订对应执行
}

// classify 对缺失、冲突事实返回待核，数据库故障整批拒绝。
func (clock RetentionRepo) classify(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention, keys []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	if clock.now == nil {
		clock.now = time.Now
	}
	facts := retentionBatch{tenant: keys[0].Tenant, at: clock.now()}
	if err := facts.load(ctx, tx, rows); err != nil {
		return nil, errSecretFault
	}
	out := make(map[PurgeUse]PurgeDecision, len(rows))
	// 逐份核实原件及业务状态，结果严格对应输入版本。
	for _, v := range rows {
		key := PurgeUse{v.TenantID, v.ID, v.Version}
		out[key] = facts.checked(v)
	}
	for _, k := range keys {
		if out[k] == 0 {
			return nil, errSecret
		}
	}
	return out, nil
}

// retentionIndex 每类事实按自身业务键建立唯一索引。
func retentionIndex[T any](rows []*T, key func(*T) int64) map[int64]*T {
	out := make(map[int64]*T, len(rows))
	for _, row := range rows {
		k := key(row)
		// 多行匹配即为歧义，不取碰巧最后读到的行。
		if _, seen := out[k]; seen {
			out[k] = nil
			continue
		}
		out[k] = row
	}
	return out
}

// load 按本批实际涉及的账套和原单取数。
func (f *retentionBatch) load(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	books, cases := retentionSources(rows)
	if err := f.zonedCases(ctx, tx, books, cases); err != nil {
		return err
	}
	return f.loadOrigins(ctx, tx, rows)
}

// retentionSources 收集本批所需的账套和原单编号。
func retentionSources(rows []*ent.HcmPerRetention) ([]int64, []int64) {
	var books, cases []int64
	for _, v := range rows {
		books = append(books, v.BookID)
		if v.CaseID != nil {
			cases = append(cases, *v.CaseID)
		}
	}
	return books, cases
}

// loadOrigins 独立核对工作、旧件、上传及未决事项。
func (f *retentionBatch) loadOrigins(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	// 旧迁出件没有原单或工作编号，单独按原映射验明。
	if err := f.archiveFacts(ctx, tx, rows); err != nil {
		return err
	}
	if err := f.workFacts(ctx, tx, rows); err != nil {
		return err
	}
	var err error
	f.reports, err = verifiedReports(ctx, tx, f.tenant, rows)
	if err != nil {
		return err
	}
	return f.loadHolds(ctx, tx, rows)
}

// zonedCases 所有业务日均按原账套时区推导。
func (f *retentionBatch) zonedCases(ctx context.Context, tx *ent.Tx, books, cases []int64) error {
	zones, err := tx.HcmBook.Query().Where(b.TenantID(f.tenant), b.IDIn(books...)).Select(b.FieldID, b.FieldTimeZone).All(ctx)
	if err != nil {
		return err
	}
	f.zones = make(map[int64]string, len(zones))
	for _, v := range zones {
		f.zones[v.ID] = v.TimeZone
	}
	return f.applications(ctx, tx, cases)
}

// applications 只按原申请查当前修订，重开的子单不改变原件期限。
func (f *retentionBatch) applications(ctx context.Context, tx *ent.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	roots, err := tx.HcmCase.Query().Where(c.TenantID(f.tenant), c.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	f.cases = retentionIndex(roots, func(v *ent.HcmCase) int64 { return v.ID })
	// 只读办理归属和状态，不查草稿内容。
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(f.tenant), d.CaseIDIn(ids...)).
		Select(d.FieldCaseID, d.FieldBookID, d.FieldRevisionID, d.FieldKind, d.FieldSubjectKey, d.FieldCompanyKey, d.FieldOrgID, d.FieldEmploymentID, d.FieldStage, d.FieldPersonID).All(ctx)
	if err != nil {
		return err
	}
	f.dockets = retentionIndex(docs, func(v *ent.HcmPerDocket) int64 { return v.CaseID })
	return nil
}

// results 作废取正式修订，已批未入职和异常终止取执行实际结束时间。
func (f *retentionBatch) results(ctx context.Context, tx *ent.Tx, ids []int64) error {
	revisions, err := tx.HcmRevision.Query().Where(r.TenantID(f.tenant), r.IDIn(ids...)).
		Select(r.FieldID, r.FieldBookID, r.FieldCaseID, r.FieldRevisionNo, r.FieldSubjectKey, r.FieldApprovalState, r.FieldDecidedAt, r.FieldUpdatedAt, r.FieldFormKey, r.FieldAcceptNo).All(ctx)
	if err != nil {
		return err
	}
	f.revisions = retentionIndex(revisions, func(v *ent.HcmRevision) int64 { return v.ID })
	// 只使用受控终态，不以执行预约或接收时间起算。
	executions, err := tx.HcmExecution.Query().Where(x.TenantID(f.tenant), x.RevisionIDIn(ids...)).
		Select(x.FieldRevisionID, x.FieldBookID, x.FieldState, x.FieldFinishedAt, x.FieldHandlerCode, x.FieldInitiatorBindingID).All(ctx)
	if err != nil {
		return err
	}
	f.executions = retentionIndex(executions, func(v *ent.HcmExecution) int64 { return v.RevisionID })
	return nil
}

// decide 未明确归属及当地时区时既不能放行，也不能授权删除。
func (f *retentionBatch) decide(v *ent.HcmPerRetention) PurgeDecision {
	clock := per.RetentionClock{Zone: f.zones[v.BookID]}
	if _, err := orgclock.Day(f.at, clock.Zone); err != nil || v.SubjectKey == nil || v.CompanyKey == nil || *v.SubjectKey == "" || *v.CompanyKey == "" {
		return PurgePending
	}
	// 已核上传报告按原件截止独立计期，仍由 checked 统一拦截暂缓。
	if f.reports[v.ID] {
		if f.at.Before(*v.DueAt) {
			return PurgeKeep
		}
		return PurgeExpired
	}
	if f.archived[v.ID] {
		return f.archiveDeadline(v)
	}
	return f.documentDecision(v, clock)
}

// documentDecision 先核单据，再按实际工作或未入职申请选择期限。
func (f *retentionBatch) documentDecision(v *ent.HcmPerRetention, clock per.RetentionClock) PurgeDecision {
	doc, valid := f.retentionDocument(v)
	if !valid {
		return PurgePending
	}
	// 已建工作使用本次工作的期限，其他公司的申请另算。
	if id := workID(v, doc); id != 0 {
		return f.work(v, doc, id, clock)
	}
	if doc != nil && doc.Kind == "ENTRY" {
		return f.application(v, doc, clock)
	}
	return PurgePending
}

// retentionDocument 未挂原单可以按雇佣核定，有原单就必须完整匹配当前修订。
func (f *retentionBatch) retentionDocument(v *ent.HcmPerRetention) (*ent.HcmPerDocket, bool) {
	if v.CaseID == nil {
		return nil, true
	}
	doc := f.dockets[*v.CaseID]
	return doc, f.matches(v, doc)
}

// application 正式结束次日起才开始三十天保留。
func (f *retentionBatch) application(v *ent.HcmPerRetention, doc *ent.HcmPerDocket, clock per.RetentionClock) PurgeDecision {
	end, ok := f.applicationEnd(doc)
	if !ok {
		return PurgePending
	}
	if end == nil {
		return PurgeKeep
	}
	day, err := orgclock.Day(*end, clock.Zone)
	if err != nil || end.After(f.at) {
		return PurgePending
	}
	due, err := clock.Application(per.ApplicationEnd{Final: true, Day: day})
	return f.deadline(v, due, err)
}

// matches 原单、办理、修订必须来自同一公司、账套和主体。
func (f *retentionBatch) matches(v *ent.HcmPerRetention, doc *ent.HcmPerDocket) bool {
	if doc == nil || doc.BookID != v.BookID || doc.SubjectKey != *v.SubjectKey || doc.CompanyKey != *v.CompanyKey {
		return false
	}
	root, rev := f.cases[doc.CaseID], f.revisions[doc.RevisionID]
	return root != nil && root.BusinessCode == "PER" && rev != nil && root.CompanyKey == doc.CompanyKey && root.BookID == doc.BookID &&
		rev.CaseID == doc.CaseID && rev.BookID == doc.BookID && rev.RevisionNo == root.CurrentNo &&
		retentionSubject(doc, rev)
}

// applicationEnd 只有正式作废或终止能开始计期，退回与待续办不计。
func (f *retentionBatch) applicationEnd(doc *ent.HcmPerDocket) (*time.Time, bool) {
	rev := f.revisions[doc.RevisionID]
	action, exists := f.executions[rev.ID]
	switch rev.ApprovalState {
	case "VOID":
		if rev.DecidedAt != nil {
			return rev.DecidedAt, !exists
		}
		return &rev.UpdatedAt, !exists
	// 异常终止必须取实际结束时点。
	case "APPROVED":
		if action == nil || action.BookID != doc.BookID || action.HandlerCode != "PER_ENTRY" || rev.AcceptNo == nil {
			return nil, false
		}
		if action.State == "TERMINATED" {
			return action.FinishedAt, action.FinishedAt != nil && (doc.Stage == "TERMINATED" || doc.Stage == "CANCELLED")
		}
		return nil, (action.State == "READY" || action.State == "BLOCKED") && continuingEntry(doc.Stage)
	case "DRAFT", "RETURNED", "WITHDRAWN", "PENDING", "BLOCKED":
		return nil, !exists && continuingEntry(doc.Stage)
	}
	return nil, false
}

// deadline 以已核改期后的窗口计期，保留未获准延长的更早限制。
func (f *retentionBatch) deadline(v *ent.HcmPerRetention, due per.RetentionDeadline, err error) PurgeDecision {
	if err != nil || due.At.IsZero() {
		return PurgePending
	}
	if v.DueAt == nil || due.At.Before(*v.DueAt) {
		v.DueAt = &due.At
	}
	if due.Due(f.at) {
		return PurgeExpired
	}
	return PurgeKeep
}

// retentionSubject 入职首稿以受理门店作为修订作用对象，登记主体仍须在办理行独立匹配。
func retentionSubject(doc *ent.HcmPerDocket, rev *ent.HcmRevision) bool {
	if rev.SubjectKey == nil {
		return false
	}
	if doc.Kind != "ENTRY" {
		return *rev.SubjectKey == doc.SubjectKey
	}
	if rev.FormKey != "entry" {
		return false
	}
	if doc.EmploymentID != nil && (rev.ApprovalState != "APPROVED" || doc.Stage != "APPLIED" && doc.Stage != "COMPLETED") {
		return false
	}
	return *rev.SubjectKey == doc.SubjectKey || doc.OrgID > 0 && *rev.SubjectKey == strconv.FormatInt(int64(doc.OrgID), 10)
}

// continuingEntry 不认识的流程阶段不得推断为仍可使用。
func continuingEntry(stage string) bool {
	switch stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "SUBMIT", "DRAFT", "RETURNED", "WITHDRAWN", "APPROVING", "PENDING", "APPROVED", "ARRIVAL", "BLOCKED":
		return true
	}
	return false
}
