// 异动对照只展示本单影响的岗位和期间，不展示同岗其他员工。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"slices"
	"time"
)

// moveDetails 锁期、发号与变动原因为独立授权内容。
func (c *comparison) moveDetails() error {
	if c.allows("opinion") {
		reason, err := c.compareReason(c.doc)
		if err != nil {
			return err
		}
		c.detail.Reason = &reason
	}
	// 调动和锁期分别按现时依据查验。
	if err := c.numberCheck(); err != nil {
		return err
	}
	if c.allows("date") {
		if err := c.moveLocks(); err != nil {
			return err
		}
	}
	return c.movePosts()
}

// moveLocks 复用审批与执行共用的期间范围和锁依据。
func (c *comparison) moveLocks() error {
	q, err := c.termLookup()
	if err != nil {
		return err
	}
	exec := entryExecution{approvalTicket: c.approvalTicket}
	var w perstore.ExecutionPeriods
	if err = exec.readPeriods(&perstore.ExecutionRecord{Docket: c.doc, At: c.Now}, &w, q.Day); err != nil {
		return err
	}
	c.showMoveLocks(w.Locks)
	return nil
}

// showMoveLocks 锁期仅在有权读取业务日期时提供。
func (c *comparison) showMoveLocks(locks []*ent.HcmPerPeriodLock) {
	c.detail.LockCheck = compareText("无冲突")
	if len(locks) > 0 {
		c.detail.LockCheck = compareText("锁定期冲突")
		// 界面显示含首尾的业务日，数据库末日采用排他界。
		for _, lock := range locks {
			end := "长期"
			if lock.ValidUntil != nil {
				end = lock.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
			}
			c.detail.LockPeriods = append(c.detail.LockPeriods, lock.ValidFrom.Format(time.DateOnly)+" 至 "+end)
		}
	}
}

// numberCheck 只读核准留额或旧号结论，不触发发号。
func (c *comparison) numberCheck() error {
	if !c.needsNumber() || !c.allows("staffNo") {
		return nil
	}
	row, err := c.Tx.HcmPerNumberHold.Query().Where(h.TenantID(c.row.TenantID), h.RevisionID(c.row.ID), h.EndedAtIsNil()).Only(c.ctx)
	// 无新号预留时从原冻结结论判断。
	if ent.IsNotFound(err) {
		c.detail.NumberCheck = compareText(pendingStaff(c.row, "", ""))
		return nil
	}
	if err != nil {
		return err
	}
	c.detail.NumberCheck = compareText("工号待核")
	if row.State == "RESERVED" {
		c.detail.NumberCheck = compareText("已预留工号名额")
	}
	return nil
}

// comparePost 将计算所需的额度键和受限投影分开保存。
type comparePost struct {
	row    *api.PersonnelComparePost // 仅获权资料
	keys   data.NameKeys             // 名称定位
	fields per.FieldMatrix           // 本岗矩阵
	need   per.SeatNeed              // 原受理期间
	change string                    // 预计变动
}

// movePosts 按冻结选择区分增加、副岗提前结束、逐岗类型调整和调动。
func (c *comparison) movePosts() error {
	p := c.body.Term
	switch {
	case c.relationMove():
		return c.relationPosts()
	case endAssignment(p.Axis):
		return c.closeAssignment()
	// 追加岗位与调动只有目标岗可能产生新增预占。
	case p.Target != nil:
		if p.Axis == "TRANSFER" {
			if c.keepsSeat() {
				return c.keepPost()
			}
			if err := c.transferPosts(); err != nil {
				return err
			}
		}
		return c.newPost()
	}
	return nil
}

// keepsSeat 沿用审批时同店同岗的占用判断，免占转实占不能沿用。
func (c *comparison) keepsSeat() bool {
	s, d := c.primary, c.body.Term.Target
	old := MovePost{Company: c.doc.CompanyKey, Store: fmt.Sprint(s.OrgID), Position: s.PositionKey, Exempt: s.SeatExempt}
	return old.sameOccupiedPost(MovePost{Company: d.Company, Store: d.Store, Position: d.Position, Exempt: d.SeatExempt})
}

// keepPost 同岗换组只列从生效日开始的延续占用。
func (c *comparison) keepPost() error {
	p := c.oldPost(c.primary)
	p.need.Period.From = c.day
	return c.appendPost(p, "", "")
}

// transferPosts 同公司只换主职，跨公司原雇佣同步结束兼岗。
func (c *comparison) transferPosts() error {
	for _, s := range c.segments {
		if s != c.primary && (c.body.Term.Target.Company == c.doc.CompanyKey || s.Kind != "PART_TIME") {
			continue
		}
		if !atDay(c.beforeMoveDay(), rosterSpan(s.ValidFrom, s.ValidUntil)) {
			continue
		}
		if err := c.closePost(s, lastDayOf(c.day)); err != nil {
			return err
		}
	}
	return nil
}

// newPost 新增岗位保留实际申请期间，支援无独立占用。
func (c *comparison) newPost() error {
	p := c.body.Term
	d := p.Target
	kind, change := p.Axis, "ADD"
	if kind == "TRANSFER" {
		kind = "PRIMARY"
	}
	if kind == "SECONDMENT" || d.SeatExempt {
		change = "NONE"
	}
	// 审批按包含末日的选择还原期间。
	span, err := per.BusinessPeriod(p.Day, p.Last)
	if err != nil {
		return err
	}
	n := per.SeatNeed{Job: d.Segment, Kind: kind, Quota: d.Quota, Period: span, FTE: p.Amount}
	if n.FTE == "" {
		n.FTE = c.primary.Fte
	}
	keys := data.NameKeys{Company: d.Company, Store: d.Store, Position: d.Position}
	return c.appendPost(&comparePost{keys: keys, need: n, change: change}, "", p.Last)
}

// relationPosts 只展示送审及动作授权覆盖的真实交集，免占转实占沿用原接续段号。
func (c *comparison) relationPosts() error {
	byID := map[string]*ent.HcmPerSegment{}
	for _, s := range c.segments {
		byID[s.SegmentNo] = s
	}
	// 每个冻结范围都应匹配真实原段。
	for _, span := range c.body.RelationRanges {
		s := byID[span.Segment]
		if s == nil || fmt.Sprint(s.OrgID) != span.Store {
			return ErrConflict
		}
		post := c.oldPost(s)
		post.need.Period = span.Period
		post.relationChange(c, s)
		last := lastDayOf(rosterSpan(s.ValidFrom, s.ValidUntil).Until)
		if err := c.appendPost(post, last, last); err != nil {
			return err
		}
	}
	return nil
}

// relationChange 按冻结的免占选择、原岗位及送审接续引用查本次变动。
func (p *comparePost) relationChange(c *comparison, s *ent.HcmPerSegment) {
	e := c.body.RelationExempt
	exempt := e != nil && (len(e.Segments) == 0 || slices.Contains(e.Segments, s.SegmentNo))
	switch {
	case s.Kind == "SECONDMENT" || exempt && s.SeatExempt:
		p.change = "NONE"
	case exempt:
		p.change = "RELEASE"
	case s.SeatExempt:
		p.change = "ADD"
		if s.ValidFrom.Format(time.DateOnly) < c.day {
			w := relationWork{termChange: &termChange{q: perstore.Lookup{Key: c.body.Key}}}
			p.need.Job = w.continuation(s)
		}
	}
}

// oldPost 从正式段取得岗位及占用键。
func (c *comparison) oldPost(s *ent.HcmPerSegment) *comparePost {
	n := per.SeatNeed{Job: s.SegmentNo, Quota: s.QuotaKey, Kind: s.Kind, FTE: s.Fte, Period: rosterSpan(s.ValidFrom, s.ValidUntil)}
	keys := data.NameKeys{Company: c.doc.CompanyKey, Store: fmt.Sprint(s.OrgID), Position: s.PositionKey}
	return &comparePost{keys: keys, need: n, change: "KEEP"}
}

// closePost 自然止日更早时不延长任职，支援不释放派出岗席位。
func (c *comparison) closePost(s *ent.HcmPerSegment, last string) error {
	post := c.oldPost(s)
	old := lastDayOf(post.need.Period.Until)
	if old != "" && old < last {
		last = old
	}
	post.change = "RELEASE"
	if s.SeatExempt || s.Kind == "SECONDMENT" {
		post.change = "NONE"
	}
	return c.appendPost(post, old, last)
}

// appendPost 日期、编制和岗位都按该岗所在店矩阵裁剪。
func (c *comparison) appendPost(p *comparePost, old, next string) error {
	f, ok := c.fields.Resolve(p.keys.Company, numericStore(p.keys.Store))
	if !ok {
		return ErrForbidden
	}
	p.fields = f.Matrix
	if !p.fields.Allows(c.duty(), "position", false) {
		return nil
	}
	// 岗位获权也须独立核对日期。
	p.row = &api.PersonnelComparePost{Kind: p.need.Kind, SegmentNo: compareText(p.need.Job)}
	if p.fields.Allows(c.duty(), "date", false) {
		p.row.First, p.row.Last = compareText(p.need.Period.From), compareText(lastDayOf(p.need.Period.Until))
		p.row.OriginalLast, p.row.ProposedLast = compareText(old), compareText(next)
	}
	c.posts = append(c.posts, p)
	return nil
}

// finishPosts 批量补岗位名称，随后按同一份账重算缺额。
func (c *comparison) finishPosts() error {
	if len(c.posts) == 0 {
		return nil
	}
	keys := make([]data.NameKeys, len(c.posts))
	for i, p := range c.posts {
		keys[i] = p.keys
	}
	// 同一批名称按原顺序回填。
	names, err := c.compareLabels(c.day, keys)
	if err != nil {
		return err
	}
	for i, p := range c.posts {
		p.row.Position = &names[i].Position
		if p.fields.Allows(c.duty(), "store", false) {
			p.row.Store = &names[i].Store
		}
		c.detail.Posts = append(c.detail.Posts, p.row)
	}
	return c.seatFacts()
}

// closeAssignment 结束具体副岗只匹配冻结段号。
func (c *comparison) closeAssignment() error {
	p := c.body.Term
	for _, s := range c.segments {
		if s.SegmentNo == p.Segment {
			return c.closePost(s, p.Last)
		}
	}
	return ErrConflict
}
