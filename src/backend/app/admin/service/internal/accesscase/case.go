// Package accesscase 仅将服务端核准案例与本次事务已复验的授权行交给统一业务判定。
package accesscase

import (
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// Case 原始正文和身份键只在服务端使用，不直接序列化回页面。
type Case struct {
	TenantID uint32              `json:"tenantId"`           // 企业编号
	BookID   int64               `json:"bookId,string"`      // 独立账套
	ID       string              `json:"id"`                 // 仅本企业本账套唯一的案例编号
	Title    string              `json:"title"`              // 可直接展示的摘要
	ItemID   string              `json:"itemId"`             // 受控目录内唯一事项
	ObjectID string              `json:"objectId"`           // 完整叶对象编号
	Day      string              `json:"day"`                // 业务日期
	State    string              `json:"state,omitempty"`    // 单据状态
	Maker    string              `json:"maker,omitempty"`    // 原经办人的自然人键
	Subject  string              `json:"subject,omitempty"`  // 业务实际归属人
	Text     string              `json:"text,omitempty"`     // 仅通过真实访问鉴权后可返回的合成内容
	Filename string              `json:"filename,omitempty"` // 仅核准下载事项具备文件名
	Flow     string              `json:"flow,omitempty"`     // 要求的流程操作
	Node     string              `json:"node,omitempty"`     // 要求的流程节点
	Fields   map[string][]string `json:"fields,omitempty"`   // 每个字段同时要求的使用目的
}

// Input 只能由服务端在同一授权事务核实，浏览器不提供任何授权事实。
type Input struct {
	Catalog  scopecatalog.Catalog // 经组织与账套核验的目录
	Rows     []scopeproof.Row     // 当前核准人、上限及角色或直授的交集
	Denied   bool                 // 已命中适用的明确拒绝
	Person   string               // 实际核验的目标自然人键
	MemberID int64                // 已核验企业成员关系
	At       time.Time            // 授权核验时刻
}

// state 旧无状态事项沿用原目录的固定状态。
func (c Case) state() string {
	if c.State == "" {
		return "STATELESS"
	}
	return c.State
}

// View 列表和模拟不呈现正文、文件名、经办人、归属人或核准字段值。
func (c Case) View() *api.AccessCase {
	return &api.AccessCase{Id: c.ID, ItemId: c.ItemID, ObjectId: c.ObjectID, Title: c.Title, Day: c.Day, State: c.state(), Download: c.Filename != ""}
}

// Origin 角色与个人直接授权分别使用原角色编号或原始直授编号。
func Origin(r scopeproof.Row) *api.AccessOrigin {
	out := &api.AccessOrigin{ItemId: r.ItemID, ObjectId: r.ObjectID, Until: r.Until.UTC().Format(time.RFC3339Nano)}
	switch {
	case r.DirectID > 0 && r.RoleID == 0 && r.GrantID == 0:
		out.Source, out.SourceId, out.Label = "DIRECT", r.DirectID, "个人直接授权"
	case r.RoleID > 0 && r.DirectID == 0:
		out.Source, out.SourceId, out.Label = "ROLE", r.RoleID, r.RoleName
	default:
		return nil
	}
	return out
}
