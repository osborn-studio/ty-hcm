// Package startstage 给启动步骤的错误附上固定代号。日志只写代号，不写错误原文。
package startstage

import "errors"

// Stage 是启动步骤的固定代号，含义见 BASELINE.md 的「部署配置」。
type Stage string

const (
	Command   Stage = "COMMAND"    // 命令写错、当前配置不允许，或运维命令没有办成
	DBTarget  Stage = "DB_TARGET"  // 连接串不是本机开发库，或与登记的部署库不符
	DBConnect Stage = "DB_CONNECT" // 连不上数据库，含账号、口令不对和库不存在
	DBMark    Stage = "DB_MARK"    // 库内标记与登记的不同
	DBPool    Stage = "DB_POOL"    // 连接数配置无效或超过上限
	DBSeed    Stage = "DB_SEED"    // 补齐权限点失败，多半是库结构没有装好
	DBStale   Stage = "DB_STALE"   // 库比清除记录旧，像是启用了旧备份
	Config    Stage = "CONFIG"     // 口令传输密钥缺失或长度不对，或收请求的时限写错
	Mode      Stage = "MODE"       // 目录、整合和账套三个开关互相矛盾
	Proxy     Stage = "PROXY"      // 代理网段写错
	Listen    Stage = "LISTEN"     // 监听地址写错、缺少代理网段，或端口被占用
	Server    Stage = "SERVER"     // 其他服务错误，没有写明步骤的都归在这里
)

// stageError 只多带一个代号，原错误的判断和文字都不变。
type stageError struct {
	stage Stage // 失败的步骤
	error       // 原错误
}

// Unwrap 让调用方仍能判断原错误。
func (e *stageError) Unwrap() error { return e.error }

// Mark 给错误附上步骤代号，没有错误时仍返回空。
func Mark(stage Stage, err error) error {
	if err == nil {
		return nil
	}
	return &stageError{stage: stage, error: err}
}

// Of 取出步骤代号，没有写明步骤的归为 SERVER。
func Of(err error) Stage {
	var e *stageError
	if errors.As(err, &e) {
		return e.stage
	}
	return Server
}
