// 人事链路的白名单安全日志：每个动作只写时间、级别、随机追踪号、已登记的动作和结果码。
package perlog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// 固定安全错误不含任何输入、异常或采集器的原值，调用方收到后必须拒绝放行。
var (
	// errContext 表示上下文为空，无法承载追踪号。
	errContext = errors.New("追踪上下文无效，拒绝开始")
	// errAction 表示动作不在静态许可表内。
	errAction = errors.New("动作未登记，拒绝开始")
	// errResult 表示结果码不在许可范围内。
	errResult = errors.New("结果码未登记，拒绝记录")
	// errCase 表示原单编号不是有效数字。
	errCase = errors.New("原单编号无效，拒绝记录")
	// errNoTrace 表示追踪尚未成功建立。
	errNoTrace = errors.New("追踪号缺失，拒绝记录")
	// errSink 表示受控采集器报错、短写或异常，记录未被接收。
	errSink = errors.New("记录未被受控采集器接收")
)

// trace 是一次受控动作在上下文中携带的追踪信息，只含随机追踪号和已登记的动作名。
type trace struct {
	id     string // 密码学随机源生成的追踪号
	action string // Begin 时已核验的登记动作名
}

// traceKey 是追踪信息在上下文中的键类型，避免与其他包的键冲突。
type traceKey struct{}

// Begin 为独立入口建立随机追踪号，内部调用沿用已登记的入口动作和追踪号。
// 上下文、动作、随机源或采集器任一不满足时返回固定安全错误，调用方必须拒绝放行。
func Begin(ctx context.Context, action string) (context.Context, error) {
	// 空上下文无法承载追踪号，直接拒绝。
	if ctx == nil {
		return ctx, errContext
	}
	// 动作必须命中静态许可表，自由文本不能进入采集器。
	if !allowed(action) {
		return ctx, errAction
	}
	// 只有服务端建立的上下文才可复用。每次依赖调用仍须先写 START。
	if _, ok := lookup(ctx); ok {
		return ctx, Record(ctx, resultStart, nil)
	}
	// 建号和首行写入中的任何异常都只收敛为固定安全错误。
	current := trace{action: action}
	if err := guard(func() error { return start(&current) }); err != nil {
		return ctx, err
	}
	// 只有首行被受控采集器接收后，才把追踪号和动作交给后续调用。
	return context.WithValue(ctx, traceKey{}, current), nil
}

// start 生成随机追踪号并写出首行 START，失败时追踪号作废。
func start(current *trace) error {
	// 追踪号只来自密码学随机源，失败也不改用其他来源。
	// 十六进制避免随机号本身拼出薪酬等敏感标记，保留 160 位随机性。
	var random [20]byte
	if _, err := rand.Read(random[:]); err != nil {
		return errSink
	}
	current.id = hex.EncodeToString(random[:])
	// 首行是普通记录，不带分类原因和位置栈。
	return emit(classify(*current, resultStart, nil))
}

// Trace 返回上下文中的随机追踪号，未开始或开始失败时返回空串。
func Trace(ctx context.Context) string {
	// 只认本包写入的追踪值。
	current, _ := lookup(ctx)
	return current.id
}

// lookup 取出上下文中由本包写入的追踪值。
func lookup(ctx context.Context) (trace, bool) {
	// 空上下文无法取值，按未开始处理。
	if ctx == nil {
		return trace{}, false
	}
	// 类型断言失败说明该值不是本包建立的追踪。
	current, ok := ctx.Value(traceKey{}).(trace)
	return current, ok
}

// Record 按已建立的追踪写出一条白名单结果记录。
// 结果码未登记或没有追踪号时拒绝且不写入；失败结果或带异常时记为 error，并附分类原因及安全位置栈。
func Record(ctx context.Context, result string, cause error) error {
	return write(ctx, result, 0, cause)
}

// RecordCase 在白名单结果上只多带一个原单内部编号，供办理中断后找到单据。编号无效时拒绝且不写入。
func RecordCase(ctx context.Context, result string, id int64, cause error) error {
	if id <= 0 {
		return errCase
	}
	return write(ctx, result, id, cause)
}

// write 核对结果码和追踪号后写出一条记录，原单编号为零时不出现。
func write(ctx context.Context, result string, id int64, cause error) error {
	// 结果码先过许可表，自由文本即使带着追踪号也不能写入。
	if !allowedResult(result) {
		return errResult
	}
	// 未开始的追踪没有追踪号，不得绕过白名单。
	current, ok := lookup(ctx)
	if !ok {
		return errNoTrace
	}
	// 归类、编码和写入中的任何异常都只收敛为固定安全错误。
	return guard(func() error {
		e := classify(current, result, cause)
		e.Case = id
		return emit(e)
	})
}
