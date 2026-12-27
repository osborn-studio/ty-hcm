// Package policy 只负责对服务端已核实的身份、授权与业务对象作判定。
package policy

import (
	"slices"
	"time"
)

// Request 是一笔不可拆分的业务请求。禁止直接信任浏览器传入的归属。
type Request struct {
	Tenant  int64             // 企业
	Book    int64             // 账套
	Member  int64             // 成员
	At      time.Time         // 当前授权时刻
	Date    string            // 历史业务日
	Action  string            // 原子动作
	Menu    string            // 菜单标识
	Node    string            // 审批节点
	Flow    string            // 流程操作
	State   string            // 单据状态
	Fields  map[string]string // 字段用途
	Objects []string          // 整笔请求涉及的对象
	Group   string            // 工资组
	Actor   string            // 办理人自然人键
	Maker   string            // 原经办人自然人键
}

// Grant 只承载一条授权修订与同一分配的有效范围。
type Grant struct {
	Tenant  int64               // 企业
	Book    int64               // 账套
	Member  int64               // 成员
	From    time.Time           // 含起点
	Until   time.Time           // 不含终点，已经和撤销时间取最小值
	First   string              // 起始业务日
	Last    string              // 结束业务日
	Enabled bool                // 菜单已授予
	Deny    bool                // 显式拒绝
	Menu    string              // 入口
	Action  string              // 功能
	Node    string              // 限定节点
	Flow    string              // 流程操作
	Fields  map[string][]string // 各字段允许或拒绝的用途
	State   []string            // 生效状态
	Ceiling []string            // 已展开的角色上限
	Objects []string            // 此分配的实际对象
	Groups  []string            // 可选工资组限定
}

// Allows 只返回统一决策的允许状态，完整原因与来源由 Decide 提供。
func Allows(r Request, grants []Grant) bool {
	// 真实访问与授权模拟共用同一决策，避免判定口径分叉。
	return Decide(r, grants).Allowed
}

// CoversCapability 仅判断单份授权能否展示一个目录动作。调用方先排除显式拒绝，实际办理仍用 Decide。
func (g Grant) CoversCapability(r Request) bool {
	return r.Actor != "" && r.Maker == "" && len(r.Objects) == 1 && validScope(r) && !g.Deny && g.matches(r) && g.covers(r)
}

// valid 有实际流程的复核请求必须另验经办人，禁止未指定经办人和同人自审。
func valid(r Request) bool {
	if r.Flow != "" && r.Flow != "submit" && r.Flow != "withdraw" {
		if r.Actor == "" || r.Maker == "" || r.Actor == r.Maker {
			return false
		}
	}
	return validScope(r)
}

// validScope 目录展示、核准和实际办理共用选账、对象、业务日和时刻校验。
func validScope(r Request) bool {
	if r.Tenant < 1 || r.Book < 1 || r.Member < 1 || r.Menu == "" || r.Action == "" || len(r.Objects) == 0 || slices.Contains(r.Objects, "") {
		return false
	}
	_, err := time.Parse(time.DateOnly, r.Date)
	return err == nil && !r.At.IsZero()
}

// 授权时间与业务日期独立核对。
func (g Grant) matches(r Request) bool {
	if g.Tenant != r.Tenant || g.Book != r.Book || g.Member != r.Member || g.Menu != r.Menu || g.Action != r.Action {
		return false
	}
	if r.At.Before(g.From) || !r.At.Before(g.Until) || r.Date < g.First || r.Date > g.Last {
		return false
	}
	if len(g.Groups) > 0 && !slices.Contains(g.Groups, r.Group) {
		return false
	}
	return slices.Contains(g.State, r.State) && g.Flow == r.Flow && (g.Node == "" || g.Node == r.Node)
}

// 仅在同一授权内核对每个字段和完整对象集合。
func (g Grant) covers(r Request) bool {
	if !g.Enabled {
		return false
	}
	for _, key := range r.Objects {
		if !slices.Contains(g.Ceiling, key) || !slices.Contains(g.Objects, key) {
			return false
		}
	}
	// 字段能力不足时整笔拒绝。
	for key, use := range r.Fields {
		if !slices.Contains(g.Fields[key], use) {
			return false
		}
	}
	return true
}

// 角色拒绝按上限生效，不能因未配置个人范围而跳过。
func (g Grant) denies(r Request) bool {
	for _, key := range r.Objects {
		if !slices.Contains(g.Ceiling, key) {
			continue
		}
		if len(g.Fields) == 0 {
			return true
		}
		// 只拒绝命中用途的字段。
		for k, use := range r.Fields {
			if slices.Contains(g.Fields[k], use) {
				return true
			}
		}
	}
	return false
}
