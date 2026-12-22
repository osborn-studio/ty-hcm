// Package provision 仅供受控平台命令办理初次开通，不向业务服务暴露自助初始化权限。
package provision

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// 受控失败分类不包含申请人资料和数据库错误详情。
var (
	ErrReview      = errors.New("企业或授权资料存在冲突，待核对")
	ErrInvalid     = errors.New("缺少有效的开通核准资料")
	ErrUnavailable = errors.New("开通未完成，请核查后按原申请号重试")
)

// Input 只填一份企业资料。已有资源必须提交原核准编号，不按同名记录接管。
type Input struct {
	CustomerKey   string    `json:"customerKey"`             // 稳定客户号
	Name          string    `json:"name"`                    // 企业统一展示名
	Kind          string    `json:"kind"`                    // GROUP 或 SINGLE
	TimeZone      string    `json:"timeZone"`                // 核准时区
	BookCode      string    `json:"bookCode"`                // 初始账套码
	BookName      string    `json:"bookName"`                // 初始账套名称
	Username      string    `json:"username"`                // 首管登录名
	AdminName     string    `json:"adminName"`               // 核准管理人
	Password      string    `json:"-"`                       // 仅首次建号使用，不进入申请、审计、摘要或输出
	PersonKey     string    `json:"personKey"`               // 首管独立身份核验登记编号，无需员工档案
	From          time.Time `json:"from"`                    // 管理起点
	Until         time.Time `json:"until"`                   // 管理截止，不含
	RequestKey    string    `json:"requestKey"`              // 原始请求号
	Operator      string    `json:"operator"`                // 经授权的平台办理人
	Evidence      string    `json:"evidence"`                // 核准依据
	TenantID      uint32    `json:"tenantId,omitempty"`      // 存量租户主键
	RootOrgID     uint32    `json:"rootOrgId,omitempty"`     // 存量根主键
	InitialBookID int64     `json:"initialBookId,omitempty"` // 存量初始账套主键
	AdminUserID   uint32    `json:"adminUserId,omitempty"`   // 存量初始管理员账号主键
}

// Receipt 仅返回原始开通时的稳定编号和结果，不代表持续有效的管理资格。
type Receipt struct {
	TenantID      int64  `json:"tenantId"`      // 后台客户
	RootOrgID     int64  `json:"rootOrgId"`     // 企业根
	InitialBookID int64  `json:"initialBookId"` // 初始账套
	AdminUserID   int64  `json:"adminUserId"`   // 首次核准账号
	State         string `json:"state"`         // 初次开通结果
}

// Digest 生成审批比对摘要，口令独立传入且不会保存或回放。
func Digest(in Input) (string, error) {
	if !in.valid() {
		return "", ErrInvalid
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return "", ErrInvalid
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
