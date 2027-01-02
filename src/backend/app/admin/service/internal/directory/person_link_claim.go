// 一名员工只能对上一个账号，一个账号和一名员工同时只能有一份待核申请。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// 找员工时不能选的原因。这些值只用于候选行，不是接口失败原因。
const (
	staffLinked   = "LINKED"          // 已经对上正常账号
	staffDisabled = "LINKED_DISABLED" // 对上的账号已停用，以后还能启用，所以仍不能选
	staffPending  = "PENDING"         // 已有待核申请
	staffHidden   = "NAME_HIDDEN"     // 本人看不到姓名原文，认不准人
)

// linkOwner 员工现在对上的账号。
type linkOwner struct {
	user     uint32 // 账号编号，不返回页面
	disabled bool   // 账号已停用
}

// owners 查出这些人此刻对上的账号，含他们合并前的旧标识。结果按保留标识索引。
func (x *linkSession) owners(rows []*linkStaff) (map[string][]linkOwner, error) {
	var keys []string
	for _, s := range rows {
		keys = append(keys, x.group(s.key)...)
	}
	links, err := x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKeyIn(keys...), hcmpersonbinding.EndedAtIsNil()).All(x.ctx)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	off, err := x.stopped(links)
	if err != nil {
		return nil, err
	}
	// 合并过的人归到保留标识下。
	out := map[string][]linkOwner{}
	for _, b := range links {
		root, id := x.group(b.PersonKey)[0], uint32(b.UserID)
		out[root] = append(out[root], linkOwner{user: id, disabled: off[id]})
	}
	return out, nil
}

// stopped 停用的账号单独标出，其余状态一律按已对应处理。
func (x *linkSession) stopped(links []*ent.HcmPersonBinding) (map[uint32]bool, error) {
	ids := make([]uint32, 0, len(links))
	for _, b := range links {
		ids = append(ids, uint32(b.UserID))
	}
	rows, err := x.Tx.User.Query().Where(user.IDIn(ids...), user.StatusEQ(user.StatusDisabled)).IDs(x.ctx)
	out := make(map[uint32]bool, len(rows))
	for _, id := range rows {
		out[id] = true
	}
	return out, err
}

// linkWaiting 全企业尚未处理的申请占用了哪些账号和员工。
type linkWaiting struct {
	users map[uint32]bool // 待核账号
	files map[int64]bool  // 花名册来源的档案
	keys  map[string]bool // 名单来源的人员摘要
}

// waiting 申请数量很少，一次读全。别的账套提交的也算，避免两边同时为一个人办理。
func (x *linkSession) waiting() (linkWaiting, error) {
	w := linkWaiting{users: map[uint32]bool{}, files: map[int64]bool{}, keys: map[string]bool{}}
	rows, err := offers(x.Tx.Client(), x.Actor.TenantID).Where(hcmcommand.Outcome("ACCEPTED")).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return w, err
	}
	list, err := x.applications(rows)
	if err != nil {
		return w, err
	}
	// 申请里只有编号和摘要。
	for _, a := range list {
		w.users[a.detail.User] = true
		if a.detail.Source == linkList {
			w.keys[a.detail.Key] = true
		} else {
			w.files[a.detail.Person] = true
		}
	}
	return w, nil
}

// has 名单里的人提交后又建了档，两种来源都要核对。
func (w linkWaiting) has(s *linkStaff, group []string) bool {
	if s.id > 0 && w.files[s.id] {
		return true
	}
	for _, key := range group {
		if w.keys[grantbasis.Digest(key)] {
			return true
		}
	}
	return false
}
