// 入职草稿在现有工作流锁与当前身份的授权范围内处理。
package directory

import (
	"context"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	// 复用固定流程、核准来源和企业锁。
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entrySession 当前办理临时上下文，不得跨请求保留。
type entrySession struct {
	pageSelection bool                       // 无号发起及修改时核对页面的建议岗位
	files         *entryFiles                // 材料操作仅在授权事务内关联
	*workSession                             // 复用受理和审计
	access        personnelRead              // 同事务授权依据
	owner         flow.Actor                 // 当前真实经办人
	input         *api.PersonnelDraftRequest // 来源与更新
	company       string                     // 来源所属公司
	store         string                     // 授权门店
	digest        string                     // 核准原件摘要
}

// Draft 读写请求使用相同的身份及范围核对，失败不回显局部结果。
func (s SelfAccess) Draft(ctx context.Context, action string, in *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	if action != "VOID" {
		return s.entryOperation(ctx, action, in, nil)
	}
	files := &entryFiles{}
	out, err := s.entryOperation(ctx, action, in, files)
	if err != nil {
		return nil, err
	}
	// 仅已提交的作废才可丢弃独占对象，清理失败允许原请求重试。
	if err = files.discardDraft(); err != nil {
		return nil, err
	}
	return out, nil
}

// entryOperation 共用读写、原件流转和提交前的企业级授权复核。
func (s SelfAccess) entryOperation(ctx context.Context, action string, in *api.PersonnelDraftRequest, files *entryFiles) (*api.PersonnelDraftReply, error) {
	mode := personnelReadOnly
	// 暂存材料沿用单次写入，外部对象的受理与清理由上传流程独立处理。
	switch action {
	case "CREATE", "SAVE", "VOID":
		mode = personnelCommand
	case "UPLOAD":
		mode = personnelWrite
	}
	return personnelWork(ctx, s, mode, func(w *workSession) (*api.PersonnelDraftReply, error) {
		draft := &entrySession{workSession: w, input: in, files: files}
		return draft.process(s, action)
	})
}

// process 核准来源、处理动作及字段过滤必须使用同一快照。
func (e *entrySession) process(s SelfAccess, action string) (*api.PersonnelDraftReply, error) {
	if err := e.authorize(s); err != nil {
		return nil, err
	}
	result, err := e.execute(action)
	if err != nil {
		return nil, err
	}
	// 错误依赖不能产生成功空响应。
	if result == nil {
		return nil, roles.ErrConflict
	}
	// 兼容历史作废回执，不返回旧稿正文、字段缺口或附件。
	if result.State == "VOID" {
		return &api.PersonnelDraftReply{CaseId: result.CaseId, RevisionId: result.RevisionId, RevisionNo: result.RevisionNo, Version: result.Version, State: result.State}, nil
	}
	e.projectEntry(result)
	return result, nil
}

// authorize 先核同一条完整许可，再验证自然人绑定的当前版本。
func (e *entrySession) authorize(s SelfAccess) error {
	if err := e.entryAccess(s); err != nil {
		return err
	}
	return e.verifySource()
}

// entryAccess 停用处理和旧入口复用登录、门店和自然人绑定。
func (e *entrySession) entryAccess(s SelfAccess) error {
	db := e.Tx.Client()
	r, err := s.personnelSnapshot(e.ctx, db, e.Now)
	if err != nil {
		return err
	}
	store, ok := e.matchEntryStore(r)
	if !ok {
		return roles.ErrForbidden
	}
	// 绑定行号是原人重验的一部分，不能只比较账号。
	binding, err := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.Actor.UserID)),
		hcmpersonbinding.PersonKey(r.q.Actor), hcmpersonbinding.BoundAtLTE(e.Now), hcmpersonbinding.EndedAtIsNil()).Only(e.ctx)
	if err != nil {
		return err
	}
	e.access, e.store = r, store
	e.owner = flow.Actor{MemberID: e.Actor.MembershipID, BindingID: binding.ID, PersonKey: r.q.Actor}
	return nil
}

// verifySource 只接受核准人工来源和一致的原始版本。
func (e *entrySession) verifySource() error {
	q := e.input
	version, err := per.RecordID(q.SourceVersion)
	if err != nil || q.SourceVersion[0] == '0' || !matchKey(q.SourceKey) {
		return roles.ErrInvalid
	}
	day, err := time.Parse(time.DateOnly, e.access.q.Date)
	if err != nil {
		return err
	}
	lookup := perstore.Lookup{Tenant: e.access.q.Tenant, Book: e.Actor.BookID, Day: day, Store: e.store, Key: q.SourceKey, Version: version}
	e.company, e.digest, err = lookup.DraftSource(e.ctx, e.Tx.Client())
	return err
}
