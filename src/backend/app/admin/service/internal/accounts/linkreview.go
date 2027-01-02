// 选账版里账号和人员的关联、换人都要另一位管理员核对。收口放在预览、确认和用户编辑共用的核对步骤，新增入口也绕不过去。
package accounts

import (
	"errors"
	"strconv"

	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// ErrLinkReview 一位管理员不能独自办成关联或换人。
var ErrLinkReview = errors.New("账号和员工的对应须由另一位管理员核对")

// reviewLink 首任管理员对上自己的情形已在前一步放行，这里只再放行没有第二个人可以核对的首次对应。
func (x session) reviewLink(p *pending, windows []continuity.Window) error {
	linking := p.Input.Action == "BIND" || p.Input.Action == "REBIND"
	// 不选账的旧运行方式没有花名册和核对流程，保持原样。已经两人核对过的直接办理。
	if !linking || !x.actor.SelectionEnabled || p.Review != nil {
		return nil
	}
	alone, err := x.soleManager(p, windows)
	if err != nil {
		return err
	}
	if !alone {
		return ErrLinkReview
	}
	return nil
}

// soleManager 授权目录由部署人员维护，已登记的账号和人员可视为另一个人的确认。换人、开户同时关联和给自己关联都不适用。
func (x session) soleManager(p *pending, windows []continuity.Window) (bool, error) {
	if p.Input.Action != "BIND" || p.Created || p.Input.ID == x.actor.UserID {
		return false, nil
	}
	cat, err := scopecatalog.Load(x.actor.TenantID, x.actor.BookID)
	// 受控目录损坏时不能信任其中的部分数据。
	if err != nil {
		return false, ErrDirectory
	}
	if p.Person.PersonKey == "" || cat.ManagerKey(p.Input.ID) != p.Person.PersonKey {
		return false, nil
	}
	// 还有别的管理员可以核对时，例外自动关闭。
	other, err := x.otherManager(p.Input.ID, windows, cat)
	if err != nil || other {
		return false, err
	}
	return x.firstPerson(p, cat)
}

// otherManager 除经办人和目标账号外，本账套此刻是否还有身份已知的管理员。
func (x session) otherManager(target uint32, windows []continuity.Window, cat scopecatalog.Catalog) (bool, error) {
	key := strconv.FormatInt(x.actor.BookID, 10)
	var ids []int64
	for _, w := range windows {
		// 时间线以核验时刻为起点，尚未生效的管理员现在还不能核对。
		if w.Scope != key || w.TenantID != x.actor.TenantID || !w.Start.Equal(x.snapshot.Now) || w.UserID == x.actor.UserID || w.UserID == target {
			continue
		}
		if cat.ManagerKey(w.UserID) != "" {
			return true, nil
		}
		ids = append(ids, int64(w.UserID))
	}
	if len(ids) == 0 {
		return false, nil
	}
	// 目录没有登记但已经对上人的管理员，身份同样已知。
	return x.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDIn(ids...), hcmpersonbinding.EndedAtIsNil()).Exist(x.ctx)
}

// firstPerson 例外只能办一次：账号从未对过人，这个人现在也没有对上别的账号，合并前的旧标识一并核对。
func (x session) firstPerson(p *pending, cat scopecatalog.Catalog) (bool, error) {
	aliases, err := perstore.PersonnelAliases(x.ctx, x.tx, int64(x.actor.TenantID))
	if err != nil {
		return false, err
	}
	group := perstore.PersonGroup(p.Person.PersonKey, aliases)
	// 同一个人在目录里登记了两个账号时，不能借例外再得到一个管理身份。
	for _, m := range cat.Managers {
		if m.UserID != p.Input.ID && perstore.PolicyPerson(m.PersonKey, aliases) == group[0] {
			return false, nil
		}
	}
	used, err := x.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.Or(hcmpersonbinding.UserID(int64(p.Input.ID)),
		hcmpersonbinding.And(hcmpersonbinding.PersonKeyIn(group...), hcmpersonbinding.EndedAtIsNil()))).Exist(x.ctx)
	return !used, err
}
