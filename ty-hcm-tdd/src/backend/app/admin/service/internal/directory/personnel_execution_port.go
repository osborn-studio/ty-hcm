// 服务端在受控装配时传入处理方，外部请求不能指定执行主体或伪造回执。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// EntryFacts 只有服务核查的永久失效证据允许终止。
type EntryFacts struct {
	Service   bool   // 已核对服务身份与作用域
	Arrived   bool   // 到岗条件有效
	Permanent bool   // 到岗资格永久失效
	Evidence  string // 可回查的权威依据
}

// EntryCall 投递与按原号查询共用原始身份。
type EntryCall struct {
	Identity   flow.Effect // 指令原号和内容摘要
	Attempt    int32       // 原投递代次
	Mode       string      // 派发、查询或封止
	RevisionID int64       // 已选账套的受理修订
}

// EntryProcessor 外部未知结果不得变成新的派发，本地写入须使用传入的事务。
type EntryProcessor interface {
	Inspect(context.Context, *ent.Tx, EntryCall) (EntryFacts, error)
	Handle(context.Context, *ent.Tx, EntryCall) (flow.Receipt, error)
}

// entryProcessorKey 只在进程内赋值。
type entryProcessorKey struct{}

// WithEntryProcessor 服务装配时提供核准处理方，未接入时保持受阻。
func WithEntryProcessor(ctx context.Context, p EntryProcessor) context.Context {
	return context.WithValue(ctx, entryProcessorKey{}, p)
}
