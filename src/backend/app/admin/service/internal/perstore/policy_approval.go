// 审批类按子类分别检查字段白名单。不同规则即使同公司也不能互相替代。
package perstore

import (
	"encoding/json"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
)

// lockPolicy 按真实账套、公司和被锁业务生效。
type lockPolicy struct {
	policyArea
	Code string    `json:"businessCode"` // 被锁业务
	At   time.Time `json:"activatedAt"`  // 带时区的生效时刻
}

// enablePolicy 启用日使用账套当地业务日期。
type enablePolicy struct {
	policyArea
	Employer string `json:"employerKey"` // 真实雇主
	From     string `json:"enabledFrom"` // 首个启用日
}

// payPolicy 仅记录工资组合，金额原文不在政策中。
type payPolicy struct {
	policyArea
	Group          string `json:"group"`                 // 核算组
	Payor          string `json:"payor"`                 // 发薪方
	Unit           string `json:"unit"`                  // 核算单位
	Currency       string `json:"currency"`              // 币种
	Responsibility int64  `json:"responsibilityVersion"` // 责任版
}

// postPolicy 岗位和组织均指向当时核准的实际版本。
type postPolicy struct {
	policyArea
	OrgVersion int64   `json:"orgVersionId"`   // 组织版本
	Employer   string  `json:"employerKey"`    // 真实雇主
	Dept       int64   `json:"departmentId"`   // 部门
	Position   string  `json:"positionKey"`    // 稳定岗位
	PositionID int64   `json:"positionId"`     // 当期岗位
	Reports    *string `json:"reportsTo"`      // 上级稳定岗位
	Location   string  `json:"locationKey"`    // 工作地
	Quota      string  `json:"quotaKey"`       // 额度键
	Revision   int64   `json:"rosterRevision"` // 核准名册版
}

// capacityPolicy 引用名册原号和修订，零编制与未填不能混为一谈。
type capacityPolicy struct {
	policyArea
	Post     int64  `json:"postId"`         // 岗位原号
	Revision int64  `json:"rosterRevision"` // 签认修订
	Position string `json:"positionKey"`    // 稳定岗位
	Quota    string `json:"quotaKey"`       // 原额度键
	Limit    *int32 `json:"limit"`          // 不可为负
}

// parseApproval 先判定类别，仍用完整原文再核全部键，不能借重复字段切换子类。
func parseApproval(raw []byte) (policySpec, error) {
	var area policyArea
	if json.Unmarshal(raw, &area) != nil || !area.validArea() || len(area.Books) == 0 || len(area.Units) == 0 {
		return policySpec{}, roles.ErrInvalid
	}
	s := policySpec{policyArea: area}
	switch area.Subtype {
	case "PAYROLL":
		s.pay = &payPolicy{}
		a := s.pay
		if decode(raw, a) != nil || !keys(a.Group, a.Payor, a.Unit) || a.Responsibility <= 0 || len(a.Currency) != 3 || !uppercasePrefix(a.Currency) {
			return policySpec{}, roles.ErrInvalid
		}
	case "ENABLE":
		s.enable = &enablePolicy{}
		if decode(raw, s.enable) != nil || !keys(s.enable.Employer) || s.enable.From == "" {
			return policySpec{}, roles.ErrInvalid
		}
	default:
		return s.parseLinked(raw)
	}
	return s, nil
}

// parseLinked 席位、名册和锁期分别对应唯一的业务目标。
func (s policySpec) parseLinked(raw []byte) (policySpec, error) {
	if len(s.Books) != 1 {
		return policySpec{}, roles.ErrInvalid
	}
	switch s.Subtype {
	case "LOCK":
		s.lock = &lockPolicy{}
		if decode(raw, s.lock) != nil || !keys(s.lock.Code) || strings.TrimSpace(s.lock.Code) != s.lock.Code || s.lock.At.IsZero() {
			return policySpec{}, roles.ErrInvalid
		}
	case "POST":
		s.post = &postPolicy{}
		if decode(raw, s.post) != nil || !s.post.valid() {
			return policySpec{}, roles.ErrInvalid
		}
	case "CAPACITY":
		s.capacity = &capacityPolicy{}
		c := s.capacity
		if decode(raw, c) != nil || len(s.Units) != 1 || c.Revision <= 0 || c.Post <= 0 || c.Limit == nil || *c.Limit < 0 || !keys(c.Quota, c.Position) {
			return policySpec{}, roles.ErrInvalid
		}
	default:
		return policySpec{}, roles.ErrInvalid
	}
	return s, nil
}

// valid 上级岗位有值时必须能以独立稳定键查询。
func (p postPolicy) valid() bool {
	return len(p.Units) == 1 && p.OrgVersion > 0 && p.Dept > 0 && p.Revision > 0 && p.PositionID > 0 &&
		keys(p.Employer, p.Position, p.Location, p.Quota) && (p.Reports == nil || keys(*p.Reports) && *p.Reports != p.Position)
}
