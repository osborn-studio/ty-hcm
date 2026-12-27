// 后台识别只按服务器读取的当前办理稿和照片版生成任务，不接受页面提交读数。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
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

// BackgroundRecognition 仅由服务端后台任务构造，按当前照片版生成并保存本机结果。
func BackgroundRecognition(store SecretRepo, engine string, lease time.Duration) RecognitionRepo {
	r := RecognitionRepo{Store: store, Lease: lease, job: true}
	r.Guard = func(ctx context.Context, tx *ent.Tx, q RecognitionAccess) (RecognitionTarget, error) {
		// 后台只接受服务器固定的引擎和既有识别动作。
		if q.Job.Engine != engine || !recognitionAction(q.Action) {
			return RecognitionTarget{}, roles.ErrForbidden
		}
		return backgroundTarget(ctx, tx, q.Job)
	}
	r.Store.Authorize = backgroundPermit(store)
	return r
}

// recognitionAction 后台领取、取图、回写与只读回读复用同一守卫。
func recognitionAction(action string) bool {
	return action == "CLAIM" || action == "PHOTO" || action == "FINISH" || action == "REVIEW"
}

// backgroundPermit 只允许当前领取任务在资料仓储读取原件，不开放普通下载。
func backgroundPermit(store SecretRepo) func(context.Context, *ent.Tx, SecretRead) (string, error) {
	return func(_ context.Context, _ *ent.Tx, q SecretRead) (string, error) {
		// 缺少密钥簿的仓储不能核发识别取图摘要。
		if store.Keys == nil || q.Purpose != "RECOGNITION" || q.Ref.Item != "ASSET" ||
			q.Ref.Tenant != store.Keys.tenant || q.Book <= 0 || q.User <= 0 || q.Binding <= 0 || q.Scope == "" {
			return "", errSecret
		}
		return sumText([]byte(fmt.Sprintf("%d/%d/%d/%d/%s/%s", q.Ref.Tenant, q.Book, q.User, q.Binding, q.Ref.UID, q.Scope))), nil
	}
}

// openJob 先按持久照片行取后台锁，再按原账套、原单和照片顺序锁定。
func (r RecognitionRepo) openJob(ctx context.Context, tx *ent.Tx, j per.PhotoRequest, action string) (*recognitionTx, error) {
	asset := &ent.HcmPerAsset{ID: j.Asset, TenantID: j.Tenant}
	var owner recognitionOwner
	var keys materialKeys
	related := func(c context.Context, t *ent.Tx) ([]uint32, error) {
		// 锁前后都从数据库重算当前经办身份及全部关联账号。
		next, err := recognitionOwnerFor(c, t, j)
		if err != nil {
			return nil, errSecret
		}
		k := materialKeys{target: materialTarget{tenant: j.Tenant, book: j.Book, user: next.user, binding: next.binding, revision: j.Revision}, actor: next.actor}
		ids, err := k.discover(c, t)
		if err != nil {
			return nil, errSecret
		}
		owner, keys = next, k
		return ids, nil
	}
	if _, err := roles.LockPersonnelJob(ctx, tx, asset, related); err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	// 锁后再核一次账号、绑定和单据版本，变化则整笔放弃。
	next, err := recognitionOwnerFor(ctx, tx, j)
	if err != nil || owner.user <= 0 || owner.matches(next, j) != nil || keys.lockScope(ctx, tx) != nil {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	r.Store.Session = owner.actor
	current, err := r.Guard(ctx, tx, RecognitionAccess{j, action})
	t := &recognitionTx{tx, current, r.Store}
	if err != nil || current.User != owner.user || current.Member != owner.member || current.Binding != owner.binding ||
		!current.matches(j) || !t.lockAsset(ctx) || !t.permitted(ctx, action) {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	return t, nil
}

// matches 核对锁后仍为同一经办、绑定和原单版本。
func (o recognitionOwner) matches(next recognitionOwner, j per.PhotoRequest) error {
	if o.doc == nil || next.doc == nil || o.doc.ID != next.doc.ID || o.doc.Version != next.doc.Version ||
		o.doc.FillEpoch != next.doc.FillEpoch || o.doc.RevisionID != j.Revision || o.user != next.user || o.member != next.member ||
		o.binding != next.binding || o.epoch != next.epoch || o.key != next.key {
		return errSecret
	}
	return nil
}

// recognitionOwnerFor 从当前办理稿、修订和真实绑定定位后台识别身份。
func recognitionOwnerFor(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (recognitionOwner, error) {
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(j.Tenant), d.BookID(j.Book), d.RevisionID(j.Revision), d.Kind("ENTRY")).Only(ctx)
	if err != nil || !recognitionStage(doc.Stage) || doc.OwnerBindingID <= 0 || doc.OwnerMember <= 0 || doc.EffectiveOn == nil {
		return recognitionOwner{}, errSecret
	}
	// 仅草稿修订上的当前照片属于待识别任务。
	rev, err := tx.HcmRevision.Get(ctx, j.Revision)
	if err != nil || rev.TenantID != j.Tenant || rev.BookID != j.Book || rev.CaseID != doc.CaseID || rev.FormKey != "entry" || rev.ApprovalState != "DRAFT" {
		return recognitionOwner{}, errSecret
	}
	binding, err := tx.HcmPersonBinding.Get(ctx, doc.OwnerBindingID)
	if err != nil || binding.UserID <= 0 || binding.PersonKey == "" {
		return recognitionOwner{}, errSecret
	}
	ok, err := tx.User.Query().Where(user.ID(uint32(binding.UserID)), user.TenantID(uint32(j.Tenant))).Exist(ctx)
	if err != nil || !ok {
		return recognitionOwner{}, errSecret
	}
	epoch, err := tx.HcmAccountEpoch.Get(ctx, binding.UserID)
	if err != nil || epoch.Version <= 0 {
		return recognitionOwner{}, errSecret
	}
	actor := roles.Actor{TenantID: uint32(j.Tenant), BookID: j.Book, UserID: uint32(binding.UserID), MembershipID: uint32(doc.OwnerMember), Epoch: epoch.Version}
	return recognitionOwner{actor: actor, doc: doc, user: binding.UserID, member: doc.OwnerMember, binding: binding.ID, epoch: epoch.Version, key: binding.PersonKey}, nil
}

// recognitionStage 只保留仍在填写或核验中的入职步骤。
func recognitionStage(stage string) bool {
	switch stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "RETURNED":
		return true
	}
	return false
}

// backgroundTarget 由当前版本和字段摘要重新装配识别目标，不接收页面任务内容。
func backgroundTarget(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (RecognitionTarget, error) {
	owner, err := recognitionOwnerFor(ctx, tx, j)
	if err != nil {
		return RecognitionTarget{}, errSecret
	}
	day := owner.doc.EffectiveOn.Format(time.DateOnly)
	current, err := CurrentPhoto(owner.doc, j.Field, day, j.Engine)
	if err != nil || current != j {
		return RecognitionTarget{}, roles.ErrForbidden
	}
	target, err := ComparisonTarget(ctx, tx, owner.doc, current)
	if err != nil {
		return RecognitionTarget{}, roles.ErrForbidden
	}
	target.User, target.Member, target.Binding = owner.user, owner.member, owner.binding
	target.Actor, target.Principal, target.Target.Start = owner.key, "", day
	return target, nil
}
