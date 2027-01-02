// 按一组账号编号批量取目录行，供待核清单一次装配，不逐个查询。
package accountdirectory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// Pick 与单账号读取使用同一范围，看不到或已经删除的账号不出现在结果里。编号只能来自已核验的业务记录。
func Pick(ctx context.Context, db *ent.Client, scope Scope, ids []uint32) (map[uint32]Row, error) {
	if _, err := checked(db, scope, Filter{}); err != nil {
		return nil, err
	}
	q, err := baseQuery(ctx, db, request{scope: scope})
	// 范围或查询失败时不返回部分结果。
	if err != nil {
		return nil, err
	}
	users, err := q.Where(user.IDIn(ids...)).Select(user.FieldID, user.FieldUsername, user.FieldRealname, user.FieldStatus).All(ctx)
	if err != nil {
		return nil, err
	}
	return indexed(buildRows(ctx, db, scope, users))
}

// indexed 按编号归集，调用方自行决定显示顺序。
func indexed(rows []Row, err error) (map[uint32]Row, error) {
	if err != nil {
		return nil, err
	}
	out := make(map[uint32]Row, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, nil
}
