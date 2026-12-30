// 读取、预览和保存使用相同的两级版本和全矩阵语义。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"strings"
)

// fieldPlan 仅存活在当前事务，不接收客户端的差异或人数。
type fieldPlan struct {
	*fieldSession                        // 已核有权的负责人
	org           uint32                 // 零为公司
	versions      perstore.FieldVersions // 作用域全部现行版
	current       perstore.FieldVersion  // 当前有效两级版本
	next          per.FieldMatrix        // 本次将采用的矩阵
	preview       *api.FieldPreview      // 服务端复核的变更摘要
}

// ReadFieldMatrix 只给当前有效负责人，未首配仅返回初始化建议。
func (w Workflow) ReadFieldMatrix(ctx context.Context, q *api.FieldScope) (*api.FieldPreview, error) {
	target := fieldTarget{company: q.GetCompanyKey(), catalog: q.GetCatalogOnly()}
	return fieldWork(ctx, w, target, func(s *fieldSession) (*api.FieldPreview, error) {
		if target.catalog {
			if q.OrgId != nil {
				return nil, ErrInvalid
			}
			return &api.FieldPreview{Companies: s.companies}, nil
		}
		// 选定公司后再构造门店和字段范围。
		p, err := s.plan(q)
		if err != nil {
			return nil, err
		}
		if err := p.explainMinimum(); err != nil {
			return nil, err
		}
		return p.preview, nil
	})
}

// explainMinimum 只汇总对所选配置实际生效的核验单，不泄露单据明细。
func (p *fieldPlan) explainMinimum() error {
	var ids []int64
	for _, id := range p.companyStores {
		row, _ := p.versions.Resolve(p.company, int64(id))
		if id == p.org || p.org == 0 && !row.Independent {
			ids = append(ids, int64(id))
		}
	}
	// 按实际在办单核算影响，不用固定最少人数代替。
	n, err := p.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(p.Actor.TenantID)), d.CompanyKey(p.company), d.OrgIDIn(ids...), d.Kind("ENTRY"), d.Stage("VERIFY")).Count(p.ctx)
	if err != nil {
		return err
	}
	for _, cell := range p.preview.Permissions {
		if cell.Duty == "handle" && cell.Field == "identity.photo" && !slices.Contains(cell.Allowed, "none") {
			cell.Reason = fmt.Sprintf("经办核验必须可看身份证照片，当前核验中 %d 张", n)
		}
	}
	return nil
}

// PreviewFieldMatrix 预览无副作用，也要重验身份和版本。
func (w Workflow) PreviewFieldMatrix(ctx context.Context, q *api.FieldChange) (*api.FieldPreview, error) {
	if q.GetRequestKey() != "" || q.GetProof() != "" || q.GetReason() != "" {
		return nil, ErrInvalid
	}
	return fieldWork(ctx, w, fieldTarget{company: q.GetScope().GetCompanyKey()}, func(s *fieldSession) (*api.FieldPreview, error) {
		p, err := s.prepare(q)
		if err != nil {
			return nil, err
		}
		return p.preview, nil
	})
}

// SaveFieldMatrix 重放和提交分开，只有新写需要再核原预览。
func (w Workflow) SaveFieldMatrix(ctx context.Context, q *api.FieldChange) (*api.FieldPreview, error) {
	target := fieldTarget{company: q.GetScope().GetCompanyKey(), write: true}
	return fieldWork(ctx, w, target, func(s *fieldSession) (*api.FieldPreview, error) {
		return s.saveFields(q)
	})
}

// plan 同一公司只批量查一次，店版失效不猜测上版。
func (s *fieldSession) plan(scope *api.FieldScope) (*fieldPlan, error) {
	if err := s.scope(scope); err != nil {
		return nil, err
	}
	v, err := perstore.LoadFieldVersions(s.ctx, s.Tx.Client(), int64(s.Actor.TenantID), []string{s.company})
	if err != nil {
		return nil, err
	}
	p := &fieldPlan{fieldSession: s, org: scope.GetOrgId(), versions: v}
	// 公司首次发布前不允许先开独立店版。
	base, ok := v.Resolve(s.company, int64(p.org))
	if !ok && p.org != 0 {
		return nil, ErrConflict
	}
	if !ok {
		base.Matrix = per.InitialFieldMatrix()
	}
	p.current = base
	p.preview = fieldView(base, p.org)
	return p, nil
}

// scope 缺门店代表公司，显式零与越界组织不能当作公司。
func (s *fieldSession) scope(q *api.FieldScope) error {
	if q == nil || q.CatalogOnly || q.OrgId != nil && *q.OrgId == 0 {
		return ErrInvalid
	}
	if q.OrgId != nil && !slices.Contains(s.stores, *q.OrgId) {
		return roles.ErrNotFound
	}
	return nil
}

// fieldView 按确定顺序返回完整设置，版本用十进制文本。
func fieldView(v perstore.FieldVersion, org uint32) *api.FieldPreview {
	out := &api.FieldPreview{Mode: "INDEPENDENT", CompanyVersion: fieldNumber(v.Company), StoreVersion: fieldNumber(v.Store)}
	if org > 0 && !v.Independent {
		out.Mode = "INHERIT"
	}
	for _, col := range slices.Sorted(maps.Keys(v.Matrix)) {
		out.Data = append(out.Data, &api.FieldColumn{Duty: col, Cells: v.Matrix[col]})
		for _, key := range slices.Sorted(maps.Keys(v.Matrix[col])) {
			allowed, why := per.FieldOptions(col, key)
			out.Permissions = append(out.Permissions, &api.FieldPermission{Duty: col, Field: key, Allowed: allowed, Editable: len(allowed) > 1, Reason: why})
		}
	}
	return out
}

// fieldNumber 未创建的版本不伪造零号。
func fieldNumber(n int64) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// prepare 先比公司和店两版，恢复沿用也要核最新公司值和影响。
func (s *fieldSession) prepare(q *api.FieldChange) (*fieldPlan, error) {
	p, err := s.plan(q.Scope)
	if err != nil {
		return nil, err
	}
	if q.CompanyVersion != p.preview.CompanyVersion || q.StoreVersion != p.preview.StoreVersion {
		return nil, ErrConflict
	}
	if p.next, err = p.proposed(q); err != nil {
		return nil, err
	}
	return p.confirmation(q)
}

// confirmation 只有完成受影响范围和人数核验才签发凭证。
func (p *fieldPlan) confirmation(q *api.FieldChange) (*fieldPlan, error) {
	s, out := p.fieldSession, p.preview
	out.Mode = q.Mode
	out.Data = fieldView(perstore.FieldVersion{Matrix: p.next}, p.org).Data
	out.Differences = matrixDiff(p.current.Matrix, p.next)
	out.MandatoryViolation = !p.next.Valid()
	if err := p.ranges(); err != nil {
		return nil, err
	}
	impact, err := p.recount()
	if err != nil {
		return nil, err
	}
	// 预览凭证绑定授权、目标、版号、矩阵和实际影响，不包含原因原文。
	out.Proof = rosterSeal("fields", s.Actor.TenantID, s.Actor.BookID, s.me.BindingID, s.Guard, s.orgProof, s.active, impact, q.Scope, out)
	return p, nil
}

// proposed 整份提交拒绝缺格、重复职责和未声明的修改。
func (p *fieldPlan) proposed(q *api.FieldChange) (per.FieldMatrix, error) {
	if q.Mode == "INHERIT" && q.UpdateMask == "mode" && len(q.Data) == 0 && p.org > 0 {
		if !p.current.Independent {
			return nil, ErrConflict
		}
		company, _ := p.versions.Resolve(p.company, 0)
		return company.Matrix, nil
	}
	if q.Mode != "INDEPENDENT" || q.UpdateMask != "data,mode" {
		return nil, ErrInvalid
	}
	return fieldColumns(q.Data)
}

// fieldColumns 缺项或重复均不能覆盖原设置。
func fieldColumns(data []*api.FieldColumn) (per.FieldMatrix, error) {
	m := per.FieldMatrix{}
	for _, col := range data {
		if col == nil || m[col.Duty] != nil || len(col.Cells) == 0 {
			return nil, ErrInvalid
		}
		m[col.Duty] = col.Cells
	}
	if !m.Complete() {
		return nil, ErrInvalid
	}
	return m, nil
}

// matrixDiff 有序比较每一格，便于核对授权变更和历史审计。
func matrixDiff(before, after per.FieldMatrix) []*api.FieldDifference {
	var changes []*api.FieldDifference
	for _, duty := range slices.Sorted(maps.Keys(after)) {
		for _, key := range slices.Sorted(maps.Keys(after[duty])) {
			old, next := before[duty][key], after[duty][key]
			if old != next {
				changes = append(changes, &api.FieldDifference{Duty: duty, Field: key, Before: old, After: next})
			}
		}
	}
	return changes
}

// ranges 公司更新排除独立店，恢复沿用只处理本店。
func (p *fieldPlan) ranges() error {
	stores := p.stores
	if p.org == 0 {
		stores = p.companyStores
	}
	for _, id := range stores {
		row, _ := p.versions.Resolve(p.company, int64(id))
		if id == p.org || p.org == 0 && !row.Independent {
			// 缺主核算时无法还原候选，不能签发不完整的预览。
			if p.primary[id] == 0 {
				return ErrConflict
			}
			p.preview.Affected = append(p.preview.Affected, id)
		} else {
			p.preview.Unchanged = append(p.preview.Unchanged, id)
		}
	}
	return nil
}

// saveFields 先授权重放，再在锁内核对两版及全部影响。
func (s *fieldSession) saveFields(q *api.FieldChange) (*api.FieldPreview, error) {
	reason := strings.TrimSpace(q.Reason)
	if !orgText(reason) || q.Proof == "" {
		return nil, ErrInvalid
	}
	req := s.fieldRequest("PER_FIELDS_SAVE", q.RequestKey, q.Scope.GetOrgId(), q)
	cmd, err := s.prior(req)
	if err != nil {
		return nil, err
	}
	// 重试只能交付原受理号和当前可见版本。
	if cmd != nil {
		return s.fieldResult(q.Scope, cmd.ID)
	}
	p, err := s.prepare(q)
	if err != nil {
		return nil, err
	}
	return p.commit(q, req, reason)
}

// commit 核对预览后，业务写入与命令同事务。
func (p *fieldPlan) commit(q *api.FieldChange, req flow.Request, reason string) (*api.FieldPreview, error) {
	s := p.fieldSession
	if p.preview.Proof != q.Proof || p.preview.Blocked > 0 {
		return nil, ErrConflict
	}
	if p.preview.MandatoryViolation {
		return nil, ErrInvalid
	}
	// 至此版本和预览都已核实，记录命令作为本笔配置的原始依据。
	cmd, err := s.record(req, req.ObjectKey, "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = p.persist(cmd, reason); err != nil {
		return nil, err
	}
	return s.fieldResult(q.Scope, cmd.ID)
}

// fieldResult 保存后按当前有效来源回读。
func (s *fieldSession) fieldResult(scope *api.FieldScope, id int64) (*api.FieldPreview, error) {
	p, err := s.plan(scope)
	if err != nil {
		return nil, err
	}
	p.preview.CommandId = fmt.Sprint(id)
	return p.preview, nil
}
