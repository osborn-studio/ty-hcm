// 名单与异动共用的办理范围只从一次完整授权取得，不拼接各角色的局部许可。
package per

import "slices"

// ActionArea 一项已核工作范围，门店不能脱离所属公司和账套。
type ActionArea struct {
	Book    int64  // 业务账套
	Company string // 实际公司
	Store   string // 受影响门店
}

// ActionAuthority 是权限层在企业锁内重验后的单份结果，代理双方和字段用途均已验权。
type ActionAuthority struct {
	Tenant    int64        // 授权企业
	Root      string       // 实际办理人根
	Principal string       // 代理时附被代理人根
	Action    string       // 已授权动作
	Basis     string       // 本次身份绑定、单份授权、委托和版本凭据
	Areas     []ActionArea // 同一授权覆盖的完整范围
	Salary    bool         // 同一授权具备调薪资格
}

// Covers 必须由同一份授权同时覆盖所有实际范围。
func (a ActionAuthority) Covers(tenant int64, action string, areas []ActionArea, salary bool) bool {
	if tenant < 1 || tenant != a.Tenant || a.Action != action || action == "" || salary && !a.Salary {
		return false
	}
	if len(areas) == 0 || !independentPerson(a.Basis) || !independentPerson(a.Root) {
		return false
	}
	// 各范围逐项包含，不能只核数量或只看提交账套。
	covered := make(map[ActionArea]bool, len(a.Areas))
	for _, v := range a.Areas {
		covered[v] = true
	}
	for _, v := range areas {
		if v.Book < 1 || !independentPerson(v.Company) || !independentPerson(v.Store) || !covered[v] {
			return false
		}
	}
	return true
}

// Independent 实际人与被代理人必须都回避，根键已在权限层按别名归一。
func (a ActionAuthority) Independent(excluded []string) bool {
	if !independentPerson(a.Root) || slices.Contains(excluded, a.Root) {
		return false
	}
	// 无委托时不用伪造一个被代理人。
	return a.Principal == "" || independentPerson(a.Principal) && a.Principal != a.Root && !slices.Contains(excluded, a.Principal)
}
