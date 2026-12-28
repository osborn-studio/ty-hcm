// 后台识别只按服务器读取的当前办理稿和照片版生成任务，不接受页面提交读数。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// recognitionOwner 后台任务归属的当前单据经办身份及锁内版本。
type recognitionOwner struct {
	actor   roles.Actor       // 锁与后台上下文使用的身份
	doc     *ent.HcmPerDocket // 当前办理稿
	user    int64             // 平台账号
	member  int64             // 企业成员
	binding int64             // 当前绑定
	epoch   int64             // 账号代次
	key     string            // 实际经办自然人键
}

// recognitionLock 锁前发现的经办身份和统一审批锁范围。
type recognitionLock struct {
	owner recognitionOwner // 当前经办身份
	keys  materialKeys     // 原单、人员与账号锁前查键
}

// backgroundGuardFactory 由目录权限包注册，保证后台仓储默认也走前台等价核验。
var backgroundGuardFactory func(*ent.Client, string) RecognitionGuard

// RegisterBackgroundGuard 由目录权限包启动时注入后台照片资格守卫。
func RegisterBackgroundGuard(f func(*ent.Client, string) RecognitionGuard) {
	backgroundGuardFactory = f
}

// BackgroundRecognition 仅由服务端后台任务构造；未注入时也使用已注册的前台等价守卫。
func BackgroundRecognition(store SecretRepo, engine string, lease time.Duration, guards ...RecognitionGuard) RecognitionRepo {
	r := RecognitionRepo{Store: store, Lease: lease, job: true}
	check, serverCheck := backgroundRecognitionCheck(store, engine, guards...)
	r.serverCheck = serverCheck
	r.Guard = func(ctx context.Context, tx *ent.Tx, q RecognitionAccess) (RecognitionTarget, error) {
		// 后台只接受服务器固定的引擎和既有识别动作。
		if q.Job.Engine != engine || !recognitionAction(q.Action) {
			return RecognitionTarget{}, roles.ErrForbidden
		}
		// 守卫自身必须重新查询当前权限，失败统一不领取、不取图。
		target, err := check(ctx, tx, q)
		if err != nil || !target.matches(q.Job) {
			return RecognitionTarget{}, roles.ErrForbidden
		}
		return target, nil
	}
	r.Store.Authorize = backgroundPermit(store)
	return r
}

// backgroundRecognitionCheck 只选择已注入或已注册的前台等价守卫，缺省一律拒绝。
func backgroundRecognitionCheck(store SecretRepo, engine string, guards ...RecognitionGuard) (RecognitionGuard, bool) {
	if len(guards) > 0 && guards[0] != nil {
		return guards[0], true
	}
	if backgroundGuardFactory != nil && store.DB != nil {
		return backgroundGuardFactory(store.DB, engine), true
	}
	return func(context.Context, *ent.Tx, RecognitionAccess) (RecognitionTarget, error) {
		return RecognitionTarget{}, roles.ErrForbidden
	}, false
}

// recognitionAction 领取、取图、回写和只读提示均须经过实际身份和资料守卫。
func recognitionAction(action string) bool {
	return action == "CLAIM" || action == "PHOTO" || action == "FINISH" || action == "HINT"
}

// backgroundPermit 只允许当前领取任务在资料仓储读取原件，不开放普通下载。
func backgroundPermit(store SecretRepo) func(context.Context, *ent.Tx, SecretRead) (string, error) {
	return func(_ context.Context, _ *ent.Tx, q SecretRead) (string, error) {
		// 缺少密钥簿的仓储不能核发识别取图摘要。
		if store.Keys == nil || q.Purpose != "RECOGNITION" || q.Ref.Item != "ASSET" ||
			q.Ref.Tenant != store.Keys.tenant || q.Book <= 0 || q.User <= 0 || q.Binding <= 0 || q.Scope == "" {
			return "", errSecret
		}
		// 摘要只绑定本次资料用途和任务身份，不写入任何原文。
		return sumText([]byte(fmt.Sprintf("%d/%d/%d/%d/%s/%s", q.Ref.Tenant, q.Book, q.User, q.Binding, q.Ref.UID, q.Scope))), nil
	}
}

// openJob 先按持久照片行取后台锁，再按原账套、原单和照片顺序锁定。
func (r RecognitionRepo) openJob(ctx context.Context, tx *ent.Tx, j per.PhotoRequest, action string) (*recognitionTx, error) {
	owner, err := r.lockBackground(ctx, tx, j)
	if err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	current, err := r.guardedTarget(ctx, tx, owner, RecognitionAccess{j, action})
	if err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	// 读取与回写必须使用守卫最终核定的实际账号，不能停留在旧经办。
	r.Store.Session = backgroundSessionActor(j, current, owner)
	t := &recognitionTx{tx, current, r.Store}
	if !t.prepare(ctx, j, action) {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	return t, nil
}

// guardedTarget 在当前权限守卫下重查目标，并拒绝不在当前原单资格内的身份。
func (r RecognitionRepo) guardedTarget(ctx context.Context, tx *ent.Tx, owner recognitionOwner, q RecognitionAccess) (RecognitionTarget, error) {
	current, err := r.Guard(ctx, tx, q)
	if err != nil || (!r.serverCheck && !backgroundMatches(current, owner)) {
		return RecognitionTarget{}, errSecret
	}
	return current, nil
}

// backgroundSessionActor 用最终核定的目标组装资料读写会话。
func backgroundSessionActor(j per.PhotoRequest, current RecognitionTarget, owner recognitionOwner) roles.Actor {
	epoch := current.Epoch
	if epoch <= 0 {
		epoch = owner.epoch
	}
	return roles.Actor{TenantID: uint32(j.Tenant), BookID: j.Book, UserID: uint32(current.User), MembershipID: uint32(current.Member), Epoch: epoch}
}

// prepare 已核项、换版或非当前任务不得领取、取图或写回。
func (t *recognitionTx) prepare(ctx context.Context, j per.PhotoRequest, action string) bool {
	return t.matches(j) && t.lockAsset(ctx) && (action == "HINT" || t.permitted(ctx))
}

// lockBackground 在持久照片行上取得后台锁，并复核经办与统一审批范围。
func (r RecognitionRepo) lockBackground(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (recognitionOwner, error) {
	locked, err := lockRecognitionJob(ctx, tx, j)
	if err != nil {
		return recognitionOwner{}, err
	}
	// 锁后再核当前单据版本，变化则整笔放弃。
	next, err := recognitionOwnerFor(ctx, tx, j)
	if err != nil || locked.owner.user <= 0 || locked.owner.matches(next, j) != nil {
		return recognitionOwner{}, errSecret
	}
	if err := locked.keys.lockScope(ctx, tx); err != nil {
		return recognitionOwner{}, errSecret
	}
	return locked.owner, nil
}

// lockRecognitionJob 按持久照片行取得后台企业锁和全部关联账号锁。
func lockRecognitionJob(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (recognitionLock, error) {
	asset := &ent.HcmPerAsset{ID: j.Asset, TenantID: j.Tenant}
	var locked recognitionLock
	related := func(c context.Context, t *ent.Tx) ([]uint32, error) {
		// 锁前后都从数据库重算当前经办身份和全部关联账号。
		next, ids, err := recognitionLockFor(c, t, j)
		if err != nil {
			return nil, err
		}
		locked = next
		return ids, nil
	}
	// 只有持久照片任务可取得后台锁，锁内仍复核企业和原单。
	if _, err := roles.LockPersonnelJob(ctx, tx, asset, related); err != nil {
		return recognitionLock{}, errSecret
	}
	return locked, nil
}

// recognitionLockFor 从当前单据发现经办身份，并返回统一锁序所需关联账号。
func recognitionLockFor(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (recognitionLock, []uint32, error) {
	owner, err := recognitionOwnerFor(ctx, tx, j)
	if err != nil {
		return recognitionLock{}, nil, errSecret
	}
	// 原单、人员和历次参与方共用审批锁范围。
	keys := materialKeys{target: materialTarget{tenant: j.Tenant, book: j.Book, user: owner.user, binding: owner.binding, revision: j.Revision}, actor: owner.actor}
	ids, err := keys.discover(ctx, tx)
	if err != nil {
		return recognitionLock{}, nil, errSecret
	}
	return recognitionLock{owner: owner, keys: keys}, ids, nil
}

// backgroundMatches 守卫返回的目标必须仍是本次锁定的同一经办和绑定。
func backgroundMatches(current RecognitionTarget, owner recognitionOwner) bool {
	return current.User == owner.user && current.Member == owner.member && current.Binding == owner.binding
}

// matches 核对锁后仍为同一经办、绑定和原单版本。
func (o recognitionOwner) matches(next recognitionOwner, j per.PhotoRequest) error {
	// 原单版本、填写代次或绑定任一变化都不能沿用旧任务。
	if o.doc == nil || next.doc == nil || o.doc.ID != next.doc.ID || o.doc.Version != next.doc.Version ||
		o.doc.FillEpoch != next.doc.FillEpoch || o.doc.RevisionID != j.Revision || o.user != next.user || o.member != next.member ||
		o.binding != next.binding || o.epoch != next.epoch || o.key != next.key {
		return errSecret
	}
	return nil
}

// recognitionOwnerFor 从当前办理稿、修订和真实绑定定位后台识别身份。
func recognitionOwnerFor(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (recognitionOwner, error) {
	doc, err := activeEntryDoc(ctx, tx, j)
	if err != nil {
		return recognitionOwner{}, errSecret
	}
	binding, epoch, err := currentOwnerBinding(ctx, tx, doc, j.Tenant)
	if err != nil {
		return recognitionOwner{}, errSecret
	}
	actor := roles.Actor{TenantID: uint32(j.Tenant), BookID: j.Book, UserID: uint32(binding.UserID), MembershipID: uint32(doc.OwnerMember), Epoch: epoch}
	return recognitionOwner{actor: actor, doc: doc, user: binding.UserID, member: doc.OwnerMember, binding: binding.ID, epoch: epoch, key: binding.PersonKey}, nil
}

// activeEntryDoc 只接受草稿修订上仍在填写或核验中的入职办理稿。
func activeEntryDoc(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (*ent.HcmPerDocket, error) {
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(j.Tenant), d.BookID(j.Book), d.RevisionID(j.Revision), d.Kind("ENTRY")).Only(ctx)
	if err != nil || !recognitionStage(doc.Stage) || doc.OwnerBindingID <= 0 || doc.OwnerMember <= 0 || doc.EffectiveOn == nil {
		return nil, errSecret
	}
	// 仅草稿修订上的当前照片属于待识别任务。
	rev, err := tx.HcmRevision.Get(ctx, j.Revision)
	if err != nil || rev.TenantID != j.Tenant || rev.BookID != j.Book || rev.CaseID != doc.CaseID || rev.FormKey != "entry" || rev.ApprovalState != "DRAFT" {
		return nil, errSecret
	}
	return doc, nil
}

// ownerCheck 是当前经办资格重验所需的账号、成员和时刻。
type ownerCheck struct {
	user   int64     // 账号主键
	member int64     // 原单经办成员
	tenant int64     // 所在企业
	now    time.Time // 当前核验时刻
}

// currentOwnerBinding 核对当前经办绑定、活跃账号、有效成员和账号代次。
func currentOwnerBinding(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, tenant int64) (*ent.HcmPersonBinding, int64, error) {
	now := time.Now().UTC()
	binding, err := tx.HcmPersonBinding.Get(ctx, doc.OwnerBindingID)
	if err != nil || binding.UserID <= 0 || binding.PersonKey == "" || binding.EndedAt != nil || binding.BoundAt.After(now) {
		return nil, 0, errSecret
	}
	// 绑定必须仍是该账号唯一未结束且已生效的关联。
	check := ownerCheck{user: binding.UserID, member: doc.OwnerMember, tenant: tenant, now: now}
	current, err := tx.HcmPersonBinding.Query().Where(b.UserID(binding.UserID), b.EndedAtIsNil(), b.BoundAtLTE(now)).Count(ctx)
	if err != nil || current != 1 || ownerAccount(ctx, tx, check) != nil || ownerMember(ctx, tx, check) != nil {
		return nil, 0, errSecret
	}
	epoch, err := tx.HcmAccountEpoch.Get(ctx, binding.UserID)
	if err != nil || epoch.Version <= 0 {
		return nil, 0, errSecret
	}
	return binding, epoch.Version, nil
}

// ownerAccount 账号必须正常、未删除且未锁定。
func ownerAccount(ctx context.Context, tx *ent.Tx, c ownerCheck) error {
	ok, err := tx.User.Query().Where(user.ID(uint32(c.user)), user.TenantID(uint32(c.tenant)), user.StatusEQ(user.StatusNormal),
		user.DeletedAtIsNil(), user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(c.now))).Exist(ctx)
	if err != nil || !ok {
		return errSecret
	}
	return nil
}

// ownerMember 当前唯一有效成员必须就是原单经办成员。
func ownerMember(ctx context.Context, tx *ent.Tx, c ownerCheck) error {
	rows, err := tx.Membership.Query().Where(m.TenantID(uint32(c.tenant)), m.UserID(uint32(c.user)), m.StatusEQ(m.StatusActive), m.DeletedAtIsNil(),
		m.Or(m.StartAtIsNil(), m.StartAtLTE(c.now)), m.Or(m.EndAtIsNil(), m.EndAtGT(c.now))).Limit(2).All(ctx)
	if err != nil || len(rows) != 1 || int64(rows[0].ID) != c.member {
		return errSecret
	}
	return nil
}

// recognitionStage 只保留仍在填写或核验中的入职步骤。
func recognitionStage(stage string) bool {
	switch stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "RETURNED":
		return true
	}
	return false
}
