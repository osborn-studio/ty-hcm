// 备注归属取本页已获权的工作，历史页按观察日投影当时最高版。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

type rosterNotesKey struct{}

// WithRosterNotes 只传入本次平台装配的企业仓储，实际选账和身份从锁内会话取得。
func WithRosterNotes(ctx context.Context, r data.SecretRepo) context.Context {
	return context.WithValue(ctx, rosterNotesKey{}, r)
}

// noteRepo 仅读当前授权过的工作备注，不继承其他业务的查阅回调。
func (x *rosterSession) noteRepo() data.SecretRepo {
	r, _ := x.ctx.Value(rosterNotesKey{}).(data.SecretRepo)
	r.Session = x.Actor
	r.Authorize = nil
	return r
}

// noteReply 同号回执限原版，若该工作已有新版则不得从请求正文恢复旧值。
func (x *rosterSession) noteReply(line *rosterLine, edition int64) (*api.PersonnelRosterItem, error) {
	out := line.output
	if err := x.pageNotes([]*api.PersonnelRosterItem{out}); err != nil {
		return nil, err
	}
	if out.Version != fmt.Sprint(edition) {
		out.Version, out.Note = fmt.Sprint(edition), ""
	}
	return out, nil
}

// pageNotes 仅查本页工作，批量定位元数据，历史查询不会读到未来的版本。
func (x *rosterSession) pageNotes(items []*api.PersonnelRosterItem) error {
	var jobs []int64
	for _, r := range items {
		if l := x.rows[r.Key]; l != nil && l.employment > 0 && (l.view.mode("note") == "read" || x.writable(l)) {
			jobs = append(jobs, l.employment)
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	// 只读工作标识、创建时间和版本，密文由资料仓储单独核权。
	rows, err := x.Tx.HcmPerNote.Query().Where(n.TenantID(x.access.q.Tenant), n.EmploymentIDIn(jobs...)).
		Select(n.FieldEmploymentID, n.FieldCreatedAt, n.FieldEdition, n.FieldCleared).Order(ent.Desc(n.FieldEdition)).All(x.ctx)
	if err != nil {
		return err
	}
	return x.assignNotes(items, rows)
}

// assignNotes 同人多份工作独立选版，不能跨公司取最新一条。
func (x *rosterSession) assignNotes(items []*api.PersonnelRosterItem, rows []*ent.HcmPerNote) error {
	byJob := map[int64][]*ent.HcmPerNote{}
	for _, r := range rows {
		byJob[r.EmploymentID] = append(byJob[r.EmploymentID], r)
	}
	for _, r := range items {
		l := x.rows[r.Key]
		if l != nil {
			if err := x.showNote(l, byJob[l.employment]); err != nil {
				return err
			}
		}
	}
	return nil
}

// showNote 清空或缺权均不回退旧版，只有可见原文才请求资料服务。
func (x *rosterSession) showNote(l *rosterLine, rows []*ent.HcmPerNote) error {
	read := l.view.mode("note") == "read"
	if !read && !x.writable(l) {
		return nil
	}
	l.output.Version = "0"
	for _, v := range rows {
		if v.CreatedAt.In(x.access.q.At.Location()).Format(time.DateOnly) > l.day {
			continue
		}
		// 可写但无查看权时仍需工作版号用于冲突检测。
		l.output.Version = fmt.Sprint(v.Edition)
		if v.Cleared || !read {
			return nil
		}
		return x.readNote(l, v)
	}
	return nil
}

// readNote 查阅回调直接校验刚才的授权行、工作、实名绑定和同一事务。
func (x *rosterSession) readNote(l *rosterLine, v *ent.HcmPerNote) error {
	store := x.noteRepo()
	store.Authorize = func(_ context.Context, tx *ent.Tx, r data.SecretRead) (string, error) {
		if x.Tx != tx || x.rows[l.output.Key] != l || v.EmploymentID != l.employment || r.Binding != x.binding || l.view.mode("note") != "read" {
			return "", roles.ErrForbidden
		}
		return orgDigest(x.identity, l.output.Key, l.day, l.employment, v.Edition), nil
	}
	// 查询条件只含服务器已核实的工作、版号及绑定。
	q := data.NoteRead{Employment: l.employment, Edition: v.Edition, Binding: x.binding}
	value, err := data.ReadRosterNote(x.ctx, x.Tx, data.WorkNotes{Store: store}, q)
	if err != nil {
		return err
	}
	l.output.Note = string(value)
	clear(value)
	return nil
}
