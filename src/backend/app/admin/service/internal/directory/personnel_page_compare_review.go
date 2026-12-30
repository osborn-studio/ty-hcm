// 仅返回送审时采用的核实结果和入职改期的差额期间。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reviewChecks 复用审批核验的材料筛选，排除原件、识别结果和全部银行字段。
func (c *comparison) reviewChecks() error {
	if !c.originalSource() {
		return ErrForbidden
	}
	var page EntryReviewPage
	if err := page.approvalAttachments(c.approvalTicket); err != nil {
		return err
	}
	c.detail.Kind = c.doc.Kind
	c.detail.Checks = map[string]string{}
	for _, key := range page.VerifiedAttachments {
		c.detail.Checks[key] = "已核验"
	}
	// 仅有本代整卡归单的记录可继续核对。
	var form data.FormContent
	if !c.allows("verified") || !c.allows("verification") || json.Unmarshal(c.doc.Form, &form) != nil || len(form.Cards) == 0 || form.Revision != c.row.ID {
		return nil
	}
	return c.cardResult()
}

// cardResult 全项通过、原卡仍可用且核验人绑定有效时才标记。
func (c *comparison) cardResult() error {
	d := c.doc
	q := data.EntryReviews{Store: c.nameStore(), Tenant: d.TenantID, Book: d.BookID, Complete: map[int64]bool{d.RevisionID: true}}
	if err := q.Require(c.ctx, c.Tx); err != nil {
		return err
	}
	if q.Complete[d.RevisionID] {
		c.detail.CardCheck = compareText("已核验")
	}
	return nil
}

// dateComparison 原日取原单的当前生效指令，支持再次改期。
func (c *comparison) dateComparison() error {
	r, err := c.dateRoot()
	if err != nil {
		return err
	}
	if r.Child == nil || r.Child.ID != c.doc.ID || r.Rev.ID != valueOf(c.doc.ParentRevisionID) {
		return ErrConflict
	}
	parent, seat, err := c.dateParent()
	if err != nil || !dateSameOriginal(parent, c.body.entryPayload) {
		return ErrConflict
	}
	// 只对照改动日期，不回传原单完整安排和备注。
	// 仅引用同根原修订，子单自身不另存证件和姓名。
	return c.dateFields(r.Doc, r.Instr.EffectiveDay.Format(time.DateOnly), seat)
}

// dateFields 原始生效日来自已批准的执行代，不能用发单时的历史日期替换。
func (c *comparison) dateFields(doc *ent.HcmPerDocket, original string, seat perstore.SeatProof) error {
	if err := c.dateEmployee(doc); err != nil {
		return err
	}
	c.day, c.detail.Kind = c.body.Data.GetArrivalDate(), c.doc.Kind
	c.detail.OriginalCaseId = compareText(fmt.Sprint(doc.CaseID))
	days := data.DateSpan{Original: original, Next: c.day}
	c.compareDays(days)
	if err := c.datePost(days, seat); err != nil {
		return err
	}
	return c.finishPosts()
}

// datePost 原单与关联单沿用相同岗位和额度，按改期送审口径取差额期间。
func (c *comparison) datePost(days data.DateSpan, seat perstore.SeatProof) error {
	n, err := c.rosterNeed(seat)
	if err != nil {
		return err
	}
	change := "ADD"
	extra, ok := days.Additions()
	if !ok {
		change = "RELEASE"
		if extra, ok = days.Released(); !ok {
			return ErrConflict
		}
	}
	// 明确免占的岗位只提示日期变化。
	if seat.ExemptOffer != 0 {
		change = "NONE"
	}
	n.Period = extra
	keys := data.NameKeys{Company: c.doc.CompanyKey, Store: fmt.Sprint(c.doc.OrgID), Position: c.body.Data.GetPositionKey()}
	return c.appendPost(&comparePost{keys: keys, need: n, change: change}, "", "")
}

// compareDays 日期列未授权时两侧均省略。
func (c *comparison) compareDays(days data.DateSpan) {
	if c.allows("date") {
		c.out.Date = &c.day
		c.detail.Before = map[string]string{"date": days.Original}
		c.detail.After = map[string]string{"date": days.Next}
		if c.body.DateTrial != "" && c.body.DateTrial != c.body.PriorTrial {
			c.detail.Before["probationEnd"] = c.body.PriorTrial
			c.detail.After["probationEnd"] = c.body.DateTrial
		}
	}
}

// entryComparison 使用送审时冻结的岗位依据，不以现在的政策替换原稿。
func (c *comparison) entryComparison() error {
	if err := c.reviewChecks(); err != nil {
		return err
	}
	if err := c.numberCheck(); err != nil {
		return err
	}
	// 以提交时冻结的编制凭据还原岗位，避免核验后岗位调整改变对照。
	var frozen struct{ Seat perstore.SeatProof }
	if json.Unmarshal(c.row.Snapshot, &frozen) != nil {
		return ErrConflict
	}
	seat := frozen.Seat
	c.seat = seat
	if seat.Arrival == "" {
		return nil
	}
	return c.entryPost(seat)
}

// entryPost 免占不构造虚假预占。
func (c *comparison) entryPost(seat perstore.SeatProof) error {
	c.day = seat.Arrival
	n, err := c.rosterNeed(seat)
	if err != nil {
		return err
	}
	change := "ADD"
	if seat.ExemptOffer != 0 {
		change = "NONE"
	}
	keys := data.NameKeys{Company: c.doc.CompanyKey, Store: fmt.Sprint(c.doc.OrgID), Position: c.body.Data.GetPositionKey()}
	if err = c.appendPost(&comparePost{keys: keys, need: n, change: change}, "", ""); err != nil {
		return err
	}
	return c.finishPosts()
}

// showExemption 仅终审可见免占依据，原申请理由不被覆盖。
func (c *comparison) showExemption(reason string) {
	if reason == "" || !c.allows("exemptReason") || !c.allows("opinion") {
		return
	}
	if c.detail.After == nil {
		c.detail.After = map[string]string{}
	}
	c.detail.After["exemptReason"] = reason
}

// approvalExemption 只从当前受理版已核实的引用读取免占依据。
func (c *comparison) approvalExemption() error {
	if !c.allows("exemptReason") || !c.allows("opinion") {
		return nil
	}
	if c.doc.Kind == "ENTRY" && c.body.Issued != nil && c.seat.ExemptOffer != 0 {
		store := c.nameStore()
		store.Session = c.Actor
		terms, err := (data.SelfEntry{Row: c.doc}).ReviewOffer(c.ctx, c.Tx, store, c.me.BindingID)
		if err != nil {
			return err
		}
		c.showExemption(terms.Reason)
	}
	return c.relationExemption()
}

// relationExemption 用工类型变更单有独立的密封免占原因。
func (c *comparison) relationExemption() error {
	if c.doc.Kind != "MOVE" || c.body.RelationExempt == nil {
		return nil
	}
	id := c.body.RelationExempt.Ref
	reason, err := perstore.DraftExemption(c.ctx, c.Tx, c.job, id)
	if err != nil {
		return err
	}
	c.showExemption(reason)
	return c.logPageSecret(id, "EXEMPT_REASON")
}

// dateEmployee 子单借原单姓名作核对，不复制员工填写表或原件。
func (c *comparison) dateEmployee(doc *ent.HcmPerDocket) error {
	if !c.allows("name") {
		return nil
	}
	q := &data.PageRead{Doc: doc, Name: true}
	store := c.nameStore()
	store.Session = c.Actor
	if err := store.PageEntries(c.ctx, c.Tx, []*data.PageRead{q}); err != nil {
		return err
	}
	c.out.Name = compareText(q.Employee)
	return nil
}
