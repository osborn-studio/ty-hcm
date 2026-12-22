// 事务写入只接收完整的叶级范围及来源版本，禁止空键或重复对象。
package scopelimit

import (
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"math"
	"strings"
	"unicode/utf8"
)

// valid 先在 int64 域审核主键，再转换到平台的 uint32 标识。
func (in Input) valid() bool {
	for _, id := range []int64{in.TenantID, in.RoleID, in.PermissionID, in.MenuID} {
		if id < 1 || id > math.MaxUint32 {
			return false
		}
	}
	// 账套和操作时间必须由外部授权事务提供。
	if in.BookID < 1 || in.At.IsZero() || !in.Until.After(in.At) {
		return false
	}
	_, err := scopecatalog.NormalizeProfile(in.Profile)
	return err == nil && textOK(in.Resource, 64) && textOK(in.Action, 64) && textOK(in.Reason, 500) && validObjects(in.Objects)
}

// textOK 与 Ent 长度约束采用相同的字符数口径。
func textOK(v string, n int) bool {
	return v != "" && strings.TrimSpace(v) == v && !strings.ContainsRune(v, 0) && utf8.ValidString(v) && utf8.RuneCountInString(v) <= n
}

// validObjects 空集合表示不给数据，平台管理员的账套范围不能加入业务授权。
func validObjects(objects []Object) bool {
	seen := make(map[Object]bool, len(objects))
	for _, o := range objects {
		if !textOK(o.Kind, 24) || strings.EqualFold(o.Kind, "BOOK") || !textOK(o.Key, 64) || !textOK(o.Source, 64) {
			return false
		}
		if o.Group != "" && !textOK(o.Group, 64) {
			return false
		}
		// 同一条件不允许同时配置两个核准版本。
		o.Source = ""
		if seen[o] {
			return false
		}
		seen[o] = true
	}
	return true
}
