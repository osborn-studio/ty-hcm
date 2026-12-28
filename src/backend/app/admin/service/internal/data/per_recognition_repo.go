// 识别仓储只在业务方按统一锁序复核当前授权和版本后操作。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// RecognitionRepo 调用方须配置当前业务身份复核以及任务租期。
type RecognitionRepo struct {
	Store       SecretRepo                                                                   // 已装载密钥的资料仓储
	Guard       func(context.Context, *ent.Tx, RecognitionAccess) (RecognitionTarget, error) // 复核本人、字段、锁定修订和代次
	Lease       time.Duration                                                                // 独立于本地引擎超时的领取租期
	job         bool                                                                         // 服务器生成任务，不经页面会话
	serverCheck bool                                                                         // 已注入前台等价的后台资格守卫
}

// RecognitionGuard 后台按当前账号、绑定、成员、经办和照片权限重建识别目标。
type RecognitionGuard func(context.Context, *ent.Tx, RecognitionAccess) (RecognitionTarget, error)

// RecognitionAccess 守卫按实际动作验证权限，领取不能替代核实权。
type RecognitionAccess struct {
	Job    per.PhotoRequest // 被请求版本
	Action string           // 领取、取图、写回或只读提示
}

// RecognitionTarget 以业务锁内查询为准，依据摘要应绑定相关姓名及待入职日。
type RecognitionTarget struct {
	Input     Comparison       // 仅采纳时解析的授权比对引用。
	Job       per.PhotoRequest // 当前单据、引擎、关联依据和核验代次
	Asset     UploadedAsset    // 当前照片
	Target    per.PhotoTarget  // 仅采纳时需要当前值
	Use       SecretUse        // 核准用途及留存责任
	User      int64            // 授权账号
	Member    int64            // 当前成员
	Binding   int64            // 当前绑定
	Actor     string           // 实际经办
	Principal string           // 被代理人
	Epoch     int64            // 实际账号代次
}

// recognitionTx 已锁定当前资料的短事务。
type recognitionTx struct {
	*ent.Tx                      // 使用同一事务
	RecognitionTarget            // 已获权目标
	store             SecretRepo // 本企业资料仓储
}

// open 任何动作先复核最新业务依赖，缺少守卫就拒绝。
func (r RecognitionRepo) open(ctx context.Context, j per.PhotoRequest, action string) (*recognitionTx, error) {
	if !recognitionAction(action) {
		return nil, errSecret
	}
	if !j.Valid() || r.Store.DB == nil || r.Store.Keys == nil || r.Guard == nil || r.Store.Keys.tenant != j.Tenant {
		return nil, errSecret
	}
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return nil, errSecret
	}
	// 后台任务按持久照片行走统一后台锁，不接受页面会话。
	if r.job {
		return r.openJob(ctx, tx, j, action)
	}
	current, err := r.lockedTarget(ctx, tx, RecognitionAccess{j, action})
	t := &recognitionTx{tx, current, r.Store}
	// 已核项只可回读提示，不再领取、取图或写回。
	if err != nil || !t.prepare(ctx, j, action) {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	return t, nil
}

// CurrentHint 只读当前照片版和字段的既有提示，复用现有读取不另写查询。
func (r RecognitionRepo) CurrentHint(ctx context.Context, j per.PhotoRequest) (per.PhotoHint, error) {
	t, err := r.open(ctx, j, "HINT")
	if err != nil {
		return per.PhotoHint{}, errSecret
	}
	defer cleanup.Finish(t.Rollback)
	// 当前版本无结果时沿用照片来源生成人工核对提示。
	result, err := EntryPhotoResult(ctx, t.Tx, j)
	if err != nil {
		return per.PhotoHint{}, err
	}
	return per.PhotoHint{Field: j.Field, Source: t.Target.Source(), Result: result}, nil
}

// lockedTarget 先锁定当前登录账号和任务所属原单。守卫仅在同一事务中复核。
func (r RecognitionRepo) lockedTarget(ctx context.Context, tx *ent.Tx, q RecognitionAccess) (RecognitionTarget, error) {
	a := r.Store.Session
	target := materialTarget{tenant: q.Job.Tenant, book: q.Job.Book, user: int64(a.UserID), revision: q.Job.Revision}
	if err := r.Store.lockRequest(ctx, tx, target); err != nil {
		return RecognitionTarget{}, errSecret
	}
	current, err := r.Guard(ctx, tx, q)
	if err != nil || current.User != int64(a.UserID) || current.Member != int64(a.MembershipID) {
		return RecognitionTarget{}, errSecret
	}
	// 即使任务版本正确，绑定不属于登录账号也不能交付。
	binding, err := tx.HcmPersonBinding.Get(ctx, current.Binding)
	if err != nil || binding.UserID != current.User {
		return RecognitionTarget{}, errSecret
	}
	return current, nil
}

// matches 防止跨账套、跨字段或改版后冒用旧任务。
func (c RecognitionTarget) matches(j per.PhotoRequest) bool {
	return c.Job == j && c.Asset.ID == j.Asset && c.Asset.Edition == j.Edition && c.Target.Field == j.Field &&
		c.Asset.Ref.Item == "ASSET" && c.Asset.Ref.Tenant == j.Tenant && c.Use.Tenant == j.Tenant && c.Use.Book == j.Book &&
		c.Use.valid(time.Now().UTC()) && c.User > 0 && c.Binding > 0 && c.Member > 0 && c.Actor != "" && c.correctSlot()
}

// correctSlot 明确核对照片槽位，避免用其他材料调用识别器。
func (c RecognitionTarget) correctSlot() bool {
	switch c.Asset.Category {
	case "ID_FRONT":
		return !c.Target.OtherDocument && c.front()
	case "ID_BACK":
		return !c.Target.OtherDocument && c.Job.Field == per.IDExpiry
	// 合件可比两面，其他证件资料页只供人工。
	case "ID_BOTH":
		return !c.Target.OtherDocument && (c.front() || c.Job.Field == per.IDExpiry)
	case "ID_INFO":
		return c.Target.OtherDocument && (c.front() || c.Job.Field == per.IDExpiry)
	case "BANK_CARD":
		return c.Job.Field == per.CardBank || c.Job.Field == per.CardNumber || c.Job.Field == per.CardHolder
	}
	return false
}

// front 人像面只对照姓名、类型和号码。
func (c RecognitionTarget) front() bool {
	return c.Job.Field == per.IDName || c.Job.Field == per.IDType || c.Job.Field == per.IDNumber
}

// lockAsset 照片行同时串行化该原件的领取、回写和人工核实。
func (t *recognitionTx) lockAsset(ctx context.Context) bool {
	j := t.Job
	_, err := t.HcmPerAsset.Query().Where(a.TenantID(j.Tenant), a.ID(j.Asset), a.Edition(j.Edition),
		a.SecretID(t.Asset.Ref.ID), a.Category(t.Asset.Category), a.SupersededAtIsNil()).ForUpdate().Only(ctx)
	return err == nil
}

// pending 当前字段代次一经人工核定，旧任务再也不能写回。
func (t *recognitionTx) pending(ctx context.Context) bool {
	j := t.Job
	exists, err := t.HcmPerReview.Query().Where(v.TenantID(j.Tenant), v.BookID(j.Book), v.RevisionID(j.Revision),
		v.Kind("FIELD"), v.ObjectKeyIn(string(j.Field), reviewItemKey(j.Field)), v.Generation(j.Generation), v.StateNEQ("INVALID")).Exist(ctx)
	return err == nil && !exists
}

// permitted 同一业务依据已有读数时即使切换引擎也只能由人工核实。
func (t *recognitionTx) permitted(ctx context.Context) bool {
	if !t.pending(ctx) {
		return false
	}
	exists, err := t.reading().Exist(ctx)
	return err == nil && !exists
}

// reading 重拍或字段摘要变化才建立新的比对依据。
func (t *recognitionTx) reading() *ent.HcmPerRecognitionQuery {
	j := t.Job
	return t.HcmPerRecognition.Query().Where(m.TenantID(j.Tenant), m.AssetID(j.Asset),
		m.FieldCode(string(j.Field)), m.BasisDigest(j.Basis), m.State("DONE"))
}

// task 最新一版照片、字段、引擎和业务依据共同确定唯一识别任务。
func (t *recognitionTx) task(ctx context.Context) (*ent.HcmPerRecognition, error) {
	j := t.Job
	return t.HcmPerRecognition.Query().Where(m.TenantID(j.Tenant), m.AssetID(j.Asset), m.FieldCode(string(j.Field)),
		m.EngineVersion(j.Engine), m.BasisDigest(j.Basis)).ForUpdate().Only(ctx)
}

// Claim 短事务领取后即放开业务锁，不等待识别进程。
func (r RecognitionRepo) Claim(ctx context.Context, j per.PhotoRequest) (per.PhotoLease, error) {
	if r.Lease <= 0 {
		return per.PhotoLease{}, errSecret
	}
	// 领取前按本企业核对识别用到的每一种用途密钥，缺任一种都不领取。
	if r.materials(j) != nil {
		return per.PhotoLease{}, errSecret
	}
	t, err := r.open(ctx, j, "CLAIM")
	if err != nil {
		return per.PhotoLease{}, errSecret
	}
	defer cleanup.Finish(t.Rollback)
	// 先提交租约再开始读取资料。
	row, err := t.claim(ctx, time.Now().UTC().Add(r.Lease))
	if err != nil {
		return per.PhotoLease{}, errSecret
	}
	// 先锁本次领取行，再按取图和采纳相同的顺序核资料、用途。
	if _, err = t.currentUse(ctx); err != nil || t.Commit() != nil {
		return per.PhotoLease{}, errSecret
	}
	return per.PhotoLease{Job: j, ID: row.ID, Version: row.Version, Manual: !t.Target.Automatic()}, nil
}

// claim 只允许转人工未核或领取超时的同项再次识别。
func (t *recognitionTx) claim(ctx context.Context, until time.Time) (*ent.HcmPerRecognition, error) {
	row, err := t.task(ctx)
	j := t.Job
	if ent.IsNotFound(err) {
		return t.HcmPerRecognition.Create().SetTenantID(j.Tenant).SetAssetID(j.Asset).SetFieldCode(string(j.Field)).
			SetEngineVersion(j.Engine).SetBasisDigest(j.Basis).SetLeaseUntil(until).SetState("PROCESSING").Save(ctx)
	}
	if err != nil || !canRetryReading(row) {
		return nil, errSecret
	}
	return t.HcmPerRecognition.UpdateOne(row).Where(m.Version(row.Version)).SetState("PROCESSING").
		ClearVerdict().SetLeaseUntil(until).AddVersion(1).Save(ctx)
}

// canRetryReading 任何已生成读数的结果都不覆盖。
func canRetryReading(row *ent.HcmPerRecognition) bool {
	return row.ResultSecretID == nil && (row.State == "MANUAL" || row.State == "PROCESSING" &&
		row.LeaseUntil != nil && !time.Now().UTC().Before(*row.LeaseUntil))
}

// active 每次识别调用必须持有当前领取版本。
func (t *recognitionTx) active(ctx context.Context, l per.PhotoLease) (*ent.HcmPerRecognition, error) {
	row, err := t.task(ctx)
	if err != nil || l.Manual == t.Target.Automatic() || row.ID != l.ID || row.Version != l.Version ||
		row.State != "PROCESSING" || row.LeaseUntil == nil || !time.Now().UTC().Before(*row.LeaseUntil) {
		return nil, errSecret
	}
	return row, nil
}
