// 只供原平台授权服务内部接入，HTTP 不能提交这些核准字段。
package allocation

import (
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"time"
)

// SourceRequest 双人对同一原件、同一人员绑定和同一核准内容分别签办。
type SourceRequest struct {
	Kind         string              // 原授权表类别
	Row, Version int64               // 原授权主键和期望版本
	User         uint32              // 受让账号，受托方
	Binding      int64               // 原授权绑定
	Key          string              // 发起与复核共用的稳定申请号
	Evidence     grantbasis.Evidence // 明示工作清单或独立依据
}

// GrantParty 同一企业内核准的账号和人员关联。
type GrantParty struct {
	User    uint32 // 平台账号
	Binding int64  // 核准时绑定
}

// DelegationFact 仅接收已核准的事实，首次没有前件，换版和撤销必须指定前件版本。
type DelegationFact struct {
	Key                 string              // 原批准流程的请求号
	Principal, Delegate GrantParty          // 委托双方
	Business, Node      string              // 委托事项、节点
	Scope               []string            // 明确对象
	From, Until         time.Time           // 半开授权时段
	Source, Edition     string              // 批准来源及版本
	Approval            string              // 受控委托批准引用
	Prior, Version      int64               // 前件及期望版本
	WithdrawAt          time.Time           // 预约撤回时刻，零值立即生效
	Withdraw            bool                // 只撤回，不建新行
	Evidence            grantbasis.Evidence // 受托方的核准来源
}
