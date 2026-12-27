// 归单只取刚受理的本人原件行，不能以发现同名或同号为由复制整批。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// AdoptionRows 按真实文件项回查组内各账套，核准一次本人副本的完整物理行集合。
func (l ImportLedger) AdoptionRows(a ImportAttempt, r ImportReceipt, rows []perfile.Row, subject string) ([]int, error) {
	if subject == "" || r.State != "ACCEPTED" || !l.Confirms(a, r) {
		return nil, roles.ErrConflict
	}
	lines := make([]int, 0, len(a.Items))
	// 组摘要不含物理顺序，复制还须逐行核对原件位置及本次验签的值。
	for _, v := range l.rows[a.Ref.Group] {
		n := int(v.RowNo)
		if v.SubjectKey != subject || n < 2 || n > len(rows)+1 {
			return nil, roles.ErrConflict
		}
		row := rows[n-2]
		if row.Line != n || len(row.Issues) > 0 || row.Sum() != l.items[v.ItemID].Digest {
			return nil, roles.ErrConflict
		}
		lines = append(lines, n)
	}
	slices.Sort(lines)
	return lines, nil
}
