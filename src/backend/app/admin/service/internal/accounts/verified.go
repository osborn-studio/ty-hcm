// 受控恢复和管理人交接经由相同的人员核准来源。
package accounts

import (
	"time"

	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// VerifiedPerson 必须在指定企业和账套中找到明确人员及核准证据。
func VerifiedPerson(tenantID uint32, bookID int64, key string) (Person, error) {
	if tenantID == 0 || bookID < 1 || key == "" {
		return Person{}, ErrInvalid
	}
	return resolvePerson(roles.Actor{TenantID: tenantID, BookID: bookID}, key)
}

// VerifiedPeople 本账套核准名单的全部人员。姓名可供管理员认人，稳定键和核准引用不得返回页面。
func VerifiedPeople(a roles.Actor) ([]Person, error) { return approved(a) }

// KeepsAdmin 核对账号失去现有授权后是否仍一直有管理员，供待核清单提前提示，正式写入时还会再核一次。
func KeepsAdmin(windows []continuity.Window, a roles.Actor, user uint32, now time.Time) error {
	return coverage(windows, a.TenantID, user, now)
}
