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
	cmdp "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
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

// materialAuth 本次授权复核得到的来源公司和依据版本。
type materialAuth struct {
	employment int64 // 换卡原单的工作依据，按当前权限范围确定。
	company    string
	org        int64
	basis      string
}

// materialCall 一次上传请求的平台、会话、输入和阶段结果。
type materialCall struct {
	platform *Platform
	access   directory.SelfAccess
	in       *api.ProfileMaterialUpload
	mi       materialInput
	prep     materialPrep
}

// materialAttachResult 合件重试回执所需的命令、原件引用和来源单据。
type materialAttachResult struct {
	command int64
	ref     data.MaterialResultRef
	draft   data.MaterialDraft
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
		// 先定位来源单据和命令，再按阶段调受控上传仓储。
		call := &materialCall{platform: s, access: access, in: in, mi: mi}
		if err = call.prepare(ctx); err != nil {
			return nil, err
		}
		if call.prep.replay != nil {
			return call.prep.replay, nil
		}
		return call.upload(ctx)
	})
}

// materialInputOf 校验三阶段、槽位、大小类型和摘要，不接受任意文件名。
func materialInputOf(in *api.ProfileMaterialUpload) (materialInput, error) {
	mi, err := materialTargetInput(in)
	if err != nil {
		return materialInput{}, err
	}
	// 文件扩展名、大小和摘要只按受控槽位受理。
	if !materialFileValid(in, mi.category) {
		return materialInput{}, roles.ErrInvalid
	}
	phase, err := materialPhaseValid(in)
	if err != nil {
		return materialInput{}, err
	}
	mi.extension, mi.digest, mi.phase = strings.ToLower(in.GetExtension()), in.GetDigest(), phase
	mi.partDigest, mi.ordinal, mi.content = in.GetPartDigest(), in.GetOrdinal(), in.GetContent()
	return mi, nil
}

// materialTargetInput 人员、用途、槽位与版号必须完整匹配。
func materialTargetInput(in *api.ProfileMaterialUpload) (materialInput, error) {
	if in == nil || !entryRequest.MatchString(in.GetRequestId()) || in.GetPurpose() == "CARD" && in.GetBasis() == "" {
		return materialInput{}, roles.ErrInvalid
	}
	person, err := per.RecordID(in.GetPersonId())
	if err != nil || fmt.Sprint(person) != in.GetPersonId() {
		return materialInput{}, roles.ErrInvalid
	}
	// 槽位与用途一一对应，序号和版号只能为正数。
	if !materialSlot(in.GetPurpose(), in.GetCategory()) || in.GetSequence() <= 0 || in.GetSequence() > 100 || in.GetEdition() <= 0 {
		return materialInput{}, roles.ErrInvalid
	}
	return materialInput{person: person, purpose: in.GetPurpose(), category: in.GetCategory(), requestID: in.GetRequestId(),
		basis: in.GetBasis(), sequence: in.GetSequence(), edition: in.GetEdition(), size: in.GetSize()}, nil
}

// materialFileValid 照片只收受控图片，证明另可收 PDF，摘要须为完整 SHA-256。
func materialFileValid(in *api.ProfileMaterialUpload, category string) bool {
	ext := strings.ToLower(in.GetExtension())
	return materialExtension(category, ext) && in.GetSize() > 0 && in.GetSize() <= per.MaterialLimit &&
		materialDigestCode.MatchString(in.GetDigest())
}

// materialPhaseValid 分块阶段严格区分声明、单块和合件。
func materialPhaseValid(in *api.ProfileMaterialUpload) (string, error) {
	phase := in.GetPhase()
	switch phase {
	case "BEGIN", "ATTACH":
		if len(in.GetContent()) != 0 || in.GetOrdinal() != 0 || in.GetPartDigest() != "" {
			return "", roles.ErrInvalid
		}
	case "PART":
		if in.GetOrdinal() <= 0 || len(in.GetContent()) == 0 || !materialDigestCode.MatchString(in.GetPartDigest()) {
			return "", roles.ErrInvalid
		}
	default:
		return "", roles.ErrInvalid
	}
	return phase, nil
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

// prepare 先按当前授权和依据定位命令与来源单据，阶段之间不另写入口。
func (c *materialCall) prepare(ctx context.Context) error {
	c.prep.tenant, c.prep.book = int64(c.access.User.TenantID), c.access.User.BookID
	// 首传写事务登记草稿和命令，续传只读定位原命令。
	err := c.access.Profile(ctx, directory.ProfileTarget{Person: c.mi.person}, c.mi.phase == "BEGIN", c.prepSession)
	if err != nil {
		return err
	}
	return c.applyPlan()
}

// prepSession 在资料事务内锁定首传、重算授权并接续原命令。
func (c *materialCall) prepSession(session *directory.ProfileSession) error {
	sc := session.Context()
	c.prep.operator = session.Operator()
	// 首传在本人锁内防止并发为同一上传意图各建一笔命令。
	if c.mi.phase == "BEGIN" {
		if err := c.prep.operator.Lock(sc, session.Tx(), 0, []int64{c.mi.person}); err != nil {
			return err
		}
	}
	auth, err := materialAuthorize(sc, session, materialAuthQuery{Person: c.mi.person, Purpose: c.mi.purpose, Basis: c.mi.basis})
	if err != nil {
		return err
	}
	return c.prepCommand(sc, session, auth)
}

// materialAuthQuery 授权复核所需的已核人员与用途。
type materialAuthQuery struct {
	Person  int64
	Purpose string
	Basis   string
}

// materialAuthorize 锁内重算换卡或资料更正授权、范围和本次依据。
func materialAuthorize(ctx context.Context, session *directory.ProfileSession, q materialAuthQuery) (materialAuth, error) {
	target := directory.ProfileTarget{Person: q.Person}
	if q.Purpose == "CARD" {
		repo := &cardProduction{session: session, target: target, expected: q.Basis}
		if _, err := repo.LockCard(ctx, session.Tx(), 0); err != nil {
			return materialAuth{}, err
		}
		return materialAuth{employment: repo.employment, company: repo.company, org: repo.org, basis: repo.basis}, nil
	}
	// 资料更正复用正式提交时的范围与字段授权。
	repo := &profileProduction{session: session, target: target, write: false, expected: q.Basis}
	if _, err := repo.LockProfile(ctx, session.Tx(), Correction{Field: q.Purpose}); err != nil {
		return materialAuth{}, err
	}
	if len(repo.works) == 0 {
		return materialAuth{}, roles.ErrForbidden
	}
	// 来源原单需要真实主店号，解析失败不建单。
	org, err := strconv.ParseInt(repo.works[0].Store, 10, 64)
	if err != nil || org <= 0 {
		return materialAuth{}, roles.ErrInvalid
	}
	return materialAuth{company: repo.works[0].Use.Company, org: org, basis: repo.basis}, nil
}

// prepCommand 优先接续同请求已登记命令，只有首传才新建草稿。
func (c *materialCall) prepCommand(ctx context.Context, session *directory.ProfileSession, auth materialAuth) error {
	req := materialRequest(session.Operator(), c.mi.person, c.in)
	saved, err := c.findCommand(ctx, session.Tx(), req)
	if err != nil {
		return err
	}
	if saved != nil {
		return c.reuseSaved(ctx, session, saved, req)
	}
	if c.mi.phase != "BEGIN" {
		return roles.ErrConflict
	}
	return c.createDraft(session, req, auth)
}

// findCommand 按经办、动作、对象和请求号查原上传命令。
func (c *materialCall) findCommand(ctx context.Context, tx *ent.Tx, req flow.Request) (*ent.HcmCommand, error) {
	row, err := tx.HcmCommand.Query().Where(cmdp.TenantID(c.prep.tenant), cmdp.BookID(c.prep.book), cmdp.ActorKey(req.ActorKey),
		cmdp.ActionCode(req.ActionCode), cmdp.RequestKey(req.RequestKey), cmdp.ObjectKey(req.ObjectKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// reuseSaved 同一请求号只接受同一摘要，并回读已归单回执。
func (c *materialCall) reuseSaved(ctx context.Context, session *directory.ProfileSession, saved *ent.HcmCommand, req flow.Request) error {
	if saved.RequestDigest != req.Digest {
		return roles.ErrConflict
	}
	draft, err := data.LoadProfileMaterialDraft(session.Context(), session.Tx(), data.MaterialDraftLoad{Tenant: c.prep.tenant,
		Book: c.prep.book, Command: saved, Purpose: c.mi.purpose})
	if err != nil {
		return err
	}
	c.prep.commandID, c.prep.draft = saved.ID, *draft
	// 合件重试直接回读原回执，不重复归单。
	return c.replayAttach(ctx, session, saved, *draft)
}

// replayAttach 合件重试回读原命令的归单定位，不重复追加原件。
func (c *materialCall) replayAttach(ctx context.Context, session *directory.ProfileSession, saved *ent.HcmCommand, draft data.MaterialDraft) error {
	if c.mi.phase != "ATTACH" {
		return nil
	}
	ref, err := data.ParseMaterialResultRef(saved.ResultRef)
	if err != nil {
		return err
	}
	if !ref.Attached {
		return nil
	}
	// 回执只返回已落库的定位和用途，不返回文件正文。
	c.prep.replay, err = c.attachedReply(ctx, session, materialAttachResult{command: saved.ID, ref: ref, draft: draft})
	return err
}

// createDraft 首传建立来源单据与上传命令，后续阶段只接续。
func (c *materialCall) createDraft(session *directory.ProfileSession, req flow.Request, auth materialAuth) error {
	person, err := session.Person(c.mi.person)
	if err != nil || person.TenantID != c.prep.tenant {
		return roles.ErrNotFound
	}
	draft, err := data.EnsureProfileMaterialDraft(session.Context(), session.Tx(), data.MaterialDraftQuery{Tenant: c.prep.tenant,
		Book: c.prep.book, Person: c.mi.person, OwnerMember: int64(c.prep.operator.Actor.MembershipID), OwnerBinding: c.prep.operator.Binding,
		Employment: auth.employment, OwnerEpoch: 1, Purpose: c.mi.purpose, Sequence: c.mi.sequence, Edition: c.mi.edition, Subject: person.PersonKey, Company: auth.company, Org: auth.org, Basis: auth.basis,
		At: session.Now()})
	if err != nil {
		return err
	}
	// 草稿主体和公司必须与本次锁内授权一致。
	if draft.Docket.SubjectKey != person.PersonKey || draft.Docket.CompanyKey != auth.company || draft.Docket.OrgID != auth.org {
		return roles.ErrConflict
	}
	cmd, err := session.Record(req, fmt.Sprintf("case:%d:rev:%d", draft.CaseID, draft.RevisionID), "ACCEPTED")
	if err != nil {
		return err
	}
	c.prep.commandID, c.prep.draft = cmd.ID, *draft
	return nil
}

// applyPlan 按已核草稿和命令构造上传计划与独立密文用途。
func (c *materialCall) applyPlan() error {
	target := fmt.Sprintf("profile/%s/%d/%d", c.mi.purpose, c.mi.person, c.prep.commandID)
	// 上传目标只用稳定业务定位，不带原文或临时文件名。
	c.prep.plan = data.UploadPlan{Tenant: c.prep.tenant, Book: c.prep.book, Case: c.prep.draft.CaseID, Person: c.mi.person,
		Member: int64(c.prep.operator.Actor.MembershipID), Binding: c.prep.operator.Binding, Actor: materialActor(c.prep.operator),
		Command: c.prep.commandID, Target: target, Category: c.mi.category, Sequence: c.mi.sequence, Edition: c.mi.edition,
		Extension: c.mi.extension, Size: c.mi.size, Digest: c.mi.digest}
	// 归单密文用途绑定来源原单、本人和本次槽位版号。
	c.prep.use = data.SecretUse{Tenant: c.prep.tenant, Book: c.prep.book, Command: c.prep.commandID, Case: c.prep.draft.CaseID,
		Person: c.mi.person, Company: c.prep.draft.Docket.CompanyKey, Subject: c.prep.draft.Docket.SubjectKey,
		Scope: fmt.Sprintf("profile/%s/%s/%d/%d", c.mi.purpose, c.mi.category, c.mi.sequence, c.mi.edition)}
	return nil
}

// upload 调既有上传仓储处理三阶段，守卫在仓储自身事务内复算授权。
func (c *materialCall) upload(ctx context.Context) (*api.ProfileMaterialUploadReply, error) {
	store := c.platform.Materials(c.prep.tenant)
	store.Session = c.prep.operator.Actor
	repo := data.UploadRepo{Store: store, Guard: c.guard}
	u := viewer.NewSystemViewerContext(ctx)
	// 三个受控阶段共用同一计划、命令和守卫。
	switch c.mi.phase {
	case "BEGIN":
		return c.uploadBegin(u, repo)
	case "PART":
		return c.uploadPart(u, repo)
	default:
		return c.uploadAttach(u, repo)
	}
}

// uploadBegin 首传只返回进度与来源单据定位。
func (c *materialCall) uploadBegin(ctx context.Context, repo data.UploadRepo) (*api.ProfileMaterialUploadReply, error) {
	ticket, err := repo.Begin(ctx, c.prep.plan)
	if err != nil {
		return nil, err
	}
	return c.phaseReply(ticket.State, 0), nil
}

// uploadPart 单块只回已接收块数，不返回临时地址。
func (c *materialCall) uploadPart(ctx context.Context, repo data.UploadRepo) (*api.ProfileMaterialUploadReply, error) {
	n, err := repo.Receive(ctx, data.UploadPart{Plan: c.prep.plan, Ordinal: c.mi.ordinal, Size: int64(len(c.mi.content)),
		Digest: c.mi.partDigest, Content: bytes.NewReader(c.mi.content)})
	if err != nil {
		return nil, err
	}
	return c.phaseReply("RECEIVED", n), nil
}

// uploadAttach 合件写回草稿后只返回原件、密文定位和渠道用途。
func (c *materialCall) uploadAttach(ctx context.Context, repo data.UploadRepo) (*api.ProfileMaterialUploadReply, error) {
	asset, err := repo.Attach(ctx, c.prep.plan, data.Adoption{Use: c.prep.use, Bind: c.bindAsset})
	if err != nil {
		return nil, err
	}
	return &api.ProfileMaterialUploadReply{UploadId: c.prep.commandID, CommandId: c.prep.commandID, State: "ATTACHED",
		CaseId: fmt.Sprint(c.prep.draft.CaseID), RevisionId: c.prep.draft.RevisionID, AssetId: asset.ID, AssetEdition: asset.Edition,
		Category: asset.Category, Scope: c.prep.use.Scope, SecretId: asset.Ref.ID, SecretUid: asset.Ref.UID}, nil
}

// phaseReply 首传和分块回执只带固定进度与来源单据号。
func (c *materialCall) phaseReply(state string, received int) *api.ProfileMaterialUploadReply {
	return &api.ProfileMaterialUploadReply{UploadId: c.prep.commandID, CommandId: c.prep.commandID, Received: int32(received),
		State: state, CaseId: fmt.Sprint(c.prep.draft.CaseID), RevisionId: c.prep.draft.RevisionID}
}

// guard 在仓储锁内重核当前授权、命令和草稿，不能用首传结论代替。
func (c *materialCall) guard(ctx context.Context, tx *ent.Tx, p data.UploadPlan) error {
	session, err := c.access.ProfileOnTx(ctx, tx, directory.ProfileTarget{Person: c.mi.person})
	if err != nil {
		return roles.ErrForbidden
	}
	op := session.Operator()
	// 上传计划必须仍是本次登录人、原单、槽位和文件指纹。
	if !c.planMatches(op, p) {
		return roles.ErrConflict
	}
	auth, err := materialAuthorize(session.Context(), session, materialAuthQuery{Person: c.mi.person, Purpose: c.mi.purpose, Basis: c.mi.basis})
	if err != nil {
		return err
	}
	// 旧依据或新授权变化立即拒绝归单。
	if c.mi.basis != "" && auth.basis != c.mi.basis {
		return roles.ErrConflict
	}
	return c.guardDraft(session, tx, p, auth)
}

// planMatches 核对计划确由本次请求推导，不能借旧命令上传其他槽位。
func (c *materialCall) planMatches(o data.EntryOperator, p data.UploadPlan) bool {
	return p.Actor == materialActor(o) && p.Member == int64(o.Actor.MembershipID) && p.Binding == o.Binding &&
		p.Target == fmt.Sprintf("profile/%s/%d/%d", c.mi.purpose, c.mi.person, p.Command) &&
		p.Case > 0 && p.Person == c.mi.person && p.Category == c.mi.category && p.Sequence == c.mi.sequence &&
		p.Edition == c.mi.edition && p.Extension == c.mi.extension && p.Size == c.mi.size && p.Digest == c.mi.digest
}

// guardDraft 锁内复核命令、来源单据、本人和经办没有变化。
func (c *materialCall) guardDraft(session *directory.ProfileSession, tx *ent.Tx, p data.UploadPlan, auth materialAuth) error {
	cmd, err := c.loadCommand(session.Context(), tx, p)
	if err != nil {
		return err
	}
	draft, err := data.LoadProfileMaterialDraft(session.Context(), tx, data.MaterialDraftLoad{Tenant: p.Tenant, Book: p.Book,
		Command: cmd, Purpose: c.mi.purpose})
	if err != nil || draft.CaseID != p.Case {
		return roles.ErrConflict
	}
	// 草稿主体、公司、依据和经办都必须与当前复核结果一致。
	return c.draftMatches(session.Context(), tx, materialDraftCheck{plan: p, draft: *draft, auth: auth})
}

// loadCommand 锁内重读原上传命令并核固定请求与摘要。
func (c *materialCall) loadCommand(ctx context.Context, tx *ent.Tx, p data.UploadPlan) (*ent.HcmCommand, error) {
	cmd, err := tx.HcmCommand.Query().Where(cmdp.ID(p.Command), cmdp.TenantID(p.Tenant), cmdp.ActorKey(p.Actor), cmdp.ActionCode(materialAction),
		cmdp.RequestKey(c.in.GetRequestId()), cmdp.ObjectKey(fmt.Sprintf("profile:%d:%s", c.mi.person, c.mi.purpose)),
		cmdp.Outcome("ACCEPTED")).Only(ctx)
	if err != nil || cmd.BookID == nil || *cmd.BookID != p.Book || cmd.RequestDigest != materialIntentDigest(c.in) {
		return nil, roles.ErrConflict
	}
	return cmd, nil
}

// materialDraftCheck 守卫复核来源草稿所需的已锁字段。
type materialDraftCheck struct {
	plan  data.UploadPlan
	draft data.MaterialDraft
	auth  materialAuth
}

// draftMatches 确认来源草稿和本人仍对应当前上传计划。
func (c *materialCall) draftMatches(ctx context.Context, tx *ent.Tx, q materialDraftCheck) error {
	d, p := q.draft.Docket, q.plan
	person, err := tx.HcmPerPerson.Get(ctx, c.mi.person)
	if err != nil || person.TenantID != p.Tenant || person.PersonKey != d.SubjectKey {
		return roles.ErrConflict
	}
	// 锁内重算的换卡工作不得与归单时的工作分离。
	if c.mi.purpose == "CARD" && (d.EmploymentID == nil || *d.EmploymentID != q.auth.employment) {
		return roles.ErrConflict
	}
	// 公司、门店、依据、经办和草稿修订缺一不可。
	if d.CompanyKey != q.auth.company || d.OrgID != q.auth.org || d.BasisDigest != q.auth.basis || d.OwnerMember != p.Member ||
		d.OwnerBindingID != p.Binding || d.PersonID == nil || *d.PersonID != c.mi.person || d.RevisionID != q.draft.RevisionID {
		return roles.ErrConflict
	}
	return nil
}

// bindAsset 归单与守卫同一事务，写回失败整笔回滚。
func (c *materialCall) bindAsset(ctx context.Context, tx *ent.Tx, x data.UploadedAsset) error {
	cmd, err := tx.HcmCommand.Query().Where(cmdp.ID(c.prep.commandID), cmdp.TenantID(c.prep.tenant)).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	draft, err := data.LoadProfileMaterialDraft(ctx, tx, data.MaterialDraftLoad{Tenant: c.prep.tenant, Book: c.prep.book,
		Command: cmd, Purpose: c.mi.purpose})
	if err != nil {
		return err
	}
	return data.BindProfileMaterial(ctx, tx, data.MaterialBind{Draft: *draft, Plan: c.prep.plan, Use: c.prep.use, Asset: x, At: time.Now().UTC()})
}

// attachedReply 合件重试回读原命令的归单定位，不重复追加原件。
func (c *materialCall) attachedReply(ctx context.Context, session *directory.ProfileSession, q materialAttachResult) (*api.ProfileMaterialUploadReply, error) {
	tenant := q.draft.Docket.TenantID
	// 按命令登记的原件号和版次重读正式原件。
	row, err := session.Tx().HcmPerAsset.Query().Where(a.ID(q.ref.AssetID), a.TenantID(tenant), a.Edition(q.ref.Edition)).Only(ctx)
	if err != nil {
		return nil, err
	}
	// 密文和用途必须仍与原件同属本次归单。
	secret, err := session.Tx().HcmPerSecret.Query().Where(sc.TenantID(tenant), sc.ID(row.SecretID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	ret, err := session.Tx().HcmPerRetention.Query().Where(rt.TenantID(tenant), rt.SecretID(secret.ID)).Order(ent.Desc(rt.FieldID)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &api.ProfileMaterialUploadReply{UploadId: q.command, CommandId: q.command, State: "ATTACHED", CaseId: fmt.Sprint(q.draft.CaseID),
		RevisionId: q.draft.RevisionID, AssetId: row.ID, AssetEdition: row.Edition, Category: row.Category, Scope: ret.ScopeKey,
		SecretId: secret.ID, SecretUid: secret.UID}, nil
}
