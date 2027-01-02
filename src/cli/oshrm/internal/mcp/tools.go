package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"oshrm/internal/hr"
	"oshrm/internal/reply"
)

// tool 对外公布的一个工具。
type tool struct {
	Name        string         `json:"name"`        // 工具名
	Title       string         `json:"title"`       // 中文名称
	Description string         `json:"description"` // 给 AI 看的说明
	InputSchema map[string]any `json:"inputSchema"` // 参数
	Annotations map[string]any `json:"annotations"` // 只读标记
}

// tools 由查询清单生成，和命令行一一对应。
func tools() []tool {
	out := []tool{}
	for _, q := range hr.Queries {
		out = append(out, tool{Name: q.Tool, Title: q.Title, Description: q.About, InputSchema: schema(q.Paged),
			Annotations: map[string]any{"title": q.Title, "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}})
	}
	return out
}

// schema 参数只有页数，写别的都不接受。
func schema(paged bool) map[string]any {
	fields := map[string]any{}
	if paged {
		fields["page"] = map[string]any{"type": "integer", "minimum": 1, "description": "第几页，默认 1"}
		fields["pageSize"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "每页条数，默认 20"}
	}
	return map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
}

// call 调用一个工具。没有这个工具算协议错误，查询失败算工具结果。
func (s *session) call(ctx context.Context, m message) (map[string]any, *fault) {
	var p struct {
		Name      string          `json:"name"`      // 工具名
		Arguments json.RawMessage `json:"arguments"` // 参数
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return nil, &fault{Code: codeParams, Message: "参数的写法不对"}
	}
	for _, q := range hr.Queries {
		if q.Tool != p.Name {
			continue
		}
		d := s.query(ctx, q, p.Arguments)
		s.note(q.Tool, d)
		// 文字和命令行的输出完全一样。
		content := []map[string]string{{"type": "text", "text": string(d.Encode(false))}}
		return map[string]any{"content": content, "isError": !d.OK}, nil
	}
	return nil, &fault{Code: codeParams, Message: "没有这个工具"}
}

// query 核对页数后查询，取数和命令行是同一段代码。
func (s *session) query(ctx context.Context, q hr.Query, raw json.RawMessage) reply.Document {
	var given map[string]int
	if raw != nil && json.Unmarshal(raw, &given) != nil {
		return reply.Failed(reply.NewFault(reply.Validation, "参数只能是 page 和 pageSize，都要写整数", "请改正参数再查"))
	}
	page, err := q.Page(given)
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	return s.Service.Run(ctx, q, page)
}

// note 记一行日志，不记参数和内容。
func (s *session) note(name string, d reply.Document) {
	result, id := d.Status, reply.Text("")
	if d.Meta != nil {
		id = d.Meta.RequestID
	}
	if d.Error != nil {
		result, id = string(d.Error.Code), d.Error.RequestID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.Log, "%s %s %s %s\n", s.Service.Now().Format(time.RFC3339), name, result, id)
}
