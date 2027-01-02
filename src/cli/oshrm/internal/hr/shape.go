package hr

import (
	"encoding/json"
	"errors"

	"oshrm/internal/reply"
)

// 下面的类型就是对外的字段清单。没有列出的字段，后端给了也不会输出。

// Me 本人资料，和网页「我的资料」一致，但不含工号。
type Me struct {
	Linked bool       `json:"linked"` // 账号有没有对应的员工档案
	Name   reply.Text `json:"name"`   // 本人姓名
	Jobs   []Job      `json:"jobs"`   // 今天有效的工作，每家公司一份
}

// Job 一家公司的一份工作。
type Job struct {
	Company    reply.Text `json:"company"`    // 公司
	Department reply.Text `json:"department"` // 部门，可能为空
	Store      reply.Text `json:"store"`      // 门店
	Position   reply.Text `json:"position"`   // 岗位
	Supervisor reply.Text `json:"supervisor"` // 直属上级姓名，可能为空
	Relation   reply.Text `json:"relation"`   // 用工类型
	Status     reply.Text `json:"status"`     // 员工状态
	HiredOn    reply.Text `json:"hiredOn"`    // 入职日期
}

// Todo 本人的一件待办，不含单据内容。
type Todo struct {
	Title          reply.Text `json:"title"`          // 标题
	Kind           reply.Text `json:"kind"`           // 事项类型
	RequiredAction reply.Text `json:"requiredAction"` // 要我做什么
	Store          reply.Text `json:"store"`          // 门店
	SubmittedAt    reply.Text `json:"submittedAt"`    // 提交时间
	Waiting        reply.Text `json:"waiting"`        // 现在等谁
	URL            string     `json:"url,omitempty"`  // 去哪里办，由本程序拼出
}

// todoRow 后端给的待办，只多一个站内路径。
type todoRow struct {
	Todo
	Path reply.Text `json:"path"` // 站内路径
}

// Org 一个组织。
type Org struct {
	ID       int64      `json:"id"`       // 组织编号，用来对上下级
	ParentID *int64     `json:"parentId"` // 上级编号，没有或无权看到时为空
	Name     reply.Text `json:"name"`     // 名称
	Kind     reply.Text `json:"kind"`     // 类型
	Enabled  bool       `json:"enabled"`  // 是否启用
}

// Position 一个岗位。
type Position struct {
	Name    reply.Text `json:"name"`    // 名称
	Code    reply.Text `json:"code"`    // 岗位编号，不是员工编号
	Org     reply.Text `json:"org"`     // 所属组织
	Enabled bool       `json:"enabled"` // 是否启用
}

// decodeMe 解析本人资料，没有工作时给空列表。
func decodeMe(data []byte, _ string) (any, error) {
	var me *Me
	if err := json.Unmarshal(data, &me); err != nil {
		return nil, err
	}
	// 没有内容时不能当成没有档案。
	if me == nil {
		return nil, errors.New("没有内容")
	}
	if me.Jobs == nil {
		me.Jobs = []Job{}
	}
	return *me, nil
}

// decodeTodos 解析待办，办理地址一律由站内路径拼出，后端直接给的网址不采用。
func decodeTodos(data []byte, server string) (any, error) {
	list, err := decodeRows[todoRow](data, server)
	if err != nil {
		return nil, err
	}
	out := []Todo{}
	for _, row := range list.([]todoRow) {
		row.URL = link(server, row.Path)
		out = append(out, row.Todo)
	}
	return out, nil
}
