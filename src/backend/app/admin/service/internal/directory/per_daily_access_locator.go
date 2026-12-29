// 行键为不可逆摘要，只保存已成功打开详情的内部定位，不缓存授权或资料。
package directory

import (
	"container/list"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"sync"
)

// detailLocator 正式员工按人员归根找工作，待入职只查所选修订。
type detailLocator struct {
	binding  int64   // 首次打开时的自然人绑定
	day      string  // 原观察日
	state    string  // 当时的工作类别
	person   int64   // 正式人员定位
	revision int64   // 待入职修订定位
	jobs     []int64 // 仅本次事务重查，不进入定位表
}

// detailIndex 与名册行键同进程有效，容量上限防止已关闭页面无限占用内存。
type detailIndex struct {
	sync.Mutex
	recent list.List                // 活跃的详情优先保留
	byKey  map[string]*list.Element // 本账号、本快照的行键摘要
}

// openedDetail 不保存姓名、字段内容或授权结果。
var openedDetail = detailIndex{byKey: map[string]*list.Element{}}

// detailEntry 反向索引用于淘汰最早不再访问的定位。
type detailEntry struct {
	key    string        // 当前身份绑定的行键
	target detailLocator // 只含定位
}

// lookup 获取副本，后续任职范围完全由当前读事务重算。
func (idx *detailIndex) lookup(key string) (detailLocator, bool) {
	idx.Lock()
	defer idx.Unlock()
	e := idx.byKey[key]
	if e == nil {
		return detailLocator{}, false
	}
	idx.recent.MoveToFront(e)
	return e.Value.(detailEntry).target, true
}

// remember 重新打开同一详情只占一个位置，失效定位需重新打开。
func (idx *detailIndex) remember(key string, t detailLocator) {
	idx.Lock()
	defer idx.Unlock()
	if old := idx.byKey[key]; old != nil {
		idx.recent.Remove(old)
	}
	idx.byKey[key] = idx.recent.PushFront(detailEntry{key, t})
	if idx.recent.Len() > 32768 {
		last := idx.recent.Back()
		delete(idx.byKey, last.Value.(detailEntry).key)
		idx.recent.Remove(last)
	}
}

// detailKey 禁止不同账号、不同账套共用已打开的行。
func (x *rosterSession) detailKey(in *api.DailyRosterRequest) string {
	return rosterSeal("opened-detail", x.exportObject(0), in.Key, in.Snapshot)
}

// openDetail 整份资料核验成功后才登记定位，不能用仅在列表看过的键探测。
func (r *dailyRead) openDetail(out *api.DailyRosterReply, w per.DailyWork) error {
	if err := r.labelPage(out.Items); err != nil {
		return err
	}
	k := dailyIdentity(w)
	t := detailLocator{binding: r.binding, day: r.span.From, state: r.rows[k].Request.State, person: r.basis.phoneOwners[k].person}
	if w.Kind == "ENTRY" {
		t.revision = r.pending[w.ID].RevisionID
	} else if t.person == 0 {
		return roles.ErrForbidden
	}
	// 正文与权限版本使用同一事务，避免首次检查错过收权。
	out.AccessVersion = r.detailVersion(r.rows[k])
	openedDetail.remember(r.detailKey(r.input), t)
	return nil
}
