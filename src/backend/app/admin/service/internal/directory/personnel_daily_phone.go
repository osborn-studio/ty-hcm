// 已受理原批在同一人员锁内向 0019 借用号码，只允许出现在临时工作簿中。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// phoneRun 仅保留本次办理事务内重验的引用，不跨事务传递号码。
type phoneRun struct {
	x      *rosterSession        // 本次受理人或原账号后台任务
	batch  *ent.HcmPerBatch      // 已核租约和原选列的真实批次
	frozen *FrozenRoster         // 本批私有清单
	grants *dailyPhones          // 本次锁内取得的逐工作授予
	refs   []data.ExportPhoneRow // 按原批顺序取值的资料位置
}

// content 重新核对原筛选、原行和全部字段后才允许接触受控资料。
func (r *phoneRun) content(s SelfAccess, download bool) ([]byte, error) {
	phase := "GENERATE"
	if download {
		phase = "DOWNLOAD"
	}
	check := r.x.dailyCheck(s)
	rows, err := r.frozen.original(r.x.Now, phase, func(action string, q per.DailyQuery, fields []string) (ExportProjection, error) {
		grant, e := check(action, q, fields)
		r.grants = grant.phones
		return grant, e
	})
	if err != nil {
		return nil, err
	}
	// 接收人专用下载权已检查，原列中任何工作缺授权都必须整份拒绝。
	if r.grants == nil || r.grants.phase != phase || len(rows) == 0 {
		return nil, ErrDailyPhoneScope
	}
	return r.materialize(rows, download)
}

// materialize 原列顺序由受理清单决定。领取仅重验现行依据，绝不重生成旧文件。
func (r *phoneRun) materialize(rows []map[string]string, download bool) ([]byte, error) {
	values, err := r.borrow()
	if err != nil {
		return nil, err
	}
	defer releasePhones(values, rows)
	if len(values) != len(rows) {
		return nil, ErrDailyPhoneScope
	}
	// 未获准或已失效的一行不得改留空格交付。
	for i, v := range values {
		if len(v.Bytes()) == 0 {
			return nil, ErrDailyPhoneScope
		}
		if !download {
			rows[i]["phone"] = string(v.Bytes())
		}
	}
	// 借用期限定在本次渲染调用中，提交或回滚还由 0019 再次清除。
	if download {
		return nil, nil
	}
	return perfile.DailyWorkbook(r.frozen.request.Fields, rows)
}

// releasePhones 任何一行失败都清空本次获得的整批临时副本。
func releasePhones(values []data.ExportPhoneValue, rows []map[string]string) {
	for _, v := range values {
		clear(v.Bytes())
	}
	for _, row := range rows {
		delete(row, "phone")
	}
}

// borrow 由 0019 统一核批次、绑定、密钥和当前使用权，不单独读取资料表。
func (r *phoneRun) borrow() ([]data.ExportPhoneValue, error) {
	for _, mark := range r.frozen.marks {
		a, ok := r.grants.source[mark.identity]
		if !ok || a.absent {
			return nil, ErrDailyPhoneScope
		}
		r.refs = append(r.refs, a.row)
	}
	store := r.grants.store
	store.Session = r.x.Actor
	store.AuthorizeExport = r.authorize
	return store.ExportPhones(r.x.ctx, r.x.Tx, r.batch, r.refs)
}

// authorize 只接受本次逐行核过的导出范围、列、原绑定和授权清单，缺行、换序均整批拒绝。
func (r *phoneRun) authorize(_ context.Context, tx *ent.Tx, q data.PhoneExportCheck) (map[data.ExportPhoneRow]bool, error) {
	b := r.batch
	if tx != r.x.Tx || !roles.HoldsPersonnel(tx, q.Actor, b.ID) || !r.sameOwner(q) {
		return nil, roles.ErrForbidden
	}
	if q.Purpose != "EXPORT" || q.Scope != b.ScopeDigest || q.Scope != r.frozen.request.scope() || !slices.Contains(r.frozen.request.Fields, "phone") {
		return nil, roles.ErrForbidden
	}
	if !slices.Equal(r.refs, q.Rows) || len(q.Rows) != len(r.frozen.marks) {
		return nil, roles.ErrForbidden
	}
	// 只返回本批现时仍可生成的行，下载亦须核过独立动作。
	allowed := map[data.ExportPhoneRow]bool{}
	for i, ref := range q.Rows {
		a, ok := r.grants.source[r.frozen.marks[i].identity]
		if !ok || a.absent || a.row != ref {
			return nil, roles.ErrForbidden
		}
		allowed[ref] = true
	}
	return allowed, nil
}

// sameOwner 后台使用当前重核的原申请人，不授予系统账号导出权限。
func (r *phoneRun) sameOwner(q data.PhoneExportCheck) bool {
	a, b := r.x.Actor, r.batch
	return q.Actor.TenantID == a.TenantID && q.Actor.BookID == a.BookID && q.Actor.MembershipID == a.MembershipID && q.Actor.UserID == a.UserID && q.Actor.Epoch == a.Epoch &&
		q.Batch == b.ID && q.Version == b.Version && q.Snapshot == b.SnapshotVersion && q.Binding == b.BindingID
}
