// 点「查看」时重新定位员工、重新核对权限，写下查看记录后才返回一项完整内容。
package directory

import (
	"context"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MaskedItem 只有证件号、银行卡号和工资默认遮住，其他项目不能走「查看」。
func MaskedItem(key string) bool {
	return slices.Contains([]string{"identity.number", "bank.number", "salary"}, key)
}

// maskItem 遮住项单独列出，不放进原来的字段，避免遮住的样子被当成真号码存回。
func maskItem(item *api.DailyRosterLine, key, tail string) {
	if item.Masked == nil {
		item.Masked = map[string]string{}
	}
	item.Masked[key] = tail
}

// RevealDaily 定位、核权、记录和读取在同一个事务里，任何一步失败都不返回内容。
func (s SelfAccess) RevealDaily(ctx context.Context, in *api.DailyRevealRequest, vault data.SecretRepo) (*api.DailyRevealReply, error) {
	q := DailyRequest(in.Target)
	return rosterWork(ctx, s, false, func(x *rosterSession) (*api.DailyRevealReply, error) {
		r, err := x.readDay(s, q, vault)
		if err != nil {
			return nil, err
		}
		d, err := r.openedDetail(q, in.Target.Key)
		if err != nil {
			return nil, err
		}
		// 查看记录和内容同进同退，出错时不带出任何内容。
		value, err := d.reveal(in.Item)
		if err != nil {
			return nil, err
		}
		return &api.DailyRevealReply{Item: in.Item, Value: value}, nil
	})
}

// openedDetail 只认当前登录人此刻在这一页上仍看得到的工作。
func (r *dailyRead) openedDetail(q per.DailyQuery, key string) (pageDetail, error) {
	page, list, err := r.currentPage(q, key)
	if err != nil {
		return pageDetail{}, err
	}
	w, ok := r.findWork(page, list.Window(page.Page, q.Size), key)
	if !ok {
		return pageDetail{}, roles.ErrForbidden
	}
	return r.detailOf(w.item, w.work)
}

// reveal 权限和打开详情时完全相同。有权但已经没有内容时，按资料已变提示重新打开。
func (d pageDetail) reveal(item string) (string, error) {
	read := d.revealNumber
	if item == "salary" {
		read = d.revealSalary
	}
	value, err := read(item)
	if err == nil && value == "" {
		err = roles.ErrConflict
	}
	return value, err
}

// revealNumber 证件号和银行卡号只在今日在职的工作上打开。
func (d pageDetail) revealNumber(item string) (string, error) {
	if !d.isCurrent() || !d.readable(item) {
		return "", roles.ErrForbidden
	}
	q := data.DailyDocumentRead{Job: d.job, Binding: d.binding, Scope: orgDigest(d.basis.Scope, d.basis.Epoch, d.item.Key, item)}
	if item == "bank.number" {
		return d.vault.DailyCard(d.ctx, d.Tx, q)
	}
	raw, err := d.vault.DailyDocument(d.ctx, d.Tx, q)
	defer clear(raw)
	return string(raw), err
}

// revealSalary 看以前日期的工资仍要「历史工资」权限。
func (d pageDetail) revealSalary(string) (string, error) {
	if !d.salaryAllowed() {
		return "", roles.ErrForbidden
	}
	q, err := d.payRead()
	if err != nil || q == nil {
		return "", err
	}
	return d.vault.DailySalary(d.ctx, d.Tx, *q)
}
