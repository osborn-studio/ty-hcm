// 用户编辑在统一事务内复用原有授权条件、影响计算及成员范围写入。
package allocation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeview"
	"google.golang.org/protobuf/proto"
)

// editorChanges 保留批量操作的原始依据和已确认的角色上限。
type editorChanges struct {
	newIdentity bool                     // 临时账号号不能出现在外部核准件的稳定摘要
	*operation                           // 本次统一快照
	inputs      []*api.AllocationInput   // 按用户界面顺序提交的意图
	views       map[int64]scopeview.View // 各角色的原分配及依赖
	checks      map[uint32][32]byte      // 独立业务摘要
	updates     []memberwrite.Input      // 全部核准的持久化输入
	impacts     []*api.AllocationImpact  // 同序返回影响
}

// editorBatch 先读取并核验全部角色，最后一次落库。
func (x *operation) editorBatch(q EditorQuery, ids []int64, inputs []*api.AllocationInput) ([]*api.AllocationImpact, string, error) {
	views, err := x.editorViews(q.UserID, ids)
	if err != nil {
		return nil, "", err
	}
	batch := editorChanges{operation: x, newIdentity: q.NewIdentity, views: views, inputs: inputs, checks: make(map[uint32][32]byte, len(ids))}
	if err = batch.prepareBatch(q.NewIdentity); err != nil {
		return nil, "", err
	}
	// 按角色键序列化保证数据库读取顺序不影响预览摘要。
	digest, err := json.Marshal(batch.checks)
	if err != nil {
		return nil, "", err
	}
	assigned, err := memberwrite.ApplyBatch(x.ctx, x.tx, batch.updates)
	if err != nil {
		return nil, "", err
	}
	if err = batch.recordBatch(assigned); err != nil {
		return nil, "", err
	}
	return batch.impacts, fmt.Sprintf("%x", sha256.Sum256(digest)), nil
}

// prepareBatch 各角色的授权依据独立计算，与编辑表单顺序对应。
func (b *editorChanges) prepareBatch(newIdentity bool) error {
	for _, in := range b.inputs {
		row := *b.operation
		row.view = b.views[int64(in.RoleId)]
		sum, err := row.checkEditor(in, newIdentity)
		if err != nil {
			return err
		}
		// 仅已经校验的选择进入范围写入器。
		b.checks[in.RoleId] = sum
		b.updates = append(b.updates, row.memberInput(in))
		// 两侧都完成解算后按真实行数填充。
		row.review.BeforeCount = uint32(len(row.review.BeforeRows))
		row.review.AfterCount = uint32(len(row.review.AfterRows))
		impact := row.impact(in)
		impact.Review = row.review
		b.impacts = append(b.impacts, impact)
	}
	return nil
}

// editorViews 操作者与目标是同一自然人时不得自行调整权限。
func (x *operation) editorViews(uid uint32, ids []int64) (map[int64]scopeview.View, error) {
	if err := x.authorize(); err != nil {
		return nil, err
	}
	if err := x.targetAccount(uid); err != nil {
		return nil, err
	}
	if x.target.PersonKey == x.catalog.ManagerKey(x.actor.UserID) {
		return nil, roles.ErrForbidden
	}
	// 身份绑定和当前账套从事务快照取得。
	q := scopeview.Query{TenantID: int64(x.actor.TenantID), BookID: x.actor.BookID,
		MemberID: int64(x.target.MembershipID), BindingID: x.target.BindingID, At: x.now, Catalog: x.catalog, Organizations: x.organizations}
	return scopeview.LoadBatch(x.ctx, x.tx.Client(), q, ids)
}

// checkEditor 每项使用独立的决策副本，时段和范围不互相继承。
func (x *operation) checkEditor(in *api.AllocationInput, newIdentity bool) ([32]byte, error) {
	if x.catalog.Version != in.SourceVersion {
		return [32]byte{}, roles.ErrConflict
	}
	// 仅编辑事务建立核对行，不能冻结实际取时或临时身份。
	x.immediate = in.From == ""
	x.review = &api.MemberScopeReview{Context: &api.ScopeContext{BookId: x.catalog.BookID, TimeZone: x.zone.String()},
		RoleId: in.RoleId, Action: in.Action, SourceVersion: x.catalog.Version}
	if err := x.prepare(in); err != nil {
		return [32]byte{}, err
	}
	return x.editorSignature(in, newIdentity)
}

// editorSignature 预览回滚会耗用自增编号，保留真实人员键、核准版本和原分配依据。
func (x operation) editorSignature(in *api.AllocationInput, newIdentity bool) ([32]byte, error) {
	if newIdentity {
		in = unnumbered(in)
		x.target.MembershipID, x.target.BindingID = 0, 0
	}
	snapshot, err := x.signature()
	if err != nil {
		return [32]byte{}, err
	}
	// 同时冻结意图和实际影响，空范围的期限变化也能发现。
	data, err := json.Marshal([]any{in, snapshot})
	return sha256.Sum256(data), err
}

// unnumbered 只去掉预览尚未固定的临时账号号，核准人员键由上层独立核对。
func unnumbered(in *api.AllocationInput) *api.AllocationInput {
	out := proto.Clone(in).(*api.AllocationInput)
	out.UserId = 0
	return out
}
