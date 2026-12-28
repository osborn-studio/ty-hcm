// 后台本人填写照片识别沿用当前本人入口、真实绑定和原表单权限，不信任旧照片记录。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// backgroundSelfProof 是本人入口重验后的绑定身份和业务日。
type backgroundSelfProof struct {
	access *ent.HcmPerEntryAccess // 当前可写的本人入口
	me     *scopeproof.Colleague  // 当前账号、成员和绑定身份
	day    string                 // 原单当前生效日
}

// BackgroundSelfTarget 仅在当前本人入口、绑定、成员和照片权限仍有效时返回识别目标。
func BackgroundSelfTarget(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, j per.PhotoRequest) (RecognitionTarget, error) {
	proof, err := backgroundSelfProofFor(ctx, tx, doc, j)
	if err != nil {
		return RecognitionTarget{}, errSecret
	}
	// 任务必须仍是当前照片与字段版本，不能使用旧识别依据。
	current, err := CurrentPhoto(doc, j.Field, proof.day, j.Engine)
	if err != nil || current != j {
		return RecognitionTarget{}, errSecret
	}
	target, err := ComparisonTarget(ctx, tx, doc, current)
	if err != nil {
		return RecognitionTarget{}, errSecret
	}
	// 取图与回写记当前本人入口绑定的账号代次，不沿用原单经办。
	target.User, target.Member, target.Binding = proof.access.UserID, proof.access.MemberID, *proof.access.BindingID
	target.Actor, target.Epoch, target.Target.Start = proof.me.Person, proof.access.Epoch, proof.day
	return target, nil
}

// backgroundSelfProofFor 一次复核本人入口、绑定、成员和当前照片权限。
func backgroundSelfProofFor(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, j per.PhotoRequest) (backgroundSelfProof, error) {
	access, err := backgroundEntryAccess(ctx, tx, doc)
	if err != nil {
		return backgroundSelfProof{}, err
	}
	reader, err := backgroundSelfReader(doc, access)
	if err != nil {
		return backgroundSelfProof{}, err
	}
	// 当前入口须仍有效、可写且覆盖该照片槽位字段。
	if !reader.current() || reader.authorize(ctx, tx) != nil {
		return backgroundSelfProof{}, errSecret
	}
	category, _, ok := backgroundPhotoKey(j.Field)
	if !ok || !reader.photoRight(doc, category) {
		return backgroundSelfProof{}, errSecret
	}
	// 账号、成员、唯一当前绑定和有效日期都须重验。
	me, err := backgroundSelfMember(ctx, tx, doc, access)
	if err != nil || doc.EffectiveOn == nil {
		return backgroundSelfProof{}, errSecret
	}
	return backgroundSelfProof{access: access, me: me, day: doc.EffectiveOn.Format(time.DateOnly)}, nil
}

// backgroundEntryAccess 取本单唯一未失效的本人入口，过期或已取消不算当前入口。
func backgroundEntryAccess(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (*ent.HcmPerEntryAccess, error) {
	access, err := tx.HcmPerEntryAccess.Query().Where(e.TenantID(doc.TenantID), e.BookID(doc.BookID), e.CaseID(doc.CaseID),
		e.StateNEQ("INVALID")).Only(ctx)
	if err != nil || access.BindingID == nil || access.State != "WRITABLE" {
		return nil, errSecret
	}
	return access, nil
}

// backgroundSelfReader 按当前入口构造与本人前台相同的页面、身份和动作许可。
func backgroundSelfReader(doc *ent.HcmPerDocket, access *ent.HcmPerEntryAccess) (EntryReader, error) {
	if access == nil || access.BindingID == nil {
		return EntryReader{}, errSecret
	}
	actor := roleActor(access)
	page := DocketPage{Case: doc.CaseID, Revision: doc.RevisionID, Version: doc.Version, OwnerEpoch: doc.OwnerEpoch, FillEpoch: doc.FillEpoch}
	grant := per.DeskAccess{Tenant: doc.TenantID, Root: doc.SubjectKey, Current: true, Self: true, Allowed: []string{"SAVE", "SUPPLEMENT"}}
	return EntryReader{Page: page, Actor: actor, Access: access, Grant: grant}, nil
}

// roleActor 从当前入口取受控账号与成员代次，不接受请求方自报。
func roleActor(access *ent.HcmPerEntryAccess) roles.Actor {
	return roles.Actor{TenantID: uint32(access.TenantID), BookID: access.BookID, UserID: uint32(access.UserID), MembershipID: uint32(access.MemberID), Epoch: access.Epoch}
}

// backgroundSelfMember 用统一身份快照复核正常账号、有效成员、唯一当前绑定和代次。
func backgroundSelfMember(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, access *ent.HcmPerEntryAccess) (*scopeproof.Colleague, error) {
	now := time.Now().UTC()
	key := scopeproof.Key{TenantID: uint32(doc.TenantID), BookID: doc.BookID, UserID: uint32(access.UserID), MembershipID: uint32(access.MemberID), Epoch: access.Epoch, At: now}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), key)
	if err != nil {
		return nil, err
	}
	me := team.Members[uint32(access.MemberID)]
	// 成员、账号、绑定和自然人必须同时对应入口与当前原单。
	if me == nil || me.UserID != uint32(access.UserID) || me.BindingID != *access.BindingID || me.Person != doc.SubjectKey {
		return nil, errSecret
	}
	return me, nil
}

// backgroundPhotoKey 返回本人入口的照片类别和字段权限键。
func backgroundPhotoKey(field per.PhotoField) (string, string, bool) {
	switch field {
	case per.CardBank, per.CardNumber, per.CardHolder:
		return "BANK_CARD", photoKey(UploadPlan{Category: "BANK_CARD"}), true
	case per.IDName, per.IDType, per.IDNumber, per.IDExpiry:
		return "ID_BOTH", photoKey(UploadPlan{Category: "ID_BOTH"}), true
	}
	return "", "", false
}
