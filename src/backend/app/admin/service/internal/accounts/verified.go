// 受控恢复和管理人交接经由相同的人员核准来源。
package accounts

import "go-wind-admin/app/admin/service/internal/roles"

// VerifiedPerson 必须在指定企业和账套中找到明确人员及核准证据。
func VerifiedPerson(tenantID uint32, bookID int64, key string) (Person, error) {
	if tenantID == 0 || bookID < 1 || key == "" {
		return Person{}, ErrInvalid
	}
	return resolvePerson(roles.Actor{TenantID: tenantID, BookID: bookID}, key)
}
