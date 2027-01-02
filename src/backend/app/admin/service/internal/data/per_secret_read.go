// 逐件复核当前用途和读取资格，已提交许可才可返回正文。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"regexp"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"

	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// SecretRead 仅用于非审批查阅，禁止代替逐件审批核看。
type SecretRead struct {
	Ref     SecretRef // 必须完全匹配
	Book    int64     // 业务账套
	Scope   string    // 授准事项
	User    int64     // 已登录账号
	Binding int64     // 当前绑定
	Purpose string    // 读取动作
}

// digestCode 校验服务端生成的规范摘要。
var digestCode = regexp.MustCompile("^[a-f0-9]{64}$")

// Read 查阅事务失败一律不返回正文。
func (r SecretRepo) Read(ctx context.Context, q SecretRead) ([]byte, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return nil, errSecret
	}
	body, err := r.read(ctx, q)
	// 只记白名单结果，拒绝记录失败和任何内部错误。
	if err != nil {
		return nil, secretFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		clear(body)
		return nil, errSecret
	}
	return body, nil
}

// read 由业务授权方先锁定当前身份与业务对象，再锁资料。
func (r SecretRepo) read(ctx context.Context, q SecretRead) ([]byte, error) {
	if r.DB == nil || r.Keys == nil {
		return nil, errSecretFault
	}
	if r.Authorize == nil || q.Purpose != "DETAIL" || q.User <= 0 || q.Binding <= 0 || q.Book <= 0 || q.Scope == "" {
		return nil, errSecret
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	return r.authorizedRead(ctx, tx, q)
}

// authorizedRead 旧凭据不可代替实时判定。
func (r SecretRepo) authorizedRead(ctx context.Context, tx *ent.Tx, q SecretRead) ([]byte, error) {
	target := materialTarget{tenant: q.Ref.Tenant, book: q.Book, user: q.User, binding: q.Binding, secret: q.Ref.ID, use: q.Scope}
	if err := r.lockRequest(ctx, tx, target); err != nil {
		return nil, err
	}
	scope, err := r.Authorize(ctx, tx, q)
	if err != nil || !digestCode.MatchString(scope) {
		return nil, secretDenied(err)
	}
	row, err := q.Ref.lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	return r.deliver(ctx, tx, delivery{request: q, row: row, scope: scope})
}

// lock 严格限定当前资料版本，拒绝删除中、清除失败和不完整载体。
func (ref SecretRef) lock(ctx context.Context, tx *ent.Tx) (*ent.HcmPerSecret, error) {
	return tx.HcmPerSecret.Query().Where(s.TenantID(ref.Tenant), s.ID(ref.ID), s.UID(ref.UID), s.Item(ref.Item),
		s.Version(ref.Version), s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForUpdate().Only(ctx)
}

// delivery 仅保留已复核的密文和许可摘要。
type delivery struct {
	request SecretRead        // 本次请求
	row     *ent.HcmPerSecret // 目标密文
	scope   string            // 实时授权摘要
	lease   *per.PhotoLease   // 仅识别使用，绑定本次领取及材料
}

// deliver 先复核左闭右开期限，查阅持久化失败即擦除内存。
func (r SecretRepo) deliver(ctx context.Context, tx *ent.Tx, d delivery) ([]byte, error) {
	use, err := r.Uses.current(ctx, tx, d.request)
	if err != nil {
		return nil, err
	}
	if !usable(use) {
		return nil, errSecret
	}
	body, err := r.Keys.verify(d.row)
	if err != nil {
		return nil, errSecretFault
	}
	return d.commit(ctx, tx, use, body)
}

// commit 一旦交付中断、超时、提交失败或异常退出，清除未交出的正文。
func (d delivery) commit(ctx context.Context, tx *ent.Tx, use *ent.HcmPerRetention, body []byte) ([]byte, error) {
	defer func() { clear(body) }()
	if err := d.grant(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// 可信提交后仍须复核截止和取消。
	if ctx.Err() != nil || !usable(use) {
		return nil, errSecret
	}
	out := body
	body = nil
	return out, nil
}

// usable 到期拒读与清除任务进度无关。
func usable(row *ent.HcmPerRetention) bool {
	now := time.Now().UTC()
	return !now.Before(row.FromAt) && (row.UseUntil == nil || now.Before(*row.UseUntil)) && (row.DueAt == nil || now.Before(*row.DueAt))
}

// validCipherDigest 新写和重封只摘要密文字节，旧字段说明曾用 orgDigest(cipher)。
func validCipherDigest(row *ent.HcmPerSecret) bool {
	if row.Cipher == nil {
		return false
	}
	if row.Digest == sumText(*row.Cipher) {
		return true
	}
	// 不把历史格式扩展到证卡、处置说明或其他用途。
	if row.Item != "FIELD_REASON" {
		return false
	}
	old, err := json.Marshal([]any{*row.Cipher})
	return err == nil && row.Digest == sumText(old)
}

// verify 核对密文摘要后按登记版本验读。
func (k *SecretKeys) verify(row *ent.HcmPerSecret) ([]byte, error) {
	if !validCipherDigest(row) {
		return nil, errSecret
	}
	ref := envelope.SecretRef{Tenant: row.TenantID, UID: row.UID, Item: row.Item, Version: row.KeyVersion}
	return k.open(sealedValue{ref, *row.Cipher})
}

// entry 资料查阅、识别与逐件核看共用操作者、授权范围和密文依据。原单由各入口按自己的账套填写。
func (d delivery) entry(ctx context.Context, tx *ent.Tx) *ent.HcmPerViewLogCreate {
	q := d.request
	return tx.HcmPerViewLog.Create().SetTenantID(q.Ref.Tenant).SetBookID(q.Book).SetUserID(q.User).
		SetBindingID(q.Binding).SetPurpose(q.Purpose).SetNillablePersonID(d.row.PersonID).
		SetFieldCode(q.Ref.Item).SetSecretID(q.Ref.ID).SetTraceKey(perlog.Trace(ctx)).SetScopeDigest(d.scope)
}

// ownCase 原单和这次查看在同一个账套才记原单号。同一人可在两个账套的公司任职，资料只登记一份，另一账套的单号不能写进本账套的记录。
func (d delivery) ownCase(ctx context.Context, tx *ent.Tx) (*int64, error) {
	id := d.row.CaseID
	if id == nil {
		return nil, nil
	}
	// 查不出结果时不能当作没有原单，由调用方停止交付。
	own, err := tx.HcmCase.Query().Where(hcmcase.TenantID(d.request.Ref.Tenant), hcmcase.BookID(d.request.Book), hcmcase.ID(*id)).Exist(ctx)
	if err != nil || !own {
		return nil, err
	}
	return id, nil
}

// grant 普通查看只记授准，不提供审批所需的展示凭据。
func (d delivery) grant(ctx context.Context, tx *ent.Tx) error {
	id, err := d.ownCase(ctx, tx)
	if err != nil {
		return err
	}
	row := d.entry(ctx, tx).SetNillableCaseID(id)
	key := rand.Text()
	// 识别查阅额外绑定原件、字段和领取版，不混入审批任务。
	if l := d.lease; l != nil {
		row.SetAssetID(l.Job.Asset).SetRevisionID(l.Job.Revision).SetFieldCode(string(l.Job.Field))
		key = readingPrefix(*l) + key
	}
	return row.SetReadKey(key).SetPhase("GRANTED").Exec(ctx)
}
