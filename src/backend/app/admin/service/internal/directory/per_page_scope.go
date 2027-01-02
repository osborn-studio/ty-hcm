// 人事登记列表先按本人门店来源缩小原单集，再复用审批工作台的同一批原单与动作授权。
package directory

import (
	"cmp"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
	"time"
)

// pageTicket 仅在本次选账事务持有明细。
type pageTicket struct {
	verified            bool                   // 本版逐项核验通过，独立于审批原件齐备
	moveOnly            bool                   // 仅有取消复核或锁期核查的专项资格
	lockedMove          bool                   // 本单实际改写区间命中已核准锁
	waitingCancel       *ent.HcmPerDecision    // 本修订当前取消提议
	t                   *approvalTicket        // 当版原单
	doc                 *ent.HcmPerDocket      // 登记依据
	item                *api.WorkItem          // 同一审批与执行授权
	row                 *api.PersonnelPageRow  // 可见列
	duty                string                 // 对应资料列
	home                bool                   // 可见原店
	other               bool                   // 可见接收店
	keys                data.NameKeys          // 授权范围内的岗位
	target              data.NameKeys          // 另一侧获权岗位
	facts               per.DeskCase           // 实际阶段
	access              per.DeskAccess         // 动作交集
	returnRefs          map[int64]int64        // 本版退回原因与核验命令
	arrivedBusinessDate string                 // 本版已报到的实际到岗日
	lockedDays          []lockedSpan           // 最近一次查验命中的锁期
	pendingArrival      bool                   // 本版仍待核实的消息或异议
	absenceBlocked      bool                   // 原单有关联到店消息、异议或到岗事实
	cut                 *ent.HcmPerExitCurrent // 当前有效截止代
	replaceExit         bool                   // 原提交人失权且经独立核实
	exitScope           *api.ExitScope         // 仅授权离职行提供筛选归属
	exitLinks           []*approvalTicket      // 同根关联的授权办理记录
	linked              bool                   // 关联改动仍在办理
}

// storePages 门店侧不要求本人经办，不把工作台办理资格混为门店查询许可。
func (x *workSession) storePages(w Workflow, kind string, q *api.PersonnelPageQuery) ([]*pageTicket, error) {
	all, err := x.pageApprovals(kind, q.StoreId)
	if err != nil {
		return nil, err
	}
	rows := make([]*pageTicket, 0, len(all))
	for _, t := range all {
		if p := t.pageRow(w, kind, q); p != nil {
			rows = append(rows, p)
		}
	}
	// 在装载姓名之前先确定进度和等待角色。
	if err := x.pageVerified(rows); err != nil {
		return nil, err
	}
	attachExitLinks(rows, all)
	// 关联单要不要补核，也在装载前成批算好。
	if err := x.recheckExits(rows); err != nil {
		return nil, err
	}
	return x.completePages(rows, q)
}

// pageRow 作废、类别不符或登记已换代的不列出，其余按本人范围和筛选决定。
func (t *approvalTicket) pageRow(w Workflow, kind string, q *api.PersonnelPageQuery) *pageTicket {
	if t.Value.State == "VOID" || t.owners == nil || t.owners.docket.Kind != kind || !t.matchesDocket(t.owners.docket) {
		return nil
	}
	if p := t.pageScope(w); p != nil && p.selected(q) {
		return p
	}
	return nil
}

// pageApprovals 按原店、接收店并集过滤。当前办理授权在装载修订后再次核准。
func (x *workSession) pageApprovals(kind, store string) ([]*approvalTicket, error) {
	if x.me == nil {
		return nil, nil
	}
	return x.storeApprovals(kind, x.pageStores(store))
}

// pageStores 筛选当前用户的实际门店来源。
func (x *workSession) pageStores(store string) []int64 {
	var stores []int64
	for _, r := range x.me.Rows {
		id, err := per.RecordID(r.Key)
		if err == nil && r.Kind == "STORE" && r.Group == "" && (store == "" || store == r.Key) {
			stores = append(stores, id)
		}
	}
	return stores
}

// storeApprovals 在当前企业和账套内批量查找原单。
func (x *workSession) storeApprovals(kind string, stores []int64) ([]*approvalTicket, error) {
	if len(stores) == 0 {
		return nil, nil
	}
	// 使用登记的门店与另一门店索引，不读取无关账套。
	a := x.Actor
	docs, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(a.TenantID)), d.BookID(a.BookID), d.KindIn(pageKinds(kind)...),
		d.Or(d.OrgIDIn(stores...), d.OtherOrgIDIn(stores...))).Select(d.FieldCaseID, d.FieldKind, d.FieldStage, d.FieldWriterRef).All(x.ctx)
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	return x.pageCases(docs)
}

// pageCases 使用工作流既有批量还原，跳过不属于人事的对象。
func (x *workSession) pageCases(docs []*ent.HcmPerDocket) ([]*approvalTicket, error) {
	var ids []int64
	for _, doc := range docs {
		ids = append(ids, doc.CaseID)
	}
	rows, err := x.Tx.HcmCase.Query().Where(c.TenantID(int64(x.Actor.TenantID)), c.BookID(x.Actor.BookID), c.BusinessCode("PER"), c.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*ent.HcmCase{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	return x.pageRevisions(docs, byID)
}

// pageScope 只以同一侧的完整授权判断该侧，实际办理仍需要原动作的全部门店。
func (t *approvalTicket) pageScope(w Workflow) *pageTicket {
	doc := t.owners.docket
	p := &pageTicket{t: t, doc: doc, duty: "handle"}
	q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
	p.home = t.storePermit(t.me, q, t.body.Store)
	if doc.Kind == "MOVE" && t.body.Term != nil && t.body.Term.Target != nil && doc.OtherOrgID != nil {
		dest := t.body.Term.Target
		q.Objects = []string{dest.Object}
		p.other = dest.Store == fmt.Sprint(*doc.OtherOrgID) && t.storePermit(t.me, q, dest.Store)
	}
	// 独立到岗人、执行人也只在本单允许范围内查看。
	p.item = t.approvalItem()
	if !p.home && !p.other && !p.executionView() && !p.transferView() {
		return nil
	}
	if p.item == nil {
		p.item = t.pageWork()
	}
	w.legacyActions(t, p.item)
	return p
}

// executionView 只有实际具备执行资格的单据才能通过专项职责出现。
func (p *pageTicket) executionView() bool {
	t := p.t
	if p.doc.Kind == "ENTRY" && data.ArrivalWindow(p.doc.Stage, "REPORT") && t.arrivalPermitFor(t.me) {
		p.home, p.duty = true, "arrivalView"
		return true
	}
	if p.doc.Kind == "MOVE" && p.item != nil && slices.Contains(p.item.Actions, "DISPATCH") {
		p.home, p.duty = true, "handle"
		return true
	}
	// 专项资格待批量核准首签和锁期后再次过滤。
	if p.doc.Kind == "MOVE" && (p.canCheckMove("CONFIRM_CANCEL") || p.canCheckMove("BLOCK")) {
		p.home, p.moveOnly = true, true
		return true
	}
	if p.doc.Kind == "EXIT" && p.doc.Stage == "APPROVED" && p.exitConfirm() {
		p.home, p.duty = true, "handle"
		return true
	}
	return false
}

// pageWork 无办理权的同店经办仅能查看进度。
func (t *approvalTicket) pageWork() *api.WorkItem {
	v := t.Value
	i := &api.WorkItem{CaseId: t.record.ID, Revision: v.Number, Version: v.Version, Generation: v.Generation, Step: v.Step, State: v.State, Business: "PER"}
	if t.execution != nil {
		i.Execution, i.ExecutionVersion = t.execution.State, t.execution.Version
	}
	return i
}

// selected 以本行可见的门店与日期过滤，目标侧无权反查原店。
func (p *pageTicket) selected(q *api.PersonnelPageQuery) bool {
	if q.CompanyKey != "" && p.doc.CompanyKey != q.CompanyKey {
		return false
	}
	if q.StoreId != "" && !p.seesStore(q.StoreId) {
		return false
	}
	p.initRow()
	if q.MoveType != "" && p.row.GetMoveType() != q.MoveType {
		return false
	}
	// 离职末日会被已批准的改期或历史更正替换，批量读取现行截止后再筛选。
	return p.doc.Kind == "EXIT" || (pageFilter{from: q.From, to: q.To}).contains(p.row.EffectiveOn)
}

// seesStore 任一有权门店均可命中，同一张单仍只返回一次。
func (p *pageTicket) seesStore(id string) bool {
	return p.home && fmt.Sprint(p.doc.OrgID) == id || p.other && p.doc.OtherOrgID != nil && fmt.Sprint(*p.doc.OtherOrgID) == id
}

// completePages 名单以日期和原单号稳定排序，密文只交给本次可见记录。
func (x *workSession) completePages(rows []*pageTicket, q *api.PersonnelPageQuery) ([]*pageTicket, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	if err := x.moveDecisions(rows); err != nil {
		return nil, err
	}
	if err := x.pageFacts(rows); err != nil {
		return nil, err
	}
	// 先筛出本次有实际办理权的行，再读取资料和汇总。
	rows = slices.DeleteFunc(rows, func(p *pageTicket) bool {
		if p.doc.Kind == "EXIT" && !(pageFilter{from: q.From, to: q.To}).contains(p.row.EffectiveOn) {
			return true
		}
		return !p.moveVisible() || !p.progress() || q.Waiting != "" && q.Waiting != p.row.Waiting
	})
	if err := x.pageValues(rows); err != nil {
		return nil, err
	}
	x.sortPages(rows)
	return rows, nil
}

// sortPages 今天待办排在前面，其余按日期及原单次键。
func (x *workSession) sortPages(rows []*pageTicket) {
	today := x.Now.Format(time.DateOnly)
	slices.SortFunc(rows, func(a, b *pageTicket) int {
		if (a.row.EffectiveOn == today) != (b.row.EffectiveOn == today) {
			if a.row.EffectiveOn == today {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.row.EffectiveOn, a.row.EffectiveOn), cmp.Compare(b.doc.CaseID, a.doc.CaseID))
	})
}

// pageVerified 与办理入口共享当代核验结果，不按已上传推断已通过。
func (x *workSession) pageVerified(rows []*pageTicket) error {
	checks := data.EntryReviews{Store: x.profileStore, Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Complete: map[int64]bool{}}
	for _, p := range rows {
		if p.doc.Kind == "ENTRY" && p.item.Mine && p.t.pool != nil && p.t.verificationStep(p.doc) == "VERIFY" {
			checks.Complete[p.doc.RevisionID] = p.t.pool.complete
		}
	}
	if err := checks.Require(x.ctx, x.Tx); err != nil {
		return err
	}
	// 未核验会阻止送审，不能覆盖审批池登记的原件齐备状态。
	for _, p := range rows {
		if complete, ok := checks.Complete[p.doc.RevisionID]; ok {
			p.verified = complete
		}
	}
	return x.retakePages(rows)
}

// retakePages 经办列表只投影补交状态，不替本人变更会话或保存资料。
func (x *workSession) retakePages(rows []*pageTicket) error {
	var keys []string
	source := map[*pageTicket]bool{}
	for _, p := range rows {
		if ok, shared := data.EntryDraftSource(p.doc); ok {
			keys = append(keys, p.facts.Subject)
			source[p] = shared
		}
	}
	if len(keys) == 0 {
		return nil
	}
	// 只在资料来源必须切换时收回本版送审入口。
	q := data.ProfileWorkQuery{Tenant: int64(x.Actor.TenantID), At: x.Now}
	live, err := q.ProfileActivity(x.ctx, x.Tx, keys)
	for p, shared := range source {
		if now, ok := live[p.facts.Subject]; ok && shared != now {
			p.facts.Stage = "SUPPLEMENT"
			p.verified = false
		}
	}
	return err
}
