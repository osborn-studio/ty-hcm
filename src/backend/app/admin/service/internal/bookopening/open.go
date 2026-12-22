// 新账套、管理授权、有效范围及回执在同一事务内落库。
package bookopening

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// application 锁内二次核准之后才可落库。
type application struct {
	a      identity.Actor   // 真实操作人
	in     *api.BookOpening // 服务端收到的开账意图
	grant  approval         // 精确批准
	digest string           // 申请人、核准项和请求的摘要
}

// Open 库内按操作者和受任人顺序加锁，失败时整笔回滚。
func (s *Store) Open(ctx context.Context, a identity.Actor, in *api.BookOpening) (*api.BookOption, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	req := application{a: a, in: in}
	if err := req.match(); err != nil {
		return nil, err
	}
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	return req.lockedOpen(ctx, tx)
}

// lockedOpen 将身份核验和提交放在同一锁内。
func (req *application) lockedOpen(ctx context.Context, tx *ent.Tx) (*api.BookOption, error) {
	a, in := req.a, req.in
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID}
	if err := roles.LockDirectory(ctx, tx, actor, roles.AccountOperation{TargetID: in.AdminId}); err != nil {
		return nil, err
	}
	out, err := req.execute(ctx, tx)
	if err != nil {
		return nil, translate(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, translate(err)
	}
	return out, nil
}

// translate 只对确定的审批与唯一性错误分类。
func translate(err error) error {
	var dbError *pq.Error
	if errors.As(err, &dbError) && (dbError.Code == "23P01" || dbError.Code == "23505") {
		return ErrConflict
	}
	switch {
	case ent.IsConstraintError(err), err == adminseed.ErrConflict:
		return ErrConflict
	case ent.IsNotFound(err), ent.IsNotSingular(err), err == adminseed.ErrForbidden:
		return ErrForbidden
	case err == adminseed.ErrInvalid:
		return ErrInvalid
	default:
		return err
	}
}

var bookCode = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$") // 企业内稳定编号

// match 审批的组织、期间、受任人不可由提交人改写。
func (req *application) match() error {
	rows, err := available(req.a)
	if err != nil {
		return err
	}
	in := req.in
	for _, r := range rows {
		if r.ID != in.GetApprovalId() {
			continue
		}
		if r.AdminID != in.AdminId || r.OrgID != in.OrgId || r.From.Format(time.RFC3339Nano) != in.From || r.Until.Format(time.RFC3339Nano) != in.Until {
			return ErrForbidden
		}
		if req.grant.ID != "" && req.grant != r {
			return ErrConflict
		}
		req.grant = r
		return req.normalize()
	}
	return ErrForbidden
}

// normalize 只清理展示名两侧空白，禁止修改稳定编号。
func (req *application) normalize() error {
	in := req.in
	in.Name = strings.TrimSpace(in.Name)
	if !bookCode.MatchString(in.Code) || in.Name == "" || utf8.RuneCountInString(in.Name) > 120 || strings.IndexFunc(in.Name, unicode.IsControl) != -1 {
		return ErrInvalid
	}
	if strings.TrimSpace(in.RequestKey) == "" || len(in.RequestKey) > 128 || strings.IndexFunc(in.RequestKey, unicode.IsControl) != -1 {
		return ErrInvalid
	}
	body, err := json.Marshal([]any{req.grant, in})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	req.digest = hex.EncodeToString(sum[:])
	return nil
}

// execute 审批变化或会话被撤销均不得继续，已受理申请仅回读。
func (req *application) execute(ctx context.Context, tx *ent.Tx) (*api.BookOption, error) {
	if err := req.match(); err != nil {
		return nil, err
	}
	if err := identity.RecheckBook(ctx, tx.Client(), req.a); err != nil {
		return nil, err
	}
	prior, err := req.replay(ctx, tx)
	if err != nil || prior != nil {
		return prior, err
	}
	return req.issue(ctx, tx)
}

// issue 核准映射和管理权后一次写入。
func (req *application) issue(ctx context.Context, tx *ent.Tx) (*api.BookOption, error) {
	p, err := provision(ctx, tx.Client(), req.a.TenantID)
	if err != nil {
		return nil, err
	}
	// 企业控制行锁内读取整段组织依据，核对首管前先验证原树。
	query, err := req.openingRange(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	// 首管、组织关联和核准期间的校验共用同一事务。
	id, err := req.create(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	if err = req.link(ctx, tx, id); err != nil {
		return nil, err
	}
	// 用已写入的映射复核全部受影响时段，失败时由外层统一回滚。
	if err = checkVersions(ctx, tx, query); err != nil {
		return nil, err
	}
	return req.receipt(id), nil
}

// replay 复核同一批准和同一意图，防止使用另一次批准替换旧回执。
func (req *application) replay(ctx context.Context, tx *ent.Tx) (*api.BookOption, error) {
	record, err := tx.HcmBookOrg.Query().Where(hcmbookorg.TenantID(int64(req.a.TenantID)),
		hcmbookorg.Or(hcmbookorg.RequestKey(req.in.RequestKey), hcmbookorg.ApprovalID(req.grant.ID))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if record.Digest == nil || *record.Digest != req.digest {
		return nil, ErrConflict
	}
	return req.receipt(record.BookID), nil
}

// receipt 仅确认开账请求，不将本次开账自动设为当前账套。
func (req *application) receipt(id int64) *api.BookOption {
	return &api.BookOption{Id: strconv.FormatInt(id, 10), Name: req.in.Name, Admin: req.a.UserID == req.grant.AdminID}
}

// link 组织核算范围独立于首任管理者任期，后续管理员变更不移动核算节点。
func (req *application) link(ctx context.Context, tx *ent.Tx, id int64) error {
	r := req.grant
	if !r.approved(req.a, time.Now()) {
		return ErrForbidden
	}
	return tx.HcmBookOrg.Create().SetTenantID(int64(r.TenantID)).SetBookID(id).SetOrgID(int64(r.OrgID)).
		SetBusiness(r.Business).SetPurpose(r.Purpose).SetIncludeChildren(r.Children).SetValidFrom(r.From).
		SetApprovalID(r.ID).SetRequestKey(req.in.RequestKey).SetDigest(req.digest).SetEvidence(r.Evidence).Exec(ctx)
}
