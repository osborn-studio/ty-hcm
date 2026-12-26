// 判定已有命令或原事务尝试的后续动作，不开启事务，也不签发新命令。
package perstore

import (
	"strings"

	"go-wind-admin/app/admin/service/internal/flow"
)

// commandAction 只在包内指示下一步，零值不放行。
type commandAction uint8

const (
	commandStop        commandAction = iota // 拒绝本次操作，不交付引用。
	commandReplay                           // 按原受理引用加载当前可见结果。
	commandReadPrimary                      // 仅在主库核对原命令、指令及采用回执。
	commandRetry                            // 重新验权并按原键重试整个事务。
)

// commandAttempt 只接收服务端核实的依据，禁止用客户端重试参数推断提交结果。
type commandAttempt struct {
	original          flow.Request // 主库原命令或原尝试的请求，含规范化业务摘要。
	readable          bool         // 当前身份、动作和对象范围已复验通过。
	primaryRef        string       // 主库已核实的原受理引用，查空或未核清时留空。
	commitUnknown     bool         // 提交失联或旧尝试在途，未核清前不允许重投。
	rollbackConfirmed bool         // 已确认原事务完整回滚，不能仅凭错误码置位。
	sqlState          string       // 本次数据库失败的原始状态码，正常回读时留空。
	retries           uint8        // 原键已使用的重试次数，不计首次尝试。
	retryLimit        uint8        // 服务端为本次办理限定的重试次数，零表示禁止重试。
}

// decide 先复验主体与请求，再区分已核结果、只查和允许重试。
func (a commandAttempt) decide(current flow.Request) (commandAction, string, error) {
	// 复用工作流的验权顺序、请求号校验和同键语义比较。
	if err := flow.Replay(a.original, current, a.readable); err != nil {
		return commandStop, "", err
	}
	// 人事唯一索引只覆盖字面前缀，具体动作由服务端构造。
	if action, ok := strings.CutPrefix(current.ActionCode, "PER_"); !ok || action == "" {
		return commandStop, "", flow.ErrInvalid
	}
	// 提交未知和唯一冲突都只查主库，不采信本地残留的回执或回滚信号。
	if a.commitUnknown || a.sqlState == "23505" {
		return commandReadPrimary, "", nil
	}
	// 其余情况由回滚依据和主库回执共同判定。
	return a.resolve()
}

// retryableRollback 取键前和已受理后共用同一重试分类，不能从提交失联推定回滚。
func (a commandAttempt) retryableRollback() bool {
	return a.rollbackConfirmed && !a.commitUnknown && a.primaryRef == "" && a.retries < a.retryLimit &&
		(a.sqlState == "40P01" || a.sqlState == "40001")
}

// resolve 仅在已验权、原请求一致且排除提交失联后调用。
func (a commandAttempt) resolve() (commandAction, string, error) {
	// 确认回滚且不存在矛盾回执时，才检查失败类别及剩余次数。
	if a.rollbackConfirmed && a.primaryRef == "" {
		// 仅死锁或序列化失败允许在限额内从头办理。
		if a.retryableRollback() {
			return commandRetry, "", nil
		}
		// 原事务失败由调用方保留，处置判定禁止继续重试。
		return commandStop, "", flow.ErrState
	}
	// 只有主库引用完整且无相反证据时才返回原结果引用。
	if !a.rollbackConfirmed && a.sqlState == "" && onboardText(a.primaryRef, 128) {
		return commandReplay, a.primaryRef, nil
	}
	// 查空、未确认回滚或证据矛盾都不能推断原命令未生效。
	return commandReadPrimary, "", nil
}
