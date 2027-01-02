// 人事安全日志的封闭字段、结果码许可范围及分类规则，任何原值都不进入记录。
package perlog

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// ErrPanic 表示已被边界捕获的崩溃，保留实际 HTTP 状态，永不附带原值。
var ErrPanic = errors.New("受控异常中断")

// 记录只有两种级别：首行和普通结果为 info，失败结果和异常为 error。
const (
	levelInfo  = "info"
	levelError = "error"
)

// 结果码和分类原因共用的封闭集合，分类原因只能取其中的失败类别。
const (
	resultStart   = "START"
	resultOK      = "OK"
	resultRetry   = "RETRY"
	resultRefused = "REFUSED"
	resultFailed  = "FAILED"
	resultPanic   = "PANIC"
	resultTimeout = "TIMEOUT"
)

// timeLayout 是记录时间格式：带时区的 RFC3339，固定到毫秒。
const timeLayout = "2006-01-02T15:04:05.000Z07:00"

// plainResults 是不表示失败的普通结果码。
var plainResults = map[string]struct{}{resultStart: {}, resultOK: {}, resultRetry: {}}

// failedResults 是本身就表示失败的结果码。
var failedResults = map[string]struct{}{
	resultRefused: {}, resultFailed: {}, resultPanic: {}, resultTimeout: {},
}

// entry 是封闭的白名单记录，字段固定，禁止增减或改作承载自由文本。原单编号只能是数字。
type entry struct {
	Time    string   `json:"time"`             // 记录时间
	Level   string   `json:"level"`            // 级别
	TraceID string   `json:"traceId"`          // 随机追踪号
	Action  string   `json:"action"`           // 已登记的动作名
	Result  string   `json:"result"`           // 已登记的结果码
	Reason  *string  `json:"reason,omitempty"` // 已许可的分类原因，仅异常记录出现
	Case    int64    `json:"case,omitempty"`   // 原单内部编号，仅办理中断时出现，供定位单据
	Stack   []string `json:"stack,omitempty"`  // 无参安全位置栈，仅异常记录出现
}

// allowedResult 判定结果码是否在许可范围内：普通结果、失败结果，或 100～599 的 HTTP 三位状态码。
func allowedResult(result string) bool {
	// 普通结果只认固定名单。
	if _, ok := plainResults[result]; ok {
		return true
	}
	// 其余只认命名失败结果和合法状态码。
	_, named := failedResults[result]
	return named || httpStatus(result) != 0
}

// httpStatus 把结果码解析成 HTTP 状态值，不是 100～599 的三位状态码时返回 0。
func httpStatus(result string) int {
	// 只接受恰好三位十进制数字，不接受符号、空白、下划线或其他进制。
	code, err := strconv.ParseUint(result, 10, 16)
	if err != nil || len(result) != 3 || code < 100 || code > 599 {
		return 0
	}
	return int(code)
}

// failed 判定结果码本身是否表示失败：命名失败结果，或 HTTP 状态码不小于 400。
func failed(result string) bool {
	// 命名失败结果命中即为失败。
	if _, ok := failedResults[result]; ok {
		return true
	}
	// 状态码只看数值，其余结果在这里都不算失败。
	return httpStatus(result) >= 400
}

// classify 把追踪、结果码和异常归类成一条白名单记录。
// 失败结果或带异常时记为 error，并附已许可的分类原因及无参安全位置栈，其余记为 info。
func classify(current trace, result string, cause error) entry {
	// 封闭字段只来自当前时间、随机追踪号和已核验的动作、结果码。
	e := entry{Time: time.Now().Format(timeLayout), Level: levelInfo, Result: result}
	e.TraceID, e.Action = current.id, current.action
	// 普通记录不带分类原因和位置栈。
	if cause == nil && !failed(result) {
		return e
	}
	// 异常记录只追加分类原因和安全位置栈，不含任何原值。
	reason, stack := reasonFor(result, cause), safeStack()
	// 调用方位置全部不符合安全形态时，保留本包采集位置，保证异常记录可定位。
	if len(stack) == 0 {
		stack = []string{selfSpot}
	}
	e.Level, e.Reason, e.Stack = levelError, &reason, stack
	return e
}

// reasonFor 从已许可的失败类别中选出分类原因，不读取任何错误文本。
func reasonFor(result string, cause error) string {
	// 崩溃是调用方确认的事实，优先沿用显式类别。
	if result == resultPanic || errors.Is(cause, ErrPanic) {
		return resultPanic
	}
	// 结果为超时、异常链含超时，或状态码 408、504，都归入 TIMEOUT 以便区分超时。
	if result == resultTimeout || result == "408" || result == "504" || isTimeout(cause) {
		return resultTimeout
	}
	// 拒绝沿用显式类别，HTTP 4xx 默认也归为拒绝。
	if result == resultRefused || (httpStatus(result) >= 400 && httpStatus(result) < 500) {
		return resultRefused
	}
	// 其余失败一律归为 FAILED。
	return resultFailed
}

// timeoutMarker 是上下文及网络错误共用的超时标记接口。
type timeoutMarker interface {
	// Timeout 报告错误是否由超时引起。
	Timeout() bool
}

// isTimeout 判定异常链是否表示超时，只读取类别标记。
func isTimeout(cause error) bool {
	// 上下文超时哨兵可能位于包装或合并链的任意一层。
	if errors.Is(cause, context.DeadlineExceeded) {
		return true
	}
	// 网络和 I/O 超时通过 Timeout 标记识别，未命中或空异常都返回 false。
	var marker timeoutMarker
	return errors.As(cause, &marker) && marker.Timeout()
}
