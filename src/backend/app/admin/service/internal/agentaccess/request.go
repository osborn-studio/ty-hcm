package agentaccess

import "context"

// requestKey 请求编号在上下文里的键，不与其他包冲突。
type requestKey struct{}

// WithRequestID 由 /agent/v1/ 的挂载处放入本次请求的编号。
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestKey{}, id)
}

// RequestID 返回本次请求的编号，写返回和日志时使用。没有编号时返回空文字。
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestKey{}).(string)
	return id
}
