// Package allocation 连接管理权限、角色上限和独立成员范围。
package allocation

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/app/admin/service/internal/scopeview"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// decision 的全部事实均在一次管理事务中重取。
type decision struct {
	organizations    *orgscope.View         // 本次授权共用的企业版本与账套范围
	now, from, until time.Time              // 判定时刻和实际授权半开区间
	zone             *time.Location         // 账套业务日
	catalog          scopecatalog.Catalog   // 服务端目录快照
	view             scopeview.View         // 原配置
	target           accountdirectory.Row   // 当前管理对象
	item             scopecatalog.Item      // 仅上限办理使用
	limit            []scopelimit.Object    // 待修订的完整条件
	scopes           []memberwrite.Scope    // 明确选择的个人条件
	before, after    []string               // 只读对照
	review           *api.MemberScopeReview // 仅企业用户编辑收集逐项核对条件
	immediate        bool                   // 申请未指定预约时刻
}

var validRequest = regexp.MustCompile("^[!-~]{1,128}$")

// shape 限制不同操作可提交的字段。
func shape(action string, uid, rid uint32, key string) bool {
	if rid == 0 || !validRequest.MatchString(key) {
		return false
	}
	if action == "LIMIT" {
		return uid == 0
	}
	return uid > 0 && (action == "ASSIGN" || action == "REVOKE")
}

// validate 拒绝无依据的改动及模糊时段。
func validate(in *api.AllocationInput) error {
	if in == nil || !shape(in.Action, in.UserId, in.RoleId, in.RequestKey) || in.GuardVersion < 1 || in.SourceVersion == "" {
		return roles.ErrInvalid
	}
	if strings.TrimSpace(in.Reason) == "" || utf8.RuneCountInString(in.Reason) > 500 || strings.ContainsRune(in.Reason, 0) {
		return roles.ErrInvalid
	}
	if in.Action == "LIMIT" && (len(in.Choices) != 1 || in.From != "") {
		return roles.ErrInvalid
	}
	if in.Action == "REVOKE" && (len(in.Choices) > 0 || in.From != "" || in.Until != "") {
		return roles.ErrInvalid
	}
	return nil
}

// prepare 按完整目录对象解算，未选择的事项不会被默认授予。
func (d *decision) prepare(in *api.AllocationInput) error {
	if err := validate(in); err != nil {
		return err
	}
	if in.Action == "REVOKE" && !d.view.Assigned {
		return roles.ErrConflict
	}
	if in.Action != "REVOKE" {
		if err := d.period(in); err != nil {
			return err
		}
	}
	return d.indexChoices(in)
}

// indexChoices 先排除缺失和重复事项，再按核准目录逐项解析。
func (d *decision) indexChoices(in *api.AllocationInput) error {
	picks := map[string]*api.ScopeChoice{}
	// 只接受每个事项的一组完整选择。
	for _, c := range in.Choices {
		// 缺少稳定标识时不得按显示名称猜测。
		if c == nil || c.ItemId == "" || picks[c.ItemId] != nil {
			return roles.ErrInvalid
		}
		picks[c.ItemId] = c
	}
	return d.resolve(picks, in.Action == "LIMIT")
}

// period 新增可立即生效或预约，禁止回填已经过去的授权。
func (d *decision) period(in *api.AllocationInput) error {
	d.from = d.now
	var err error
	if in.From != "" {
		d.from, err = time.Parse(time.RFC3339, in.From)
		if err != nil || d.from.Before(d.now) {
			return roles.ErrInvalid
		}
	}
	d.until, err = time.Parse(time.RFC3339, in.Until)
	if err != nil || !d.until.After(d.from) {
		return roles.ErrInvalid
	}
	if end := d.target.EndAt; end != nil && d.until.After(*end) {
		return roles.ErrInvalid
	}
	return nil
}

// resolve 同一事项只允许一个选择组，未知事项不静默丢弃。
func (d *decision) resolve(picks map[string]*api.ScopeChoice, limit bool) error {
	// 预览和确认保持相同的事项顺序。
	for n, item := range d.catalog.Items {
		c := picks[item.ID]
		// 上限操作只处理指定的单个事项。
		if limit && c == nil {
			continue
		}
		// 先记录原条件，再校验新授权。
		if err := d.resolveItem(item, d.view.Items[n], c, limit); err != nil {
			return err
		}
		delete(picks, item.ID)
	}
	// 未处理的事项均未获核准。
	if len(picks) > 0 {
		return roles.ErrInvalid
	}
	return nil
}

// resolveItem 对照受控目录及当前视图，保留撤销前的原范围。
func (d *decision) resolveItem(item scopecatalog.Item, v scopeview.Item, c *api.ScopeChoice, limit bool) error {
	// 核准目录与原视图应指向同一事项。
	if v.ID != item.ID {
		return roles.ErrConflict
	}
	d.previous(item, v, limit)
	// 未选事项不会追加新范围。
	if c == nil {
		return nil
	}
	return d.choose(item, v, c)
}

// label 同名对象以稳定键和附属工资组区分。
func label(item scopecatalog.Item, o scopecatalog.Object) string {
	label := fmt.Sprintf("%s · %s [%s/%s]", item.Name, o.Name, o.Kind, o.Key)
	if o.Group != "" {
		return label + " · " + o.Group
	}
	return label
}

// choose 上限受核准目录约束，成员选择还要与当前上限相交。
func (d *decision) choose(item scopecatalog.Item, v scopeview.Item, c *api.ScopeChoice) error {
	// 角色和个人授权的日期来源不同。
	if !d.validWindow(v, c) {
		return roles.ErrInvalid
	}
	seen := map[string]bool{}
	// 遍历核准对象以排除伪造的标识。
	for _, o := range item.Objects {
		// 未勾选的对象不进入授权。
		if !slices.Contains(c.ObjectIds, o.ID) {
			continue
		}
		// 超出上限时整次申请不予办理。
		if d.item.ID == "" && !slices.Contains(v.Limit, o.ID) {
			return roles.ErrInvalid
		}
		// 每个完整对象只收录一次。
		if err := d.appendObject(item, o, v.GrantID, c); err != nil {
			return err
		}
		seen[o.ID] = true
	}
	return complete(len(seen), len(c.ObjectIds))
}

// validWindow 上限不带业务日，个人期限不得超过有效上限。
func (d *decision) validWindow(v scopeview.Item, c *api.ScopeChoice) bool {
	// 上限和个人选择不能混用。
	if d.item.ID != "" {
		return c.DateFrom == "" && c.DateTo == ""
	}
	return v.Usable && v.GrantID > 0 && !d.until.After(v.Until)
}

// complete 去重后的核准对象数与原始数量不匹配，说明含重复或陌生标识。
func complete(approved, requested int) error {
	// 空选择与空对象需要同样的校验。
	if approved != requested {
		return roles.ErrInvalid
	}
	return nil
}

// appendObject 从同一条核准记录读取所有业务维度。
func (d *decision) appendObject(item scopecatalog.Item, o scopecatalog.Object, gid int64, c *api.ScopeChoice) error {
	// 角色上限不受个人业务日影响。
	if d.item.ID != "" {
		d.appendLimit(item, o)
		return nil
	}
	// 使用落库时的同一份日历日期。
	first, last := d.dates(c)
	if first.IsZero() || last.IsZero() || last.Before(first) {
		return roles.ErrInvalid
	}
	// 即时授权以确认时刻为准，预览时间不参与签名。
	end, ok := d.scopeEnd(o, first, last)
	if !ok {
		return roles.ErrInvalid
	}
	scope := memberwrite.Scope{GrantID: gid, Kind: o.Kind, Key: o.Key, Group: o.Group, Source: d.catalog.Version, DateFrom: first, DateTo: last}
	d.nextMember(item, o, scope, end)
	return nil
}

// appendLimit 原角色上限只保留原文与配置，不生成成员核对行。
func (d *decision) appendLimit(item scopecatalog.Item, o scopecatalog.Object) {
	d.after = append(d.after, label(item, o)+limitPeriod(d.until))
	d.limit = append(d.limit, scopelimit.Object{Kind: o.Kind, Key: o.Key, Group: o.Group, Source: d.catalog.Version})
}

// scopeEnd 个人授权在原归属下必须同时有可用的分配时刻和账套业务日。
func (d *decision) scopeEnd(o scopecatalog.Object, first, last time.Time) (time.Time, bool) {
	if !d.organizations.RequiresPeriod(o.Kind) {
		return d.until, true
	}
	end, ok := d.organizations.End(d.catalog.BookID, o, d.until)
	if !ok || !d.from.Before(end) {
		return time.Time{}, false
	}
	// 账套和公司可能使用不同的当地日期，统一按实际时刻判断能否生效。
	from, err := orgclock.Start(first.Format(time.DateOnly), d.zone.String())
	return end, err == nil && from.Before(end) && last.Format(time.DateOnly) >= d.from.In(d.zone).Format(time.DateOnly)
}

// dates 授权时刻半开，业务日期闭区间。默认按账套自然日推导。
func (d *decision) dates(c *api.ScopeChoice) (time.Time, time.Time) {
	a, b := c.DateFrom, c.DateTo
	if a == "" && b == "" {
		a = d.from.In(d.zone).Format(time.DateOnly)
		b = d.until.Add(-time.Nanosecond).In(d.zone).Format(time.DateOnly)
	}
	first, e := time.Parse(time.DateOnly, a)
	last, f := time.Parse(time.DateOnly, b)
	if e != nil || f != nil || first.Year() < 1 || last.Year() < 1 {
		return time.Time{}, time.Time{}
	}
	return first, last
}
