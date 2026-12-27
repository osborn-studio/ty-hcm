// 本人填写及代录共用当前原单可写项，以锁内版本为准。
package per

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/policy"
)

// FillStep 原单当前填写版本，由服务端从本人绑定和退补依据构造。
type FillStep struct {
	Subject   string            // 本人当前根
	Mode      string            // 本人或代录
	Stage     string            // 原单办理步骤
	Revision  int64             // 本次修订
	Version   int64             // 原单版本
	Epoch     int64             // 填写代
	Allowed   []string          // 当前准填的叶子
	Requested map[string]string // 逐项解封的补交原因
	ReadOnly  []string          // 须另确认的在用只读字段
}

// FillSubmission 本人提交的版本及真实性声明，已交字段按本次实际有效引用复核。
type FillSubmission struct {
	Actor     string   // 会话的当前本人
	Revision  int64    // 原单修订
	Version   int64    // 开页时单据版本
	Epoch     int64    // 开页时填写代
	Truth     bool     // 本人真实性声明
	Provided  []string // 当前所需项已提交的最新版本
	Confirmed []string // 已逐一认可的在用资料
}

// Valid 被退字段和在用字段不得交叉。每个补交字段都有单独原因。
func (s FillStep) Valid() bool {
	if s.Revision <= 0 || s.Version <= 0 || s.Epoch <= 0 || !independentPerson(s.Subject) || !slices.Contains([]string{"SELF", "PROXY"}, s.Mode) {
		return false
	}
	if !validFields(s.Allowed, s.ReadOnly) || len(s.Allowed)+len(s.ReadOnly) == 0 {
		return false
	}
	if s.Stage != "SUPPLEMENT" {
		return len(s.Requested) == 0 && (s.Stage == "FILL" || s.Mode == "PROXY" && (s.Stage == "VERIFY" || s.Stage == "RETURNED"))
	}
	// 补交要逐项说明，只有只读项时允许只确认。
	if len(s.Requested) != len(s.Allowed) {
		return false
	}
	for _, k := range s.Allowed {
		if !entryText(strings.TrimSpace(s.Requested[k]), 500) {
			return false
		}
	}
	return true
}

// validFields 沿用现有资料矩阵界定填写叶子，拒绝重复项与内部资料。
func validFields(sets ...[]string) bool {
	seen := map[string]bool{}
	for _, set := range sets {
		for _, k := range set {
			if seen[k] || fieldLimits[k].edit != "proxyFill" || fieldLimits[k].viewers&personal == 0 {
				return false
			}
			seen[k] = true
		}
	}
	return true
}

// EntryRight 由当前主体、门店和步骤解析出同一份授权与完整的生效矩阵。
type EntryRight struct {
	Request policy.Request // 当前办理动作
	Grants  []policy.Grant // 仍有效的实际授权
	Access  FieldAccess    // 真实资料及读写范围
	Matrix  FieldMatrix    // 当前适用资料版
}

// CanEdit 以真实资料掩码、当前步骤以及获权动作核实，不能用其他角色的权限拼接。
func (s FillStep) CanEdit(right EntryRight) bool {
	req, a := right.Request, right.Access
	if !s.Valid() || req.State != s.Stage || a.Subject != s.Subject {
		return false
	}
	if s.Mode == "SELF" && req.Action != "selfFill" || s.Mode == "PROXY" && req.Action != "proxyFill" {
		return false
	}
	a.Fillable = s.Allowed
	return a.AllowsVersion(req, right.Grants, right.Matrix)
}

// Accept 补交须逐项完成，在用资料只能确认。本人提交后必须由外层切换步骤和填写代。
func (s FillStep) Accept(q FillSubmission) bool {
	if !s.Valid() || s.Mode != "SELF" || q.Actor != s.Subject || !q.Truth || q.Revision != s.Revision || q.Version != s.Version || q.Epoch != s.Epoch {
		return false
	}
	return sameEntryFields(s.Allowed, q.Provided) && sameEntryFields(s.ReadOnly, q.Confirmed)
}

// sameEntryFields 集合比较不改变已签署的原顺序。
func sameEntryFields(want, got []string) bool {
	if !validFields(got) || len(want) != len(got) {
		return false
	}
	for _, k := range want {
		if !slices.Contains(got, k) {
			return false
		}
	}
	return true
}
