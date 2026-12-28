// 资料更正使用独立一步审批表单，与入职、合拆及其他异动分开识别。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
)

// profilePayload 保存审批所需的资料类别，敏感内容只经受控引用关联。
type profilePayload struct {
	Attached  bool                  `json:",omitempty"` // 是否须核看正式归单证明
	Field     string                // NAME 或 ID
	Person    int64                 // 已核人员根
	Secret    int64                 // 新值密文
	Proof     int64                 // 独立证明
	Reason    int64                 // 变更原因
	Kind      string                // 证件种类
	Basis     string                // 发起时范围依据
	Profile   string                // 发起时现值摘要
	Subject   string                // 已核自然人键
	Previous  int64                 // 当前资料行
	Expected  int64                 // 当前资料行版本
	Works     []profileWorkBasis    // 全部受影响工作
	Submitter per.ProfileGrant      // 提交时完整授权
	Checks    profileIdentityChecks // 锁内证件与核名证据
	Action    string                // requestName 或 requestIdentity
	Day       string                // 当地业务日
}

// profileWorkBasis 只保留工作、门店、公司和用途截止，不复制资料值。
type profileWorkBasis struct {
	Work    int64      // 在职工作
	Book    int64      // 所属账套
	Company string     // 实际公司
	Object  string     // 门店对象
	Store   string     // 门店稳定键
	Until   *time.Time // 已知使用截止
}

// profileIdentityChecks 只保存服务端核实结论，不能由页面传入。
type profileIdentityChecks struct {
	ProofRef     int64  // 本次证明
	Verified     bool   // 证件及本人已核
	MatchClear   bool   // 查重已排除他人
	DocumentName bool   // 证件姓名已核
	Holder       bool   // 持卡人已核
	EffectiveDay string // 当地生效日
	ValidThrough string // 证件最后有效日
	ExpiryProof  int64  // 过期另行核实凭据
}

// works 还原全部工作，顺序与锁内读取一致。
func (p profilePayload) works() []ProfileWork {
	out := make([]ProfileWork, 0, len(p.Works))
	for _, w := range p.Works {
		out = append(out, ProfileWork{Use: data.ProfileUse{Book: w.Book, Company: w.Company, Work: w.Work, Until: w.Until}, Object: w.Object, Store: w.Store})
	}
	return out
}

// ids 返回本次审批必须覆盖的工作编号。
func (p profilePayload) ids() []int64 {
	out := make([]int64, 0, len(p.Works))
	for _, w := range p.Works {
		out = append(out, w.Work)
	}
	return out
}

// profileEditFields 按申请字段生成最小授权清单，不能夹带手机、银行卡或工资。
func profileEditFields(field string) map[string]string {
	if field == "ID" {
		return map[string]string{"identity.kind": "write", "identity.number": "write", "identity.photo": "write", "changeProof": "original"}
	}
	return map[string]string{"name": "write", "changeProof": "original"}
}

// profileReadFields 终审必须同时看到变更字段、对应原件及独立证明。
func profileReadFields(field string) map[string]string {
	if field == "ID" {
		return map[string]string{"identity.kind": "read", "identity.number": "read", "identity.photo": "original", "changeProof": "original"}
	}
	return map[string]string{"name": "read", "changeProof": "original"}
}
