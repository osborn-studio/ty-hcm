// 服务端配置文件只容纳命令内容，登录口令从独立终端输入。
package main

import (
 "encoding/json"
 "errors"
 "io"
 "os"
)

// errPersonnelConfig 隐去文件路径、解析原文和底层错误。
var errPersonnelConfig = errors.New("PER_CONFIG_INVALID_INPUT")

// personnelConfigInput 不允许文件声明操作人编号、角色或已核验身份。
type personnelConfigInput struct {
 Operation string `json:"operation"` // 明确选择的办理动作。
 Username string `json:"username"` // 仍须用本人密码验证的平台登录名。
 BookID int64 `json:"bookId,string"` // 待平台核验的目标账套。
 RequestKey string `json:"requestKey"` // 原命令重试使用同一请求号。
 Draft *personnelConfigDraft `json:"draft,omitempty"` // 准备时提供的不可变内容。
}

// personnelConfigDraft 保留JSON原始对象，不能把十进制数字经浮点数中转。
type personnelConfigDraft struct {
 Kind string `json:"kind"` // 已登记规则类别。
 Key string `json:"key"` // 企业内规则键。
 Revision int64 `json:"revision,string"` // 不复用已作废修订号。
 From string `json:"from"` // 首个适用业务日。
 Until string `json:"until,omitempty"` // 首个不适用日。
 Proof string `json:"proof"` // 核准依据引用。
 Spec json.RawMessage `json:"spec"` // 交给现有判定层核验的完整规则。
}

// readPersonnelConfig 只读取大小受限、无共享权限的普通文件。
func readPersonnelConfig(path string) (personnelConfigInput, error) {
 f, err := os.Open(path)
 if err != nil { return personnelConfigInput{}, errPersonnelConfig }
 defer f.Close()
 info, err := f.Stat()
 // 不读取目录、设备、共享文件或超过普通载荷上限的正文。
 if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
  return personnelConfigInput{}, errPersonnelConfig
 }
 return decodePersonnelConfig(io.LimitReader(f, 65537))
}

// decodePersonnelConfig 拒绝未知顶层字段和第二个JSON值，错误不回显正文。
func decodePersonnelConfig(r io.Reader) (personnelConfigInput, error) {
 var in personnelConfigInput
 decoder := json.NewDecoder(r)
 decoder.DisallowUnknownFields()
 // 完整解析后仍须确认没有尾随的另一份命令。
 if err := decoder.Decode(&in); err != nil { return personnelConfigInput{}, errPersonnelConfig }
 var trailing any
 if decoder.Decode(&trailing) != io.EOF { return personnelConfigInput{}, errPersonnelConfig }
 return in, nil
}
