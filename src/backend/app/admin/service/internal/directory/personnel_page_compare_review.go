// 仅返回送审时采用的核实结果和入职改期的差额期间。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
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
	c.day, c.detail.Kind = c.body.Data.GetArrivalDate(), c.doc.Kind
	c.detail.OriginalCaseId = compareText(fmt.Sprint(r.Doc.CaseID))
	days := data.DateSpan{Original: r.Instr.EffectiveDay.Format(time.DateOnly), Next: c.day}
	c.compareDays(days)
	if err = c.datePost(days, seat); err != nil {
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
