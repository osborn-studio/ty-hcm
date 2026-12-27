// 换卡和资料更正共用受控分块上传、归单和原件检查，只给有权限的 HR 办理。
package service

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	rt "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

const materialAction = "PER_PROFILE_ASSET"

var materialDigestCode = regexp.MustCompile("^[a-f0-9]{64}$")

// materialInput 已校验的上传意图，三个阶段共用。
type materialInput struct {
	person            int64
	purpose, category string
	requestID, phase  string
	basis             string
	extension, digest string
	partDigest        string
	sequence, ordinal int32
	edition, size     int64
	content           []byte
}

// UploadProfileMaterial 受理有权限 HR 的新卡照片或资料更正材料分块上传。
func (s *Platform) UploadProfileMaterial(ctx context.Context, in *api.ProfileMaterialUpload) (*api.ProfileMaterialUploadReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileMaterialUploadReply, error) {
		if s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		mi, err := materialInputOf(in)
		if err != nil {
			return nil, err
		}
		prep, err := s.materialPrepare(ctx, access, in, mi)
		if err != nil {
			return nil, err
		}
		if prep.replay != nil {
			return prep.replay, nil
		}
		return s.materialUpload(ctx, access, in, mi, prep)
	})
}

// materialInputOf 校验三阶段、槽位、大小类型和摘要，不接受任意文件名。
func materialInputOf(in *api.ProfileMaterialUpload) (materialInput, error) {
	if in == nil || !entryRequest.MatchString(in.GetRequestId()) {
		return materialInput{}, roles.ErrInvalid
	}
	if in.GetPurpose() == "CARD" && in.GetBasis() == "" {
		return materialInput{}, roles.ErrInvalid
	}
	person, err := per.RecordID(in.GetPersonId())
	if err != nil || fmt.Sprint(person) != in.GetPersonId() {
		return materialInput{}, roles.ErrInvalid
	}
	purpose, category := in.GetPurpose(), in.GetCategory()
	if !materialSlot(purpose, category) || in.GetSequence() <= 0 || in.GetSequence() > 100 || in.GetEdition() <= 0 {
		return materialInput{}, roles.ErrInvalid
	}
	ext := strings.ToLower(in.GetExtension())
	if !materialExtension(category, ext) || in.GetSize() <= 0 || in.GetSize() > per.MaterialLimit || !materialDigestCode.MatchString(in.GetDigest()) {
		return materialInput{}, roles.ErrInvalid
	}
	phase := in.GetPhase()
	switch phase {
	case "BEGIN", "ATTACH":
		if len(in.GetContent()) != 0 || in.GetOrdinal() != 0 || in.GetPartDigest() != "" {
			return materialInput{}, roles.ErrInvalid
		}
	case "PART":
		if in.GetOrdinal() <= 0 || len(in.GetContent()) == 0 || !materialDigestCode.MatchString(in.GetPartDigest()) {
			return materialInput{}, roles.ErrInvalid
		}
	default:
		return materialInput{}, roles.ErrInvalid
	}
	return materialInput{person: person, purpose: purpose, category: category, requestID: in.GetRequestId(), phase: phase,
		basis: in.GetBasis(), extension: ext, digest: in.GetDigest(), partDigest: in.GetPartDigest(),
		sequence: in.GetSequence(), ordinal: in.GetOrdinal(), edition: in.GetEdition(), size: in.GetSize(), content: in.GetContent()}, nil
}

// materialSlot 槽位与业务用途一一对应，资料更正证明可用图片或 PDF。
func materialSlot(purpose, category string) bool {
	switch category {
	case "BANK_CARD":
		return purpose == "CARD"
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO":
		return purpose == "ID"
	case "PROOF":
		return purpose == "NAME" || purpose == "ID"
	}
	return false
}

// materialExtension 照片只收受控图片，证明另可收 PDF；正文在合件时实际解码验真。
func materialExtension(category, ext string) bool {
	switch ext {
	case "png", "jpg", "jpeg":
		return true
	case "pdf":
		return category == "PROOF"
	}
	return false
}

// materialIntentDigest 摘要只覆盖同一上传意图，分块阶段与内容不改变命令身份。
func materialIntentDigest(in *api.ProfileMaterialUpload) string {
	return profileDigest(in.GetPersonId(), in.GetPurpose(), in.GetCategory(), in.GetSequence(), in.GetEdition(),
		strings.ToLower(in.GetExtension()), in.GetSize(), in.GetDigest(), in.GetBasis())
}

// materialActor 命令与上传仓储共用经办绑定键。
func materialActor(o data.EntryOperator) string {
	return fmt.Sprintf("u:%d:m:%d:b:%d", o.Actor.UserID, o.Actor.MembershipID, o.Binding)
}

// materialRequest 同一请求号的动作、对象与摘要固定，阶段不参与摘要。
func materialRequest(o data.EntryOperator, person int64, in *api.ProfileMaterialUpload) flow.Request {
	return flow.Request{TenantID: o.Actor.TenantID, BookID: o.Actor.BookID, ActorKey: materialActor(o), ActionCode: materialAction,
		ObjectKey: fmt.Sprintf("profile:%d:%s", person, in.GetPurpose()), RequestKey: in.GetRequestId(), Digest: materialIntentDigest(in)}
}

// materialPrep 一次阶段处理的锁内依据与上传参数。
type materialPrep struct {
	operator  data.EntryOperator
	draft     data.MaterialDraft
	commandID int64
	plan      data.UploadPlan
	use       data.SecretUse
	replay    *api.ProfileMaterialUploadReply
	tenant    int64
	book      int64
}

// materialPrepare 先按当前授权和依据定位命令与来源单据，阶段之间不另写入口。
func (s *Platform) materialPrepare(ctx context.Context, access directory.SelfAccess, in *api.ProfileMaterialUpload, mi materialInput) (*materialPrep, error) {
	prep := &materialPrep{tenant: int64(access.User.TenantID), book: access.User.BookID}
	target := directory.ProfileTarget{Person: mi.person}
	write := mi.phase == "BEGIN"
	err := access.Profile(ctx, target, write, func(session *directory.ProfileSession) error {
		op := session.Operator()
		prep.operator = op
		sc := session.Context()
		if mi.phase == "BEGIN" {
			// 首传在本人锁内登记，防止并发首传为同一上传意图各建一笔命令。
			if err := session.Operator().Lock(sc, session.Tx(), 0, []int64{mi.person}); err != nil {
				return err
			}
		}
		company, org, basis, err := s.materialAuthorize(sc, session, mi.person, mi.purpose, mi.basis)
		if err != nil {
			return err
		}
		req := materialRequest(op, mi.person, in)
		tx := session.Tx()
		saved, err := tx.HcmCommand.Query().Where(c.TenantID(prep.tenant), c.BookID(prep.book), c.ActorKey(req.ActorKey),
			c.ActionCode(req.ActionCode), c.RequestKey(req.RequestKey), c.ObjectKey(req.ObjectKey)).Only(sc)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if err != nil {
			saved = nil
		}
		if saved != nil {
			if saved.RequestDigest != req.Digest {
				return roles.ErrConflict
			}
			draft, err := data.LoadProfileMaterialDraft(sc, tx, prep.tenant, prep.book, saved, mi.purpose)
			if err != nil {
				return err
			}
			prep.commandID, prep.draft = saved.ID, *draft
			if mi.phase == "ATTACH" {
				ref, err := data.ParseMaterialResultRef(saved.ResultRef)
				if err != nil {
					return err
				}
				if ref.Attached {
					prep.replay, err = s.materialAttachedReply(sc, tx, saved.ID, ref, *draft)
					return err
				}
			}
			return nil
		}
		if mi.phase != "BEGIN" {
			return roles.ErrConflict
		}
		person, err := session.Person(mi.person)
		if err != nil || person.TenantID != prep.tenant {
			return roles.ErrNotFound
		}
		now := session.Now()
		draft, err := data.EnsureProfileMaterialDraft(sc, session.Tx(), data.MaterialDraftQuery{Tenant: prep.tenant, Book: prep.book,
			Person: mi.person, OwnerMember: int64(op.Actor.MembershipID), OwnerBinding: op.Binding, OwnerEpoch: 1, Purpose: mi.purpose,
			Subject: person.PersonKey, Company: company, Org: org, Basis: basis, At: now})
		if err != nil {
			return err
		}
		// 草稿主体和公司必须与本次锁内授权一致。
		if draft.Docket.SubjectKey != person.PersonKey || draft.Docket.CompanyKey != company || draft.Docket.OrgID != org {
			return roles.ErrConflict
		}
		cmd, err := session.Record(req, fmt.Sprintf("case:%d:rev:%d", draft.CaseID, draft.RevisionID), "ACCEPTED")
		if err != nil {
			return err
		}
		prep.commandID, prep.draft = cmd.ID, *draft
		return nil
	})
	if err != nil {
		return nil, err
	}
	targetKey := fmt.Sprintf("profile/%s/%d/%d", mi.purpose, mi.person, prep.commandID)
	prep.plan = data.UploadPlan{Tenant: prep.tenant, Book: prep.book, Case: prep.draft.CaseID, Person: mi.person,
		Member: int64(prep.operator.Actor.MembershipID), Binding: prep.operator.Binding, Actor: materialActor(prep.operator),
		Command: prep.commandID, Target: targetKey, Category: mi.category, Sequence: mi.sequence, Edition: mi.edition,
		Extension: mi.extension, Size: mi.size, Digest: mi.digest}
	prep.use = data.SecretUse{Tenant: prep.tenant, Book: prep.book, Command: prep.commandID, Case: prep.draft.CaseID,
		Person: mi.person, Company: prep.draft.Docket.CompanyKey, Subject: prep.draft.Docket.SubjectKey,
		Scope: fmt.Sprintf("profile/%s/%s/%d/%d", mi.purpose, mi.category, mi.sequence, mi.edition)}
	return prep, nil
}

// materialAuthorize 锁内重算换卡或资料更正授权、范围和本次依据。
func (s *Platform) materialAuthorize(ctx context.Context, session *directory.ProfileSession, person int64, purpose, basis string) (string, int64, string, error) {
	target := directory.ProfileTarget{Person: person}
	if purpose == "CARD" {
		repo := &cardProduction{session: session, target: target, expected: basis}
		if _, err := repo.LockCard(ctx, session.Tx(), 0); err != nil {
			return "", 0, "", err
		}
		return repo.company, repo.org, repo.basis, nil
	}
	repo := &profileProduction{session: session, target: target, write: false, expected: basis}
	if _, err := repo.LockProfile(ctx, session.Tx(), Correction{Field: purpose}); err != nil {
		return "", 0, "", err
	}
	if len(repo.works) == 0 {
		return "", 0, "", roles.ErrForbidden
	}
	org, err := strconv.ParseInt(repo.works[0].Store, 10, 64)
	if err != nil || org <= 0 {
		return "", 0, "", roles.ErrInvalid
	}
	return repo.works[0].Use.Company, org, repo.basis, nil
}

// materialUpload 调既有上传仓储处理三阶段，守卫在仓储自身事务内复算授权。
func (s *Platform) materialUpload(ctx context.Context, access directory.SelfAccess, in *api.ProfileMaterialUpload, mi materialInput, prep *materialPrep) (*api.ProfileMaterialUploadReply, error) {
	store := s.Materials(prep.tenant)
	store.Session = prep.operator.Actor
	repo := data.UploadRepo{Store: store, Guard: s.materialGuard(access, in, mi)}
	u := viewer.NewSystemViewerContext(ctx)
	switch mi.phase {
	case "BEGIN":
		ticket, err := repo.Begin(u, prep.plan)
		if err != nil {
			return nil, err
		}
		return &api.ProfileMaterialUploadReply{UploadId: prep.commandID, CommandId: prep.commandID, Received: 0, State: ticket.State,
			CaseId: fmt.Sprint(prep.draft.CaseID), RevisionId: prep.draft.RevisionID}, nil
	case "PART":
		n, err := repo.Receive(u, data.UploadPart{Plan: prep.plan, Ordinal: mi.ordinal, Size: int64(len(mi.content)), Digest: mi.partDigest, Content: bytes.NewReader(mi.content)})
		if err != nil {
			return nil, err
		}
		return &api.ProfileMaterialUploadReply{UploadId: prep.commandID, CommandId: prep.commandID, Received: int32(n), State: "RECEIVED",
			CaseId: fmt.Sprint(prep.draft.CaseID), RevisionId: prep.draft.RevisionID}, nil
	default:
		asset, err := repo.Attach(u, prep.plan, data.Adoption{Use: prep.use, Bind: s.materialBind(prep, mi)})
		if err != nil {
			return nil, err
		}
		return &api.ProfileMaterialUploadReply{UploadId: prep.commandID, CommandId: prep.commandID, State: "ATTACHED",
			CaseId: fmt.Sprint(prep.draft.CaseID), RevisionId: prep.draft.RevisionID, AssetId: asset.ID, AssetEdition: asset.Edition,
			Category: asset.Category, Scope: prep.use.Scope, SecretId: asset.Ref.ID, SecretUid: asset.Ref.UID}, nil
	}
}

// materialGuard 在仓储锁内重核当前授权、命令和草稿，不能用首传结论代替。
func (s *Platform) materialGuard(access directory.SelfAccess, in *api.ProfileMaterialUpload, mi materialInput) func(context.Context, *ent.Tx, data.UploadPlan) error {
	return func(ctx context.Context, tx *ent.Tx, p data.UploadPlan) error {
		session, err := access.ProfileOnTx(ctx, tx, directory.ProfileTarget{Person: mi.person})
		if err != nil {
			return roles.ErrForbidden
		}
		op := session.Operator()
		if p.Actor != materialActor(op) || p.Member != int64(op.Actor.MembershipID) || p.Binding != op.Binding ||
			p.Target != fmt.Sprintf("profile/%s/%d/%d", mi.purpose, mi.person, p.Command) ||
			p.Case <= 0 || p.Person != mi.person || p.Category != mi.category || p.Sequence != mi.sequence ||
			p.Edition != mi.edition || p.Extension != mi.extension || p.Size != mi.size || p.Digest != mi.digest {
			return roles.ErrConflict
		}
		sc := session.Context()
		company, org, basis, err := s.materialAuthorize(sc, session, mi.person, mi.purpose, mi.basis)
		if err != nil {
			return err
		}
		if mi.basis != "" && basis != mi.basis {
			return roles.ErrConflict
		}
		cmd, err := tx.HcmCommand.Query().Where(c.ID(p.Command), c.TenantID(p.Tenant), c.ActorKey(p.Actor), c.ActionCode(materialAction),
			c.RequestKey(in.GetRequestId()), c.ObjectKey(fmt.Sprintf("profile:%d:%s", mi.person, mi.purpose)), c.Outcome("ACCEPTED")).Only(sc)
		if err != nil {
			return roles.ErrConflict
		}
		if cmd.BookID == nil || *cmd.BookID != p.Book || cmd.RequestDigest != materialIntentDigest(in) {
			return roles.ErrConflict
		}
		draft, err := data.LoadProfileMaterialDraft(sc, tx, p.Tenant, p.Book, cmd, mi.purpose)
		if err != nil || draft.CaseID != p.Case {
			return roles.ErrConflict
		}
		d := draft.Docket
		person, err := tx.HcmPerPerson.Get(sc, mi.person)
		if err != nil || person.TenantID != p.Tenant || person.PersonKey != d.SubjectKey {
			return roles.ErrConflict
		}
		if d.CompanyKey != company || d.OrgID != org || d.BasisDigest != basis || d.OwnerMember != p.Member || d.OwnerBindingID != p.Binding ||
			d.PersonID == nil || *d.PersonID != mi.person || d.RevisionID != draft.RevisionID {
			return roles.ErrConflict
		}
		return nil
	}
}

// materialBind 归单必须与守卫同一事务，写回失败整笔回滚。
func (s *Platform) materialBind(prep *materialPrep, mi materialInput) func(context.Context, *ent.Tx, data.UploadedAsset) error {
	return func(ctx context.Context, tx *ent.Tx, x data.UploadedAsset) error {
		cmd, err := tx.HcmCommand.Query().Where(c.ID(prep.commandID), c.TenantID(prep.tenant)).Only(ctx)
		if err != nil {
			return roles.ErrConflict
		}
		draft, err := data.LoadProfileMaterialDraft(ctx, tx, prep.tenant, prep.book, cmd, mi.purpose)
		if err != nil {
			return err
		}
		return data.BindProfileMaterial(ctx, tx, *draft, prep.plan, prep.use, x, time.Now().UTC())
	}
}

// materialAttachedReply 合件重试回读原命令的归单定位，不重复追加原件。
func (s *Platform) materialAttachedReply(ctx context.Context, tx *ent.Tx, cmdID int64, ref data.MaterialResultRef, draft data.MaterialDraft) (*api.ProfileMaterialUploadReply, error) {
	tenant := draft.Docket.TenantID
	row, err := tx.HcmPerAsset.Query().Where(a.ID(ref.AssetID), a.TenantID(tenant), a.Edition(ref.Edition)).Only(ctx)
	if err != nil {
		return nil, err
	}
	secret, err := tx.HcmPerSecret.Query().Where(sc.TenantID(tenant), sc.ID(row.SecretID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	ret, err := tx.HcmPerRetention.Query().Where(rt.TenantID(tenant), rt.SecretID(secret.ID)).Order(ent.Desc(rt.FieldID)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &api.ProfileMaterialUploadReply{UploadId: cmdID, CommandId: cmdID, State: "ATTACHED", CaseId: fmt.Sprint(draft.CaseID),
		RevisionId: draft.RevisionID, AssetId: row.ID, AssetEdition: row.Edition, Category: row.Category, Scope: ret.ScopeKey,
		SecretId: secret.ID, SecretUid: secret.UID}, nil
}
