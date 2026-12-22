package directgrant

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/grantwindow"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"time"
)

// term 时刻窗口和业务日期共同限制可访问范围。
type term struct {
	start, end  time.Time // 授权时刻起止
	first, last time.Time // 业务日包含末日
}

// dates 未明确选择业务日时以授权时刻覆盖的当地日历为准。
func (t *term) dates(first, last, zone string) error {
	var err error
	if first == "" && last == "" {
		if first, err = orgclock.Day(t.start, zone); err != nil {
			return roles.ErrInvalid
		}
		if last, err = orgclock.Day(t.end.Add(-time.Nanosecond), zone); err != nil {
			return roles.ErrInvalid
		}
	}
	if t.first, err = time.Parse(time.DateOnly, first); err != nil || t.first.IsZero() {
		return roles.ErrInvalid
	}
	if t.last, err = time.Parse(time.DateOnly, last); err != nil || t.last.Before(t.first) {
		return roles.ErrInvalid
	}
	if _, ok := t.bounds(zone, nil); !ok {
		return roles.ErrInvalid
	}
	return nil
}

// bounds 合并业务日、生效和提前撤销，企业当地日历不按固定二十四小时计算。
func (t term) bounds(zone string, revoked *time.Time) (grantwindow.Span, bool) {
	a, err := orgclock.Start(t.first.Format(time.DateOnly), zone)
	if err != nil {
		return grantwindow.Span{}, false
	}
	b, err := orgclock.Start(t.last.AddDate(0, 0, 1).Format(time.DateOnly), zone)
	if err != nil {
		return grantwindow.Span{}, false
	}
	return grantwindow.Bounds([]grantwindow.Span{{From: t.start, Until: t.end, RevokedAt: revoked}, {From: a, Until: b}})
}

// window 明确指定的开始时刻不能倒签，预约必须处于核准组织的有效区间。
func (c *change) window() error {
	q := c.input
	c.start = c.Now
	var err error
	if q.From != "" {
		c.start, err = time.Parse(time.RFC3339Nano, q.From)
		if err != nil || c.start.Before(c.Now) {
			return roles.ErrInvalid
		}
	}
	c.end, err = time.Parse(time.RFC3339Nano, q.Until)
	if err != nil || !c.start.Before(c.end) {
		return roles.ErrInvalid
	}
	return c.checkWindow()
}

// checkWindow 组织有效性优先于预约，重复窗口不能再次授予。
func (c *change) checkWindow() error {
	q := c.input
	until, ok := c.Orgs.End(c.Catalog.BookID, c.obj, c.end)
	if !ok || !c.start.Before(until) {
		return roles.ErrForbidden
	}
	c.end = until
	if err := c.dates(q.DateFrom, q.DateTo, c.Zone); err != nil {
		return err
	}
	if c.duplicate() {
		return roles.ErrConflict
	}
	return nil
}

// duplicate 同一事项同一对象有重叠的同类授权时禁止重复办理。
func (c change) duplicate() bool {
	next, _ := c.bounds(c.Zone, nil)
	for _, d := range c.Records {
		if d.Effect != c.effect || d.ItemID != c.item.ID || d.ObjectID != c.obj.ID {
			continue
		}
		old, ok := c.effective(d)
		if !ok {
			continue
		}
		if _, overlap := grantwindow.Bounds([]grantwindow.Span{old, next}); overlap {
			return true
		}
	}
	return false
}

// effective 目录换版、改隶和人员关联失效后，旧记录不得被误标为生效。
func (x Context) effective(r *ent.HcmDirectGrant) (grantwindow.Span, bool) {
	it, o := x.resolve(r.ItemID, r.ObjectID)
	group := ""
	if r.GroupKey != nil {
		group = *r.GroupKey
	}
	p := &ent.HcmGrant{FieldPolicy: r.FieldPolicy, StateSet: r.StateSet, FlowAction: r.FlowAction, NodeCode: r.NodeCode}
	if r.SourceVersion != x.Catalog.Version || o.Key != r.ScopeKey || o.Kind != r.ScopeKind || o.Group != group ||
		it.Resource != r.ResourceCode || it.Action != r.ActionCode || !scopelimit.MatchesProfile(p, it.Profile) {
		return grantwindow.Span{}, false
	}
	sc := &ent.HcmMemberScope{TenantID: r.TenantID, BookID: r.BookID, ScopeKind: r.ScopeKind, ScopeKey: r.ScopeKey, GroupKey: r.GroupKey,
		SourceVersion: r.SourceVersion, CreatedAt: r.CreatedAt, ValidFrom: r.ValidFrom}
	until, ok := x.Orgs.Until(sc, r.CreatedAt, r.ValidUntil)
	if !ok {
		return grantwindow.Span{}, false
	}
	t := term{r.ValidFrom, until, r.DateFrom, r.DateTo}
	return t.bounds(x.Zone, r.RevokedAt)
}

// status 失效原因保留在原记录，不能默认为仍在有效期内。
func (x Context) status(d *ent.HcmDirectGrant) string {
	if d.RevokedAt != nil && !x.Now.Before(*d.RevokedAt) {
		return "REVOKED"
	}
	term, ok := x.effective(d)
	if !ok {
		return "INVALID"
	}
	if !x.Now.Before(term.Until) {
		return "EXPIRED"
	}
	if x.Now.Before(term.From) {
		return "PENDING"
	}
	return "ACTIVE"
}
