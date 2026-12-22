// 原请求已命中时重验读取权，不重新执行原业务动作。
package flow

// Request 请求键及其规范化摘要，由服务端构造。
type Request struct {
	TenantID   uint32 // 企业。
	BookID     int64  // 业务账套。
	ActorKey   string // 账号及当次人员关联组成的主体键。
	ActionCode string // 原动作。
	ObjectKey  string // 原对象。
	RequestKey string // 可见 ASCII 请求标识。
	Digest     string // 原请求掩码、输入及修订的摘要。
}

// valid 核实原请求关联条件及摘要格式。
func (r Request) valid() bool {
	// 工作流请求要求有效企业账套。
	if r.TenantID == 0 || r.BookID <= 0 || !present(r.ActorKey, 128) || !present(r.ActionCode, 64) || !present(r.ObjectKey, 128) {
		return false
	}
	// 核验请求标识，避免空白及不可见字符。
	if len(r.RequestKey) == 0 || len(r.RequestKey) > 128 || !validDigest(r.Digest) {
		return false
	}
	// 严格按字节限制可见字符。
	for _, ch := range r.RequestKey {
		// 不接收空格或控制符。
		if ch < '!' || ch > '~' {
			return false
		}
	}
	return true
}

// Replay 只核对已查到的请求。异键业务仍由仓储的修订和业务唯一键防重。
func Replay(saved, current Request, readable bool) error {
	// 当前身份与旧身份相同且仍可查看结果后，才允许比较原操作。
	if !readable || saved.TenantID != current.TenantID || saved.BookID != current.BookID || saved.ActorKey != current.ActorKey {
		return ErrForbidden
	}
	// 对缺失依据或无效请求键拒绝回放。
	if !current.valid() || !saved.valid() {
		return ErrInvalid
	}
	// 同一主体、对象、请求及操作只接受一致的规范化输入。
	if saved != current {
		return ErrConflict
	}
	return nil
}
