// 停用处理只复验原入口的真实资格，不进入写流程，也不产生拒绝事件。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// LegacyMatchAccess 核原独立门店资格。不能调用查重、解密或待核处理器。
func (a SelfAccess) LegacyMatchAccess(ctx context.Context, q *api.PersonnelMatchRequest) error {
	_, err := readPersonnel(ctx, a, func(_ context.Context, r personnelRead) (*bool, error) {
		action := "match"
		if q.TraceId != "" {
			action = "pending"
		}
		if _, ok := r.matchStore(q.ObjectId, action); !ok {
			return nil, roles.ErrForbidden
		}
		if !matchKey(q.SourceKey) || !legacyNumber(q.SourceVersion) {
			return nil, roles.ErrInvalid
		}
		return nil, nil
	})
	return err
}

// legacyNumber 只收规范十进制正整数字符串。
func legacyNumber(value string) bool {
	id, err := per.RecordID(value)
	return err == nil && fmt.Sprint(id) == value
}

// LegacyDraftAccess 核原成员、绑定、整份字段及原稿。停用新建不读取来源文件。
func (a SelfAccess) LegacyDraftAccess(ctx context.Context, q *api.PersonnelDraftRequest, action string) error {
	_, err := personnelWork(ctx, a, personnelReadOnly, func(x *workSession) (*bool, error) {
		e := entrySession{workSession: x, input: q}
		if err := e.entryAccess(a); err != nil {
			return nil, err
		}
		if !validLegacyDraft(q, action) {
			return nil, roles.ErrInvalid
		}
		// 既有草稿必须回到原来源复核，停用的新建请求不读取原件。
		if action != "CREATE" {
			if err := e.verifySource(); err != nil {
				return nil, err
			}
			if _, err := e.currentEntry(q.RevisionId); err != nil {
				return nil, err
			}
		}
		return nil, e.patchEntry(&api.PersonnelDraftData{})
	})
	return err
}

// validLegacyDraft 停用不降低原消息的编号、精确版本和请求号要求。
func validLegacyDraft(q *api.PersonnelDraftRequest, action string) bool {
	if !legacyNumber(q.SourceVersion) || !matchKey(q.SourceKey) || action != "PREVIEW" && !validKey(q.RequestId) {
		return false
	}
	return action == "CREATE" || legacyNumber(q.RevisionId) && legacyNumber(q.RevisionNo) && legacyNumber(q.ExpectedVersion)
}

// legacyWork 使用原平台企业锁和配置资格，禁止调用原写入或拒绝留痕入口。
func (w Workflow) legacyWork(ctx context.Context, admin bool, fn func(*workSession) error) error {
	a := w.Editor.Actor
	if !w.User.ContextCurrent() || !a.SelectionEnabled || admin && !a.Admin {
		return ErrForbidden
	}
	run := w.Editor.Access.WithWork
	if admin {
		run = w.Editor.Access.WithAccounts
	}
	// 每次锁内回查都重新装配原成员和有效授权，不能复用先前的权限快照。
	op := roles.AccountOperation{Run: func(c context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		x := &workSession{ctx: viewer.NewSystemViewerContext(c), subject: w.User, Editor: roles.Editor{Actor: a, Tx: tx, AccountSnapshot: s}}
		if err := x.loadWorkTeam(w, admin); err != nil {
			return err
		}
		if admin && !x.config {
			return ErrForbidden
		}
		return fn(x)
	}}
	return workError(run(ctx, a, op))
}

// LegacyRuleAccess 只核当前系统管理资格和已授权目录的真实对象。
func (w Workflow) LegacyRuleAccess(ctx context.Context, q *api.PersonnelRuleRequest) error {
	return w.legacyWork(ctx, true, func(x *workSession) error {
		s, r := q.GetSource(), q.GetChange().GetRule()
		if s == nil || r == nil || r.Business != "PER" || r.ObjectId != s.ObjectId || !legacyNumber(s.SourceVersion) {
			return ErrInvalid
		}
		if x.entryStore(s.ObjectId) == "" {
			return ErrForbidden
		}
		return nil
	})
}

// LegacyTermAccess 用旧业务完整的独立异动资格，调动承接还要查原单双方范围。
func (w Workflow) LegacyTermAccess(ctx context.Context, q *api.PersonnelTermRequest, take *api.PersonnelTransferRequest) error {
	return w.legacyWork(ctx, false, func(x *workSession) error {
		if _, err := x.termTicket(q); err != nil {
			return err
		}
		if take.GetDraftCaseId() != "" {
			return x.checkLegacyTake(take)
		}
		return nil
	})
}

// checkLegacyTake 不能以单店资格探测其他原单或承接结果。
func (x *workSession) checkLegacyTake(in *api.PersonnelTransferRequest) error {
	id, err := per.RecordID(in.DraftCaseId)
	if err != nil || fmt.Sprint(id) != in.DraftCaseId {
		return ErrInvalid
	}
	rows, err := x.approvalTickets(id)
	if err != nil {
		return err
	}
	if len(rows) != 1 || !rows[0].mayTake(in) {
		return ErrForbidden
	}
	return nil
}
