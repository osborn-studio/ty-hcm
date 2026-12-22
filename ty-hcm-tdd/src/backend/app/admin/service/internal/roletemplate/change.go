// 业务模板的编辑、复制及恢复统一预览，按企业锁内的最新状态确认。
package roletemplate

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"strings"
	"unicode/utf8"
)

// operation 预览与提交共用同一核准链，确认时从数据库重读。
type operation struct {
	Store                         // 请求身份和仓储
	now     roles.AccountSnapshot // 锁后业务时刻和版本
	input   *api.TemplateChange   // 预览与确认的申请
	target  snapshot              // 当前角色及目录
	desired []rolepolicy.Rule     // 核准的目标规则
	result  *api.TemplateImpact   // 用户可见的影响
}

// Change 缺少原因、版本或请求标识时拒绝变更。
func (s Store) Change(ctx context.Context, in *api.TemplateChange, write bool) (*api.TemplateImpact, error) {
	if !validInput(in) {
		return nil, roles.ErrInvalid
	}
	op := operation{Store: s, input: in}
	err := s.roles.WithAccounts(ctx, s.actor, roles.AccountOperation{Write: write, Run: func(ctx context.Context, tx *ent.Tx, at roles.AccountSnapshot) error {
		op.now = at
		return op.decide(ctx, tx, write)
	}})
	if err != nil {
		return nil, err
	}
	return op.result, nil
}

// decide 重试先查原受理；新写入只接受同一企业版本。
func (op *operation) decide(ctx context.Context, tx *ent.Tx, write bool) error {
	if write {
		found, err := op.replay(ctx, tx)
		if found || err != nil {
			return err
		}
		if op.input.GuardVersion != op.now.Guard {
			return roles.ErrConflict
		}
	}
	return op.execute(ctx, tx, write)
}

// validInput 申请不能混入无关来源或把预览键写成任意控制字符。
func validInput(in *api.TemplateChange) bool {
	if in.GetRoleId() == 0 || in.ExpectedVersion < 1 || len(in.Revision) != 64 || len(in.RequestKey) == 0 || len(in.RequestKey) > 128 {
		return false
	}
	if strings.TrimSpace(in.Reason) == "" || utf8.RuneCountInString(in.Reason) > 500 || strings.ContainsRune(in.Reason, 0) {
		return false
	}
	for _, r := range in.RequestKey {
		if r < 33 || r > 126 {
			return false
		}
	}
	if in.Action == "COPY" {
		return in.SourceId > 0 && in.SourceId != in.RoleId && len(in.SourceRevision) == 64
	}
	return (in.Action == "RESTORE" || in.Action == "EDIT") && in.SourceId == 0 && in.SourceRevision == ""
}

// execute 确认前重新核准申请并重算影响，只有完全一致的有效预览可以写入。
func (op *operation) execute(ctx context.Context, tx *ent.Tx, write bool) error {
	if err := op.plan(ctx, tx); err != nil {
		return err
	}
	view, err := rolepolicy.Check(ctx, tx, op.target.query, op.desired)
	if err != nil {
		return err
	}
	if view.Fingerprint != op.target.view.Fingerprint {
		return roles.ErrConflict
	}
	if err = op.impact(ctx, tx); err != nil {
		return err
	}
	in := proto.Clone(op.input).(*api.TemplateChange)
	in.GuardVersion = op.now.Guard
	hash := digest([]any{in, op.result})
	if err = op.roles.ReviewTemplate(op.actor, hash, write); err != nil || !write {
		return err
	}
	return op.publish(ctx, tx, view.Fingerprint)
}

// publish 企业控制行不能阻止审批文件独立更新，提交前再次核验两个来源。
func (op *operation) publish(ctx context.Context, tx *ent.Tx, fingerprint string) error {
	v := op.target
	basis, err := approved(v.query.TenantID, v.row)
	if err != nil || digest(v.basis) != digest(basis) {
		return roles.ErrConflict
	}
	v.query.ExpectedFingerprint = fingerprint
	if err = rolepolicy.Apply(ctx, tx, v.query, op.desired); err != nil {
		return err
	}
	return op.persist(ctx, tx)
}

// plan 只能修改当前版本的草稿或启用角色。
func (op *operation) plan(ctx context.Context, tx *ent.Tx) error {
	in := op.input
	v, err := op.load(ctx, tx, in.RoleId)
	if err != nil {
		return err
	}
	if in.ExpectedVersion != v.row.Version || in.Revision != v.revision {
		return roles.ErrConflict
	}
	if v.row.State != "ENABLED" && v.row.State != "DRAFT" {
		return roles.ErrConflict
	}
	op.target = v
	op.desired, err = parseRules(in.Rules)
	if err != nil {
		return err
	}
	return op.checkAction(ctx, tx)
}

// checkAction 复制和恢复分别核验来源和批准的完整范围。
func (op *operation) checkAction(ctx context.Context, tx *ent.Tx) error {
	switch op.input.Action {
	case "COPY":
		return op.checkSource(ctx, tx)
	case "RESTORE":
		return op.checkDefault()
	}
	return nil
}

// checkSource 复制不接受已有授权或已启用的目标，复核源角色与对象上限。
func (op *operation) checkSource(ctx context.Context, tx *ent.Tx) error {
	row := op.target.row
	if row.Kind != "CUSTOM" || row.State != "DRAFT" || row.Version != 1 || len(op.target.view.Current) > 0 {
		return roles.ErrConflict
	}
	source, err := op.load(ctx, tx, op.input.SourceId)
	if err != nil {
		return err
	}
	if source.row.State != "ENABLED" || source.revision != op.input.SourceRevision {
		return roles.ErrConflict
	}
	if !subsetOf(op.desired, source.view.Copyable) {
		return roles.ErrForbidden
	}
	return nil
}

// checkDefault 复制可收窄，恢复须完整匹配已批准的全部规则，缺项就回滚。
func (op *operation) checkDefault() error {
	if op.target.basis.Version == "" {
		return roles.ErrConflict
	}
	raw, err := op.target.basis.defaults()
	if err != nil {
		return err
	}
	items, err := parseRules(raw)
	if err != nil || !subsetOf(items, op.desired) || !subsetOf(op.desired, items) {
		return roles.ErrConflict
	}
	return nil
}
