// 读取模板时复核身份、角色、在用账套、可转授目录和审核版本。
package roletemplate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Store 一次请求内共享角色仓储和已认证的企业身份。
type Store struct {
	roles *roles.Store // 角色事务与短期预览
	actor roles.Actor  // 服务端管理主体
}

// New 业务模板不能降级成单个账套的旧授权操作。
func New(s *roles.Store, a roles.Actor) Store {
	a.RequireShared = true
	return Store{roles: s, actor: a}
}

// snapshot 仅在当前管理事务持有，版本变化后不能重用。
type snapshot struct {
	row      roles.Row        // 原角色版本
	query    rolepolicy.Query // 依赖的核准账套
	basis    approval         // 恢复依据
	view     rolepolicy.View  // 当前权限
	revision string           // 实际依赖的摘要
}

// digest 仅供本地不可伪造的预览比对及审计幂等校验。
func digest(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Read 用角色事务读取同一时点的角色模板和审计记录。
func (s Store) Read(ctx context.Context, id uint32) (*api.RoleTemplate, error) {
	if id == 0 {
		return nil, roles.ErrInvalid
	}
	var out *api.RoleTemplate
	err := s.roles.WithAccounts(ctx, s.actor, roles.AccountOperation{Run: func(ctx context.Context, tx *ent.Tx, at roles.AccountSnapshot) error {
		op := operation{Store: s, now: at}
		snap, err := op.load(ctx, tx, id)
		if err != nil {
			return err
		}
		out, err = snap.response(ctx, tx)
		return err
	}})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// load 先核验全企业权限，业务项仍由各账套独立批准。
func (op *operation) load(ctx context.Context, tx *ent.Tx, id uint32) (snapshot, error) {
	var v snapshot
	a := op.actor
	row, err := a.TemplateRow(ctx, tx, id)
	if err != nil {
		return v, err
	}
	v.row = row
	ids, err := tx.HcmBook.Query().Where(hcmbook.TenantID(int64(a.TenantID)), hcmbook.Status("ENABLED")).Order(ent.Asc(hcmbook.FieldID)).IDs(ctx)
	if err != nil {
		return v, err
	}
	v.basis, err = approved(a.TenantID, row)
	if err != nil {
		return v, err
	}
	v.query = rolepolicy.Query{TenantID: a.TenantID, UserID: a.UserID, RoleID: id, At: op.now.Now, BookIDs: ids, Reason: op.input.GetReason()}
	return v.authorized(ctx, tx, op.now.Guard)
}

// authorized 以可授条件的稳定摘要绑定审批，不依赖展示次序。
func (v snapshot) authorized(ctx context.Context, tx *ent.Tx, guard int64) (snapshot, error) {
	var err error
	v.view, err = rolepolicy.Read(ctx, tx, v.query)
	if err != nil {
		return v, err
	}
	v.revision = digest([]any{v.row, v.query.BookIDs, v.view.Fingerprint, v.basis, guard})
	if v.revision == "" {
		return v, roles.ErrConflict
	}
	return v, nil
}

// response API 只展示允许传递的字段，来源核准人与内部标识保存在受控环境。
func (v snapshot) response(ctx context.Context, tx *ent.Tx) (*api.RoleTemplate, error) {
	r := v.row
	fixed, err := v.basis.defaults()
	if err != nil {
		return nil, err
	}
	out := &api.RoleTemplate{Role: &api.Role{Id: r.ID, Name: r.Name, Code: r.Code, Kind: r.Kind, Description: r.Description, Version: r.Version, State: r.State},
		Current: wireRules(v.view.Current), Catalogs: catalogs(v.view.Catalogs), Defaults: fixed, DefaultVersion: v.basis.Version, Revision: v.revision}
	if r.State == "ENABLED" {
		out.Copyable = wireRules(v.view.Copyable)
	}
	out.History, err = history(ctx, tx, v.query)
	return out, err
}
