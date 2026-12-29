// 原件核看只认当前登录人和一条完整授权来源。字段来自锁内核验，不从下载参数补权限。
package per

import (
	"encoding/hex"
	"strings"
	"time"
)

// ViewRoute 定位当前职责和单据，不把经办、核对和审批混用。
type ViewRoute struct {
	Tenant     int64  // 企业
	Book       int64  // 账套
	User       int64  // 登录人
	Binding    int64  // 当前绑定
	Case       int64  // 原单
	Revision   int64  // 冻结或当前修订
	OwnerEpoch int64  // 经办代次
	Task       int64  // 审批任务
	Step       int32  // 当前批准步骤
	Pool       int64  // 唯一候选池行
	Generation int32  // 任务或核对代次
	Review     int64  // 同名核对事项
	Purpose    string // 职责用途
}

// Valid 不允许普通预览携带审批依据，绑定或修订缺失时拒绝。
func (r ViewRoute) Valid() bool {
	if r.Tenant <= 0 || r.Book <= 0 || r.User <= 0 || r.Binding <= 0 || r.Case <= 0 || r.Revision <= 0 || r.OwnerEpoch < 0 {
		return false
	}
	return r.forPurpose()
}

// forPurpose 按单一职责验证当前任务或核对的定位。
func (r ViewRoute) forPurpose() bool {
	switch r.Purpose {
	case "APPROVAL":
		return r.Task > 0 && r.Step > 0 && r.hasPool() && r.Review == 0 && r.OwnerEpoch > 0
	case "NAME", "CARD":
		return r.Task == 0 && r.Step == 0 && r.Review > 0 && r.hasPool()
	case "OWNER", "VERIFY", "DETAIL", "PREVIEW", "SELF":
		return (r.Purpose != "OWNER" || r.OwnerEpoch > 0) && r.ordinary()
	}
	return false
}

// hasPool 必须精确到同一代的一行候选来源。
func (r ViewRoute) hasPool() bool {
	return r.Pool > 0 && r.Generation > 0
}

// ordinary 普通查阅不指定任务和候选池。
func (r ViewRoute) ordinary() bool {
	return r.Task == 0 && r.Step == 0 && r.Review == 0 && r.Pool == 0 && r.Generation == 0
}

// ViewGrant 本次范围、直接或代理来源以及双方资格版本必须能独立覆盖全部必看件。
type ViewGrant struct {
	Route                  ViewRoute // 可信会话和目标
	Member                 int64     // 实际人当前成员
	Qualification          int64     // 实际人资格版，撤回再授权也须升版
	Source                 string    // 直接授权证明或委托原行和版本
	Scope                  string    // 本次授权范围摘要
	Allowed                bool      // 全部字段及动作均已独立核权并通过回避
	Delegated              bool      // 是否委托
	Principal              int64     // 被代理成员
	PrincipalBinding       int64     // 被代理人绑定
	PrincipalQualification int64     // 被代理人资格版
	Group                  string    // 同名核对的候选全集摘要
	Until                  time.Time // 本来源最早绝对截止，零表示没有已知截止
}

// Valid 禁止缺代理依据或混用其他职责授权，换绑定时不沿用旧资格。
func (g ViewGrant) Valid(route ViewRoute) bool {
	if !route.Valid() || route != g.Route || !g.Allowed || g.Member <= 0 || g.Qualification <= 0 ||
		strings.TrimSpace(g.Source) == "" || !viewDigest(g.Scope) || (!g.Until.IsZero() && !time.Now().UTC().Before(g.Until)) {
		return false
	}
	if route.Purpose == "NAME" && !viewDigest(g.Group) || route.Purpose != "NAME" && g.Group != "" {
		return false
	}
	return g.principalValid()
}

// principalValid 委托要核原人及代理人，直接办理不附委托依据。
func (g ViewGrant) principalValid() bool {
	if g.Delegated {
		return g.Principal > 0 && g.Principal != g.Member && g.PrincipalBinding > 0 && g.PrincipalBinding != g.Route.Binding && g.PrincipalQualification > 0
	}
	return g.Principal == 0 && g.PrincipalBinding == 0 && g.PrincipalQualification == 0
}

// viewDigest 仅接收规范化的小写摘要。
func viewDigest(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ViewRequest 原件必须与请求的文件版本完全相同。
type ViewRequest struct {
	Route   ViewRoute // 当前职责
	Asset   int64     // 单人原件
	Edition int64     // 原件版
}

// Valid 核看、传输与回执必须精确到同一份文件的同一版本。
func (q ViewRequest) Valid() bool {
	return q.Route.Valid() && q.Asset > 0 && q.Edition > 0
}

// ViewTicket 查阅键只用于关联展示回执，不能当作授权。
type ViewTicket struct {
	Request ViewRequest // 同一修订、任务和原件
	ReadKey string      `json:"-"` // 每次查看独立随机键
}

// ViewContent 仅用于仓储和内部传输方交接，接收方须负责清空正文。
type ViewContent struct {
	Ticket    ViewTicket `json:"-"` // 交付完成后才能出具
	Bytes     []byte     `json:"-"` // 已由 0019 验读
	Extension string     `json:"-"` // 归单时已规范化的扩展名，不取上传文件名
}
