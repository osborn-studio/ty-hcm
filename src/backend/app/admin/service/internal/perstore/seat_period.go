// 按日核额度时保留真实历史，跳过从未实际占用的空片。
package perstore

import (
	"entgo.io/ent/dialect/sql"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// SeatPeriod 原件查询仍可取得零天释放，日历和容量计算只取非空期间。
func SeatPeriod(s *sql.Selector) {
	end := s.C(u.FieldValidUntil)
	s.Where(sql.Or(sql.IsNull(end), sql.ColumnsLT(s.C(u.FieldValidFrom), end)))
}
