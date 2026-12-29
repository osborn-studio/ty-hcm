// 本人专用入口只读当前原单。外层提供已核对的本人会话和授权，禁止以经办查询代替。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"maps"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryReader 入口和动作来自账号模块对这一个原单的准入结果，不能用客户端提交的主键代替。
type EntryReader struct {
	Page   DocketPage             // 页面签署的原单与版本
	Actor  roles.Actor            // 当前会话
	Access *ent.HcmPerEntryAccess // 获准的本人入口版本
	Grant  per.DeskAccess         // 本人范围与获准动作
}

// SelfDetails 只接收当次获权解封后的本人项，不包括内部核验或审批意见。
type SelfDetails struct {
	Arrangement per.EntryArrangement // 员工可见用工安排
	Reasons     map[string]string    // 指定补交原因
	ReadOnly    []string             // 只读现值再认
	Unknown     bool                 // 正在查证的尝试
}

// EntryPrompt 本人视图不包含任何管理端数据结构。
type EntryPrompt struct {
	per.EntrySelf                   // 现有本人进度与工资投影
	Writable      []string          // 本次可填项
	Reasons       map[string]string // 逐项原因
	Confirm       []string          // 只能确认的字段
}

// Read 当前身份、入口和登记的任一关系变化均须重新核权。
func (q EntryReader) Read(ctx context.Context, tx *ent.Tx, v SelfDetails) (EntryPrompt, error) {
	if !q.current() {
		return EntryPrompt{}, roles.ErrNotFound
	}
	d, err := q.Page.Lock(ctx, tx, q.Actor)
	if err != nil {
		return EntryPrompt{}, err
	}
	if d.Kind != "ENTRY" || d.SubjectKey != q.Grant.Root || !q.forEntry(d) {
		return EntryPrompt{}, roles.ErrNotFound
	}
	if err = q.authorize(ctx, tx); err != nil {
		return EntryPrompt{}, err
	}
	return q.project(ctx, tx, d, v)
}

// forEntry 只读准入不显示写操作，取消提示与实际原单必须一致。
func (q EntryReader) forEntry(d *ent.HcmPerDocket) bool {
	r := q.Access
	switch r.State {
	case "CANCELLED":
		return d.Stage == "CANCELLED" && r.ExpiresAt != nil
	case "WRITABLE", "READ_ONLY":
		if d.FillMode != "SELF" {
			return true
		}
		return d.WriterRef != nil && *d.WriterRef == fmt.Sprintf("registration:%d:user:%d", r.RegistrationID, r.UserID)
	}
	return false
}

// current 仅允许本次真实用户、成员、本人入口及当前失效代，不接受委托。
func (q EntryReader) current() bool {
	r, w, v := q.Access, q.Actor, q.Grant
	return v.Current && v.Self && v.Principal == "" && r != nil && r.BindingID != nil && r.CaseID == q.Page.Case && r.TenantID == v.Tenant &&
		r.TenantID == int64(w.TenantID) && r.BookID == w.BookID && r.UserID == int64(w.UserID) && r.MemberID == int64(w.MembershipID) && r.Epoch == w.Epoch
}

// authorize 复查刚才获准的确切入口，账号失效、过期或换绑都不能继续读取。
func (q EntryReader) authorize(ctx context.Context, tx *ent.Tx) error {
	r := q.Access
	ok, err := tx.HcmPerEntryAccess.Query().Where(a.ID(r.ID), a.TenantID(r.TenantID), a.BookID(r.BookID), a.CaseID(r.CaseID),
		a.RegistrationID(r.RegistrationID), a.UserID(r.UserID), a.MemberID(r.MemberID), a.Epoch(r.Epoch), a.BindingID(*r.BindingID),
		a.State(r.State), a.Version(r.Version), a.Or(a.ExpiresAtIsNil(), func(s *sql.Selector) { s.Where(sql.ExprP("expires_at > clock_timestamp()")) })).Exist(ctx)
	if err != nil || !ok {
		return entryDenied(err)
	}
	// 原单仍在不表示绑定仍有效，另外检查账号和人员。
	ok, err = tx.HcmAccountEpoch.Query().Where(epoch.ID(r.UserID), epoch.Version(r.Epoch)).Exist(ctx)
	if err != nil || !ok {
		return entryDenied(err)
	}
	ok, err = tx.HcmPersonBinding.Query().Where(b.ID(*r.BindingID), b.UserID(r.UserID), b.PersonKey(q.Grant.Root), b.EndedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return entryDenied(err)
	}
	return nil
}

// entryDenied 数据库故障不能被伪装成没有权限。
func entryDenied(err error) error {
	if err != nil {
		return err
	}
	return roles.ErrNotFound
}

// project 仅在已实际生效且不待核时取本修订工号。
func (q EntryReader) project(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, v SelfDetails) (EntryPrompt, error) {
	view := per.DeskCase{Tenant: d.TenantID, Kind: d.Kind, Business: "PER", Subject: d.SubjectKey, Stage: d.Stage, ByHR: d.FillMode == "PROXY",
		Unknown: v.Unknown, Arrangement: v.Arrangement}
	if err := entryResponse(ctx, tx, d, &view); err != nil {
		return EntryPrompt{}, err
	}
	if q.Access.State != "WRITABLE" || d.FillMode == "NONE" {
		q.Grant.Allowed = nil
	}
	// 内部说明不能带入本人提示，补交另取当前字段原因。
	p, ok := view.MyEntry(q.Grant)
	if !ok {
		return EntryPrompt{}, roles.ErrNotFound
	}
	out := EntryPrompt{EntrySelf: p}
	if len(p.Actions) == 0 || d.FillMode != "SELF" {
		return out, nil
	}
	return out.fields(d, v)
}

// entryResponse 代录只看当次证据，不能由旧缓存恢复本人确认。
func entryResponse(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, view *per.DeskCase) error {
	if d.Stage == "APPLIED" && !view.Unknown {
		no, err := issuedFor(ctx, tx, d)
		view.StaffNo = no
		return err
	}
	if !view.ByHR || d.Stage == "CANCELLED" || d.Stage == "APPLIED" {
		return nil
	}
	p, err := perstore.ProxyStatus(ctx, tx, d)
	if err != nil {
		return err
	}
	view.Response = p.Response
	return nil
}

// fields 只返回点名项，丢失原因时不得自动把整表恢复为可写。
func (out EntryPrompt) fields(d *ent.HcmPerDocket, v SelfDetails) (EntryPrompt, error) {
	step := per.FillStep{Mode: d.FillMode, Subject: d.SubjectKey, Stage: d.Stage, Version: d.Version, Epoch: d.FillEpoch,
		Revision: d.RevisionID, Requested: v.Reasons, ReadOnly: v.ReadOnly}
	if d.WriterRef == nil || *d.WriterRef == "" || json.Unmarshal(d.AllowedFields, &step.Allowed) != nil || !step.Valid() {
		return EntryPrompt{}, roles.ErrConflict
	}
	out.Writable, out.Confirm, out.Reasons = step.Allowed, slices.Clone(v.ReadOnly), maps.Clone(v.Reasons)
	return out, nil
}

// issuedFor 实际工号沿工作主号及永久号主查取，不能把申请前预览的值返回给本人。
func issuedFor(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (string, error) {
	if d.PersonID == nil {
		return "", roles.ErrConflict
	}
	use, err := tx.HcmPerStaffUse.Query().Where(u.TenantID(d.TenantID), u.CompanyKey(d.CompanyKey), u.OriginBookID(d.BookID),
		u.RevisionID(d.RevisionID), u.Role("WORK"), u.PersonID(*d.PersonID), u.ReplacedByIsNil()).Only(ctx)
	if err != nil {
		return "", seatReadError(err)
	}
	row, err := tx.HcmPerStaffOwner.Query().Where(o.TenantID(d.TenantID), o.CompanyKey(d.CompanyKey), o.ID(use.OwnerID)).Only(ctx)
	if err != nil {
		return "", seatReadError(err)
	}
	return row.StaffNo, nil
}

// IssuedStaff 已办成的本人页复用本修订、公司、人员的工作主号。
func (e SelfEntry) IssuedStaff(ctx context.Context, tx *ent.Tx) (string, error) {
	if e.Row.Stage != "APPLIED" && e.Row.Stage != "COMPLETED" {
		return "", roles.ErrConflict
	}
	return issuedFor(ctx, tx, e.Row)
}

// EntryDates 同一修订改期时用密封安排的原日，换修订时只取前继单的业务日。
func (e SelfEntry) EntryDates(ctx context.Context, tx *ent.Tx, sealed string) (string, string, error) {
	doc := e.Row
	if doc.EffectiveOn == nil {
		return "", sealed, nil
	}
	day, err := e.amendedStart(ctx, tx)
	if err != nil {
		return "", "", err
	}
	// 未落实改期时沿用原单登记日。
	if day == "" {
		day = doc.EffectiveOn.Format(time.DateOnly)
	}
	if day != sealed {
		return sealed, day, nil
	}
	rev, err := tx.HcmRevision.Get(ctx, doc.RevisionID)
	if err != nil || rev.PreviousID == nil {
		return "", day, err
	}
	return e.priorDay(ctx, tx, *rev.PreviousID, day)
}

// priorDay 仅在前一修订确有不同日期时显示原日。
func (e SelfEntry) priorDay(ctx context.Context, tx *ent.Tx, prior int64, day string) (string, string, error) {
	doc := e.Row
	// 跨人、跨账套、其他公司和其他单的历史不参与本人进度。
	old, err := tx.HcmPerDocket.Query().Where(docket.TenantID(doc.TenantID), docket.BookID(doc.BookID), docket.CaseID(doc.CaseID),
		docket.SubjectKey(doc.SubjectKey), docket.CompanyKey(doc.CompanyKey), docket.Kind("ENTRY"), docket.RevisionID(prior)).
		Select(docket.FieldEffectiveOn).Only(ctx)
	if ent.IsNotFound(err) {
		return "", day, nil
	}
	if err != nil || old.EffectiveOn == nil || old.EffectiveOn.Format(time.DateOnly) == day {
		return "", day, err
	}
	return old.EffectiveOn.Format(time.DateOnly), day, nil
}
