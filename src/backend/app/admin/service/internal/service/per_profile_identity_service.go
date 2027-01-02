// 姓名和证件的正式入口，密封、授权、送审在同一事务完成。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ChangeProfileIdentity 提交姓名或证件更正，批准前不改现值。
func (s *Platform) ChangeProfileIdentity(ctx context.Context, in *api.ProfileIdentityRequest) (*api.ProfileIdentityReply, error) {
	return s.changeIdentity(ctx, in)
}

// identityCall 保存一次资料更正入口的已核目标、会话与回执。
type identityCall struct {
	access directory.SelfAccess        // 当前登录与选账身份
	in     *api.ProfileIdentityRequest // 正式请求
	person int64                       // 已核人员根
	field  string                      // NAME 或 ID
	reply  *api.ProfileIdentityReply   // 提交回执
}

// changeIdentity 执行正式入口，外层只负责记录失败原因。
func (s *Platform) changeIdentity(ctx context.Context, in *api.ProfileIdentityRequest) (*api.ProfileIdentityReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileIdentityReply, error) {
		person, field, err := identityTarget(in)
		if err != nil || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		c := &identityCall{access: access, in: in, person: person, field: field}
		if err = s.applyIdentity(ctx, c); err != nil {
			return nil, err
		}
		return c.reply, nil
	})
}

// identityTarget 只接受姓名或证件更正的必要输入。
func identityTarget(in *api.ProfileIdentityRequest) (int64, string, error) {
	person, field, err := profileTarget(in.GetPersonId(), in.GetField())
	if err != nil || (field != "NAME" && field != "ID") || !identityInputValid(in) {
		return 0, "", roles.ErrInvalid
	}
	return person, field, nil
}

// applyIdentity 在真实资料事务内登记命令并建立独立审批。
func (s *Platform) applyIdentity(ctx context.Context, c *identityCall) error {
	return c.access.Profile(ctx, directory.ProfileTarget{Person: c.person}, true, func(session *directory.ProfileSession) error {
		return s.identitySession(ctx, session, c)
	})
}

// identitySession 在锁内完成幂等回查、受理、提交和回执保存。
func (s *Platform) identitySession(_ context.Context, session *directory.ProfileSession, c *identityCall) error {
	repo := newIdentityRepo(s, session, c)
	session.SetMaterials(s.store(session, repo))
	req := identityRequest(session, c.in)
	saved, err := session.Prior(req)
	if err != nil || saved != nil {
		return identityReplay(saved, &c.reply, err)
	}
	repo.command, err = session.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	// 范围、证明和送审同事务，任何失败整体回滚。
	out, err := s.submitIdentity(session, repo, c.in, c.field)
	if err != nil {
		return err
	}
	c.reply = out
	return session.FinishCommand(repo.command, out)
}

// newIdentityRepo 将当前登录和企业资料仓储绑定到本次锁内事务。
func newIdentityRepo(s *Platform, session *directory.ProfileSession, c *identityCall) *profileProduction {
	return &profileProduction{session: session, target: directory.ProfileTarget{Person: c.person}, write: true,
		expected: c.in.GetBasis(), storeRepo: s.Materials(int64(c.access.User.TenantID))}
}

// submitIdentity 先核范围与证明，再密封新值和原因并建立独立审批。
func (s *Platform) submitIdentity(session *directory.ProfileSession, repo *profileProduction, in *api.ProfileIdentityRequest, field string) (*api.ProfileIdentityReply, error) {
	correction, err := identityCorrection(in, field)
	if err != nil {
		return nil, err
	}
	scope, err := repo.LockProfile(session.Context(), session.Tx(), correction)
	if err != nil {
		return nil, err
	}
	proof, err := s.sealProof(session, repo, in, field)
	if err != nil {
		return nil, err
	}
	// 锁内证据和证明引用随后共同进入审批载荷。
	checks, err := s.identityEvidence(session, identityEvidenceInput{in: in, c: correction, field: field, day: session.BusinessDay(), proof: proof, repo: repo})
	if err != nil {
		return nil, err
	}
	scope.Checks = checks
	return s.identitySealed(session, &identitySealInput{in: in, c: correction, scope: scope, proof: proof, field: field, repo: repo})
}

// identityInputValid 拒绝缺失证明、超限正文和不支持的证明扩展名。
func identityInputValid(in *api.ProfileIdentityRequest) bool {
	if in.GetNameDocument() != nil && in.GetField() != "NAME" {
		return false
	}
	if in.GetRequestId() == "" || in.GetBasis() == "" || in.GetReason() == "" || len(in.GetProof()) > per.MaterialLimit {
		return false
	}
	// 归单原件与直接传件不能混用，版次不得省略。
	if in.GetProofId() != 0 || in.GetProofEdition() != 0 {
		return in.GetProofId() > 0 && in.GetProofEdition() > 0 && len(in.GetProof()) == 0 && in.GetExtension() == ""
	}
	if len(in.GetProof()) == 0 {
		return false
	}
	switch strings.ToLower(in.GetExtension()) {
	case "png", "jpg", "jpeg", "pdf":
		return true
	}
	return false
}

// identityCorrection 预校验并规范化本次业务值，证件仅规范居民身份证尾位。
func identityCorrection(in *api.ProfileIdentityRequest, field string) (Correction, error) {
	c := Correction{Field: field, Kind: in.GetKind(), Value: in.GetValue(), Reason: in.GetReason()}
	// 姓名按文本长度核验，证件按类型规则规范化尾位。
	if field == "NAME" {
		name, ok := per.ProfileText(c.Value, 120)
		if !ok || c.Kind != "" {
			return Correction{}, roles.ErrInvalid
		}
		c.Value = name
		return c, nil
	}
	number, err := per.BusinessKey(c.Value)
	if err != nil || c.Kind == "" {
		return Correction{}, roles.ErrInvalid
	}
	c.Value = per.DocumentNumber(c.Kind, number)
	return c, nil
}

// identityEvidenceInput 保存本次锁内证据所需请求和已密封证明。
type identityEvidenceInput struct {
	in    *api.ProfileIdentityRequest // 正式请求
	c     Correction                  // 已规范化业务值
	field string                      // NAME 或 ID
	day   string                      // 账套当地业务日
	proof data.SecretRef              // 独立证明
	repo  *profileProduction          // 本次命令与工作
}

// identityEvidence 由锁内真实资料生成证明、查重、期限和持卡人结论。
func (s *Platform) identityEvidence(session *directory.ProfileSession, x identityEvidenceInput) (IdentityChecks, error) {
	if x.field == "NAME" {
		return s.nameEvidence(session, x)
	}
	return s.documentEvidence(session, x)
}

// nameEvidence 改名重核本人持卡和证件现状，并记录同名是否另有他人由独立审批确认。
func (s *Platform) nameEvidence(session *directory.ProfileSession, x identityEvidenceInput) (IdentityChecks, error) {
	card, err := session.ActiveProfile(x.repo.target.Person, "CARD")
	if err != nil || !card {
		return IdentityChecks{}, evidenceError(err)
	}
	doc, err := session.ActiveProfile(x.repo.target.Person, "ID")
	if err != nil || !doc {
		return IdentityChecks{}, evidenceError(err)
	}
	// 只为实际证件核验通过的本人签发标志。同名候选由送审事务另行派发。
	if err = session.VerifyNameDocument(x.repo.target.Person); err != nil {
		return IdentityChecks{}, err
	}
	return IdentityChecks{ProofRef: x.proof.ID, MatchClear: true, DocumentName: doc, Holder: card, EffectiveDay: x.day}, nil
}

// documentEvidence 改证件重查号码规则、有效期和过期另行核实说明。
func (s *Platform) documentEvidence(session *directory.ProfileSession, x identityEvidenceInput) (IdentityChecks, error) {
	if err := x.requireDocument(session); err != nil {
		return IdentityChecks{}, err
	}
	until, err := time.Parse(time.DateOnly, x.in.GetExpiry())
	today, dayErr := time.Parse(time.DateOnly, x.day)
	if err != nil || dayErr != nil {
		return IdentityChecks{}, roles.ErrInvalid
	}
	// 先记录证件有效期，过期时另存核实说明引用。
	checks := IdentityChecks{ProofRef: x.proof.ID, Verified: true, EffectiveDay: x.day, ValidThrough: until.Format(time.DateOnly)}
	if until.Before(today) {
		expiry, err := s.sealExpiryNote(session, x.repo, x.in.GetExpiryNote(), x.c.Field)
		if err != nil {
			return IdentityChecks{}, err
		}
		checks.ExpiryProof = expiry.ID
	}
	return checks, nil
}

// requireDocument 无有效证件时须用当前送审草稿补件。
func (x identityEvidenceInput) requireDocument(session *directory.ProfileSession) error {
	active, err := session.ActiveProfile(x.repo.target.Person, "ID")
	if err != nil {
		return err
	}
	if !active && !x.repo.proofDraft.CompleteDocument(x.c.Kind) {
		return roles.ErrConflict
	}
	// 在用证件的正常更正仍按原手续办理。
	svc := ProfileService{Rules: profileRules{}}
	if !svc.validDocument(x.c.Kind, x.c.Value) {
		return roles.ErrInvalid
	}
	// 页面只有后四位，新号码和在用证件相同由这里拦下。
	return x.repo.storeRepo.RequireNewNumber(session.Context(), session.Tx(),
		data.NewNumber{Tenant: int64(session.Operator().Actor.TenantID), Secret: x.repo.secret, Kind: x.c.Kind, Number: x.c.Value})
}

// evidenceError 缺资料证据按冲突处理，数据库错误原样交给外层分类。
func evidenceError(err error) error {
	if err != nil {
		return err
	}
	return roles.ErrConflict
}

// identitySealInput 保存密封前已核范围和受控引用。
type identitySealInput struct {
	in    *api.ProfileIdentityRequest // 正式请求
	c     Correction                  // 已规范化业务值
	scope ProfileContext              // 锁内范围
	proof data.SecretRef              // 独立证明
	field string                      // NAME 或 ID
	repo  *profileProduction          // 本次命令与工作
}

// identitySealed 在授权通过后密封新值并送审，资料更正只建立独立审批。
func (s *Platform) identitySealed(session *directory.ProfileSession, x *identitySealInput) (*api.ProfileIdentityReply, error) {
	materials := ProfileMaterials{Store: s.store(session, x.repo), Use: identityUse(session, x.repo, x.field)}
	refs, err := s.identityRefs(session, x, materials)
	if err != nil {
		return nil, err
	}
	out, err := session.SubmitIdentity(x.repo.command, identityParts{In: x.in, Field: x.field, Scope: x.scope, Refs: refs, Proof: x.proof}.submit(session, x.repo))
	if err != nil {
		return nil, err
	}
	return toIdentityReply(out), nil
}

// identityRefs 按字段顺序密封新值并完成授权复核。
func (s *Platform) identityRefs(session *directory.ProfileSession, x *identitySealInput, materials ProfileMaterials) (ProfileRefs, error) {
	if x.field == "ID" {
		return s.documentRefs(session, x, materials)
	}
	return s.nameRefs(session, x, materials)
}

// documentRefs 证件先密封完成查重，再核权，查重结论只来自锁内归属核对。
func (s *Platform) documentRefs(session *directory.ProfileSession, x *identitySealInput, materials ProfileMaterials) (ProfileRefs, error) {
	refs, err := materials.SealChange(session.Context(), session.Tx(), x.c)
	if err != nil {
		return ProfileRefs{}, err
	}
	x.scope.Checks.MatchClear = true
	svc := ProfileService{Repo: x.repo, Rules: profileRules{}}
	if _, err = svc.authorized(x.c, x.scope); err != nil {
		return ProfileRefs{}, err
	}
	return refs, nil
}

// nameRefs 姓名先由规则核权并规范化，再密封新值和原因。
func (s *Platform) nameRefs(session *directory.ProfileSession, x *identitySealInput, materials ProfileMaterials) (ProfileRefs, error) {
	svc := ProfileService{Repo: x.repo, Rules: profileRules{}}
	write, err := svc.authorized(x.c, x.scope)
	if err != nil {
		return ProfileRefs{}, err
	}
	x.c.Value = write.Value
	return materials.SealChange(session.Context(), session.Tx(), x.c)
}

// sealExpiryNote 过期证件另存的核实说明只留受控引用。
func (s *Platform) sealExpiryNote(session *directory.ProfileSession, repo *profileProduction, raw, field string) (data.SecretRef, error) {
	note, ok := per.ProfileText(raw, 500)
	if !ok {
		return data.SecretRef{}, roles.ErrInvalid
	}
	use := identityUse(session, repo, field)
	use.Scope += "/expiry"
	store := s.store(session, repo)
	if err := store.EntryMaterials(use.Tenant, "PROFILE"); err != nil {
		return data.SecretRef{}, err
	}
	return store.Write(session.Context(), session.Tx(), data.SecretWrite{Use: use, Item: "PROFILE", Plain: []byte(note)})
}

// sealProof 证明只以受控引用进入审批，不写明文摘要。
func (s *Platform) sealProof(session *directory.ProfileSession, repo *profileProduction, in *api.ProfileIdentityRequest, field string) (data.SecretRef, error) {
	// 已归单证明沿用原件密文，不解密复制或重建来源。
	if in.GetProofId() > 0 {
		return repo.attachedProof(in)
	}
	use := identityUse(session, repo, field)
	use.Scope += "/proof"
	store := s.store(session, repo)
	// 证明与资料原件共用同一密钥类别，禁止使用未启用的临时用途。
	if err := store.EntryMaterials(use.Tenant, "PROFILE"); err != nil {
		return data.SecretRef{}, err
	}
	raw := append([]byte(nil), in.GetProof()...)
	defer clear(raw)
	return store.Write(session.Context(), session.Tx(), data.SecretWrite{Use: use, Item: "PROFILE", Plain: raw})
}

// identityUse 以实际工作公司和人员主体建立独立用途。
func identityUse(session *directory.ProfileSession, repo *profileProduction, field string) data.SecretUse {
	operator := session.Operator()
	return data.SecretUse{Tenant: int64(operator.Actor.TenantID), Book: operator.Actor.BookID, Command: repo.command.ID,
		Person: repo.target.Person, Company: repo.works[0].Use.Company, Subject: repo.subject, Scope: "profile/change/" + strings.ToLower(field)}
}

// identityParts 汇总送审所需的受控引用和锁内结论。
type identityParts struct {
	In    *api.ProfileIdentityRequest // 正式请求
	Field string                      // NAME 或 ID
	Scope ProfileContext              // 锁内范围
	Refs  ProfileRefs                 // 新值和原因
	Proof data.SecretRef              // 独立证明
}

// submit 只把受控引用和锁内结论交给原单。
func (p identityParts) submit(session *directory.ProfileSession, repo *profileProduction) directory.ProfileIdentitySubmit {
	c := p.Scope.Checks
	return directory.ProfileIdentitySubmit{Draft: repo.proofDraft, NameDocument: p.In.GetNameDocument(), Person: repo.target.Person, Field: p.Field, Kind: p.In.GetKind(), Secret: p.Refs.Value.ID,
		Proof: p.Proof.ID, Reason: p.Refs.Reason.ID, Basis: repo.basis, Profile: p.Scope.Profile, Subject: p.Scope.Subject,
		Previous: repo.previous, Expected: repo.expectedVersion, Works: repo.works, Submitter: p.Scope.Submitter,
		Checks: directory.ProfileIdentityChecks{ProofRef: c.ProofRef, Verified: c.Verified, MatchClear: c.MatchClear,
			DocumentName: c.DocumentName, Holder: c.Holder, EffectiveDay: c.EffectiveDay, ValidThrough: c.ValidThrough, ExpiryProof: c.ExpiryProof},
		Action: profileAction(p.Field), Day: session.BusinessDay()}
}

// store 取当前企业的资料仓储并绑定本次真实操作者。
func (s *Platform) store(session *directory.ProfileSession, repo *profileProduction) data.SecretRepo {
	store := repo.storeRepo
	store.Session = session.Operator().Actor
	return store
}

// identityRequest 同键摘要包含字段和业务意图，不写入证明原文。
func identityRequest(session *directory.ProfileSession, in *api.ProfileIdentityRequest) flow.Request {
	operator := session.Operator()
	digest := profileDigest(in.GetPersonId(), in.GetField(), in.GetKind(), in.GetValue(), in.GetReason(), in.GetExpiry(), in.GetExpiryNote(), in.GetExtension(), in.GetProof())
	// 兼容原有直传幂等摘要，归单时同时冻结件号和版次。
	if in.GetProofId() > 0 {
		digest = profileDigest(digest, in.GetProofId(), in.GetProofEdition())
	}
	if in.GetNameDocument() != nil {
		digest = profileDigest(digest, in.GetNameDocument())
	}
	return flow.Request{TenantID: operator.Actor.TenantID, BookID: operator.Actor.BookID,
		ActorKey:   fmt.Sprintf("u:%d:m:%d:b:%d", operator.Actor.UserID, operator.Actor.MembershipID, operator.Binding),
		ActionCode: "PER_IDENTITY_EDIT", ObjectKey: "profile:" + in.GetPersonId(), RequestKey: in.GetRequestId(),
		Digest: digest}
}

// toIdentityReply 只映射审批定位，不返回敏感引用。
func toIdentityReply(out *directory.ProfileIdentityReply) *api.ProfileIdentityReply {
	return &api.ProfileIdentityReply{State: out.State, CaseId: strconv.FormatInt(out.CaseID, 10), RevisionId: strconv.FormatInt(out.RevisionID, 10),
		RevisionNo: strconv.FormatInt(out.RevisionNo, 10), Version: strconv.FormatInt(out.Version, 10), Generation: out.Generation}
}

// identityReplay 同键同义只回读原回执。
func identityReplay(saved *ent.HcmCommand, out **api.ProfileIdentityReply, err error) error {
	if err != nil {
		return err
	}
	if saved == nil {
		return roles.ErrConflict
	}
	var reply api.ProfileIdentityReply
	if err = json.Unmarshal([]byte(saved.ResultRef), &reply); err != nil {
		return roles.ErrConflict
	}
	*out = &reply
	return nil
}

// ReadProfileCurrent 按人员和业务日回查现行资料，只返回脱敏元数据。
func (s *Platform) ReadProfileCurrent(ctx context.Context, in *api.ProfileCurrentRequest) (*api.ProfileCurrentReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileCurrentReply, error) {
		person, err := per.RecordID(in.GetPersonId())
		if err != nil || fmt.Sprint(person) != in.GetPersonId() {
			return nil, roles.ErrInvalid
		}
		out := &api.ProfileCurrentReply{PersonId: in.GetPersonId(), Date: in.GetDate()}
		// 业务日先在账套时区内换算成半开区间再回查。
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, false, func(session *directory.ProfileSession) error {
			return readCurrentProfile(session, person, out)
		})
		return out, err
	})
}

// readCurrentProfile 只对获权的资料项构建脱敏回执。
func readCurrentProfile(session *directory.ProfileSession, person int64, out *api.ProfileCurrentReply) error {
	from, to, err := session.DayRange(out.Date)
	if err != nil {
		return err
	}
	// 按当前会话重算字段授权，没有任何有效授权直接拒绝。
	allowed, err := session.CurrentReadableFields(person)
	if err != nil {
		return err
	}
	if len(allowed) == 0 {
		return roles.ErrForbidden
	}
	// 先核当前权限，再读取获准业务日的资料。
	rows, err := data.ReadProfileCurrent(session.Context(), session.Tx(), data.ProfileCurrentQuery{Tenant: int64(session.Operator().Actor.TenantID), Person: person, From: from, To: to})
	if err != nil {
		return err
	}
	out.Items = currentItemsAllowed(rows, allowed)
	return nil
}

// currentItemsAllowed 回执只含版本定位和固定掩码，并逐项过滤当前授权。
func currentItemsAllowed(rows []data.ProfileCurrentRow, allowed map[string]bool) []*api.ProfileCurrentItem {
	out := make([]*api.ProfileCurrentItem, 0, len(rows))
	for _, row := range rows {
		if !allowed[row.Field] {
			continue
		}
		out = append(out, &api.ProfileCurrentItem{Field: row.Field, Masked: row.Masked, ProfileId: strconv.FormatInt(row.ProfileID, 10),
			Edition: row.Edition, RevisionId: formatPointer(row.RevisionID), CommandId: strconv.FormatInt(row.CommandID, 10),
			ActiveFrom: row.ActiveFrom.Format(time.RFC3339), ActiveUntil: formatTime(row.ActiveUntil)})
	}
	return out
}

// formatPointer 可空修订号只在存在时输出。
func formatPointer(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

// formatTime 可空失效时刻只在存在时输出。
func formatTime(v *time.Time) string {
	if v == nil {
		return ""
	}
	return v.Format(time.RFC3339)
}

// attachedProof 锁内重查归单证明及该经办在同一账套、人员与业务版本上的草稿。
func (r *profileProduction) attachedProof(in *api.ProfileIdentityRequest) (data.SecretRef, error) {
	o := r.session.Operator()
	q := data.MaterialDraftQuery{Tenant: int64(o.Actor.TenantID), Book: o.Actor.BookID, Person: r.target.Person, Subject: r.subject,
		OwnerMember: int64(o.Actor.MembershipID), OwnerBinding: o.Binding, Company: r.works[0].Use.Company, Basis: r.basis, Purpose: in.GetField(), Edition: in.GetProofEdition()}
	draft, proof, err := data.ProfileProofDraft(r.session.Context(), r.session.Tx(), q, in.GetProofId())
	if err != nil {
		return data.SecretRef{}, err
	}
	r.proofDraft = draft
	return proof, nil
}
