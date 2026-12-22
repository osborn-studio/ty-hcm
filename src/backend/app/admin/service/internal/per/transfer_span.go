// 转出店以调动首日为排他终点，组织变动也核查未来期间。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SplitTransfer 调整前后保留原来两个端点，不产生空主职段。
func SplitTransfer(p orgfacts.Period, day string) (orgfacts.Period, orgfacts.Period, error) {
	hit, err := TransferAffected(p, day)
	if err != nil {
		return orgfacts.Period{}, orgfacts.Period{}, err
	}
	if !hit || p.From >= day {
		return orgfacts.Period{}, orgfacts.Period{}, roles.ErrConflict
	}
	return orgfacts.Period{From: p.From, Until: day}, orgfacts.Period{From: day, Until: p.Until}, nil
}

// TransferAffected 截止于变动日的历史段不再占用，尚未开始的预约也要核对。
func TransferAffected(p orgfacts.Period, day string) (bool, error) {
	if _, err := parseDay(day); err != nil {
		return false, roles.ErrInvalid
	}
	if _, err := parseDay(p.From); err != nil {
		return false, roles.ErrInvalid
	}
	// 开放期间也可能尚未开始。
	if p.Until == "" {
		return true, nil
	}
	if _, err := parseDay(p.Until); err != nil || p.From >= p.Until {
		return false, roles.ErrInvalid
	}
	return p.Until > day, nil
}
