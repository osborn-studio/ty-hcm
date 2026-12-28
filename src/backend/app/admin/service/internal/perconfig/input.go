// 服务端配置命令只从受控文件读取业务内容，登录口令从独立管道输入。
package perconfig

import (
	"encoding/json"
	"io"
	"os"
	"strings"
)

// 允许的配置命令动作，未知动作不进入任何办理路径。
const (
	OpSubmit       = "submit"        // 准备规则或资料
	OpView         = "view"          // 查看规则或资料及差异
	OpConfirm      = "confirm"       // 核对启用
	OpVoid         = "void"          // 同日作废旧版并启用新版
	OpDecline      = "decline"       // 拒绝待核版本
	OpCheck        = "check"         // 检查公司备齐情况
	OpInitKey      = "init-key"      // 初始化密钥校验值
	OpCatalogCheck = "catalog-check" // 核对部署权限动作目录
)

// Input 不允许文件声明操作人编号、角色、已核验身份或口令。
type Input struct {
	Operation  string    `json:"operation"`            // 明确选择的办理动作
	Username   string    `json:"username"`             // 仍须本人密码验证的平台登录名
	BookID     int64     `json:"bookId,string"`        // 待平台核验的目标账套
	RequestKey string    `json:"requestKey,omitempty"` // 原命令重试使用同一请求号
	Draft      *Draft    `json:"draft,omitempty"`      // 准备时提供的不可变内容
	Target     *Target   `json:"target,omitempty"`     // 查看时指定的规则或原号
	Decision   *Decision `json:"decision,omitempty"`   // 决定时提供的原件引用
	Companies  []string  `json:"companies,omitempty"`  // 检查时指定的公司键
}

// Draft 保留 JSON 原始对象，不能把十进制数字经浮点数中转。
type Draft struct {
	Kind     string          `json:"kind"`            // 已登记规则类别
	Key      string          `json:"key"`             // 企业内规则键
	Revision int64           `json:"revision,string"` // 不复用已作废修订号
	From     string          `json:"from"`            // 首个适用业务日
	Until    string          `json:"until,omitempty"` // 首个不适用日
	Proof    string          `json:"proof"`           // 核准依据引用
	Spec     json.RawMessage `json:"spec"`            // 交给现有判定层核验的完整规则
}

// Target 指定查看一个规则键或一个政策原号。
type Target struct {
	PolicyID int64  `json:"policyId,string"` // 可选的政策原号
	Kind     string `json:"kind,omitempty"`  // 规则类别
	Key      string `json:"key,omitempty"`   // 企业内规则键
}

// Decision 核对、作废或拒绝时明确指出正在审阅的冻结版本。
type Decision struct {
	PolicyID int64  `json:"policyId,string"`           // 待核政策原号
	Kind     string `json:"kind"`                      // 规则类别
	Key      string `json:"key"`                       // 企业内规则键
	Revision int64  `json:"revision,string"`           // 冻结修订
	Version  int64  `json:"version,string"`            // 状态版本
	Digest   string `json:"digest"`                    // 当事人已核对的摘要
	Previous int64  `json:"previous,string,omitempty"` // 预计被收口或作废的前版原号
	Void     bool   `json:"void,omitempty"`            // 已明确批准同日作废
	Decline  bool   `json:"decline,omitempty"`         // 拒绝待核件，不改变生效版
}

// readPersonnelConfig 只读取大小受限、无共享权限的普通文件。
func readPersonnelConfig(path string) (Input, error) {
	if path == "" {
		return Input{}, ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return Input{}, ErrInvalid
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	// 不读取目录、设备、共享文件或超过普通载荷上限的正文。
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return Input{}, ErrInvalid
	}
	in, err := decodePersonnelConfig(io.LimitReader(f, 65537))
	if err != nil {
		return Input{}, ErrInvalid
	}
	if err = in.Validate(); err != nil {
		return Input{}, err
	}
	return in, nil
}

// decodePersonnelConfig 拒绝未知顶层字段和第二个 JSON 值，错误不回显正文。
func decodePersonnelConfig(r io.Reader) (Input, error) {
	var in Input
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	// 完整解析后仍须确认没有尾随的另一份命令。
	if err := decoder.Decode(&in); err != nil {
		return Input{}, ErrInvalid
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return Input{}, ErrInvalid
	}
	return in, nil
}

// Validate 按动作核对文件形状，拒绝同时夹带其他动作的内容。
func (in Input) Validate() error {
	// 每种动作都必须核验当前操作人的平台账号和目标账套。
	if in.Username == "" || in.BookID <= 0 || !knownOperation(in.Operation) {
		return ErrInvalid
	}
	// 不同动作只接受各自的载荷形状。
	switch in.Operation {
	case OpSubmit:
		return in.validateSubmit()
	case OpConfirm, OpVoid, OpDecline:
		return in.validateDecision()
	case OpView:
		return in.validateView()
	case OpCheck:
		return in.validateCheck()
	default:
		// 静态命令不夹带写请求字段。
		return in.validateStatic()
	}
}

// knownOperation 只接受明确列出的配置命令动作。
func knownOperation(op string) bool {
	switch op {
	case OpSubmit, OpView, OpConfirm, OpVoid, OpDecline, OpCheck, OpInitKey, OpCatalogCheck:
		return true
	}
	return false
}

// validateSubmit 准备命令必须带完整请求号与草稿，不夹带决定或查看目标。
func (in Input) validateSubmit() error {
	if !validRequestKey(in.RequestKey) || in.Draft == nil || in.Target != nil || in.Decision != nil || len(in.Companies) != 0 {
		return ErrInvalid
	}
	if in.Draft.Kind == "" || in.Draft.Key == "" || in.Draft.From == "" || in.Draft.Proof == "" || len(in.Draft.Spec) == 0 {
		return ErrInvalid
	}
	return nil
}

// validateDecision 核对、作废和拒绝都要求请求号和完整冻结版本。
func (in Input) validateDecision() error {
	// 决定文件不能同时夹带准备草稿、查看目标或公司清单。
	if !validRequestKey(in.RequestKey) || in.Decision == nil || in.Draft != nil || in.Target != nil || len(in.Companies) != 0 {
		return ErrInvalid
	}
	// 冻结原号、修订、状态版本和摘要缺一不可。
	if !validDecisionShape(in.Decision) {
		return ErrInvalid
	}
	return validDecisionOperation(in.Operation, in.Decision)
}

// validDecisionShape 核对冻结引用必填字段。
func validDecisionShape(d *Decision) bool {
	return d.PolicyID > 0 && d.Kind != "" && d.Key != "" && d.Revision > 0 && d.Version > 0 && d.Digest != ""
}

// validDecisionOperation 文件动作必须与唯一决定一致，跨日正常换版可引用前版。
func validDecisionOperation(op string, d *Decision) error {
	switch op {
	case OpConfirm:
		if !d.Void && !d.Decline && d.Previous >= 0 {
			return nil
		}
	// 作废只能针对明确的前版，拒绝则不得指向前版。
	case OpVoid:
		if d.Void && !d.Decline && d.Previous > 0 {
			return nil
		}
	case OpDecline:
		if d.Decline && !d.Void && d.Previous == 0 {
			return nil
		}
	}
	return ErrInvalid
}

// validateView 查看命令只接受显式目标，不夹带写命令字段。
func (in Input) validateView() error {
	if in.Target == nil || in.RequestKey != "" || in.Draft != nil || in.Decision != nil || len(in.Companies) != 0 {
		return ErrInvalid
	}
	t := in.Target
	if t.PolicyID <= 0 && (t.Kind == "" || t.Key == "") {
		return ErrInvalid
	}
	return nil
}

// validateCheck 备齐检查不接受其他动作载荷。
func (in Input) validateCheck() error {
	if in.RequestKey != "" || in.Draft != nil || in.Target != nil || in.Decision != nil {
		return ErrInvalid
	}
	for _, company := range in.Companies {
		if strings.TrimSpace(company) == "" {
			return ErrInvalid
		}
	}
	return nil
}

// validateStatic 密钥初始化和目录核对只接受身份与账套。
func (in Input) validateStatic() error {
	if in.RequestKey != "" || in.Draft != nil || in.Target != nil || in.Decision != nil || len(in.Companies) != 0 {
		return ErrInvalid
	}
	return nil
}

// validRequestKey 只接受 1～128 个可见非空格 ASCII 字符。
func validRequestKey(key string) bool {
	if len(key) < 1 || len(key) > 128 {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 33 || key[i] > 126 {
			return false
		}
	}
	return true
}
