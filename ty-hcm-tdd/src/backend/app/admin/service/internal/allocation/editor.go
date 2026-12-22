// 用户、成员与多角色变更共用外层账号事务及一次企业版本更新。
package allocation

import (
	"context"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// EditorQuery 由外层在取得账号、企业和账套锁后构造。
type EditorQuery struct {
	Actor       roles.Actor // 已核实的管理人及选账身份
	At          time.Time   // 账号校验与授权统一时点
	Guard       int64       // 锁定的企业版本
	UserID      uint32      // 本次编辑对象
	NewIdentity bool        // 新建或刚绑定的临时编号不参与预览摘要
}

// ApplyEditor 使用外层事务，外层对预览、错误或摘要变动统一回滚。
func ApplyEditor(ctx context.Context, tx *ent.Tx, q EditorQuery, inputs []*api.AllocationInput) ([]*api.AllocationImpact, string, error) {
	// 空授权变更不要求该账套已配置可转授目录。
	if len(inputs) == 0 {
		return nil, "", nil
	}
	if tx == nil || q.UserID == 0 || q.Guard < 1 || q.At.IsZero() {
		return nil, "", roles.ErrInvalid
	}
	// 同一账号无权直接调整自己的范围。
	if !q.Actor.Admin || q.Actor.UserID == q.UserID {
		return nil, "", roles.ErrForbidden
	}
	ids, err := q.roleIDs(inputs)
	if err != nil {
		return nil, "", err
	}
	// 业务目录和个人范围均由本次授权事实决定。
	x := operation{ctx: viewer.NewSystemViewerContext(ctx), tx: tx, actor: q.Actor, guard: q.Guard}
	x.now = q.At
	return x.editorBatch(q, ids, inputs)
}

// roleIDs 校验整批共同字段，杜绝把不同操作和账号拼入同一请求。
func (q EditorQuery) roleIDs(inputs []*api.AllocationInput) ([]int64, error) {
	ids := make([]int64, 0, len(inputs))
	seen := make(map[uint32]bool)
	// 输入和角色编号保持一致的顺序。
	for _, in := range inputs {
		if validate(in) != nil || in.UserId != q.UserID || seen[in.RoleId] {
			return nil, roles.ErrInvalid
		}
		// 独立用户编辑只接受一条操作依据和请求键。
		if in.RequestKey != inputs[0].RequestKey || in.Reason != inputs[0].Reason {
			return nil, roles.ErrInvalid
		}
		if in.GuardVersion != q.Guard {
			return nil, roles.ErrConflict
		}
		seen[in.RoleId] = true
		ids = append(ids, int64(in.RoleId))
	}
	return ids, nil
}
