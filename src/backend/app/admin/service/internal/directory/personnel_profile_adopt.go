// 资料更正批准时重验原值、范围、证据和双方授权，再自动采用新值。
package directory

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	pf "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// finishProfile 提交只冻结送审人，终审先重验再冻结批准人并采用。
func (t *approvalTicket) finishProfile(c *ent.HcmCommand) error {
	p := t.body.Profile
	key := per.ApprovalKey{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Revision: t.row.ID, Kind: p.Field}
	archive := ProfileArchive{Ctx: t.ctx, Tx: t.Tx}
	switch c.ActionCode {
	case "PER_SUBMIT":
		if err := archive.Freeze(key, c.ID, p.Submitter); err != nil {
			return err
		}
		return t.settleProfileNames(c.ID)
	case "PER_RETURN", "PER_WITHDRAW":
		// 退回和撤回只保留旧稿并开下一稿，采用和批准人冻结只在终审发生。
		return nil
	case "PER_APPROVE":
		if err := t.profileNamesReady(); err != nil {
			return err
		}
	default:
		return ErrInvalid
	}
	return t.approveProfile(c, key, archive)
}

// approveProfile 独立批准时才冻结批准人并写入现行资料。
func (t *approvalTicket) approveProfile(c *ent.HcmCommand, key per.ApprovalKey, archive ProfileArchive) error {
	p := t.body.Profile
	grant, err := t.approverGrant(p)
	if err != nil {
		return err
	}
	// 批准前重查原提交人、原值、用途、证据和回避。
	if err = t.verifyProfile(key, archive, grant, c.ID); err != nil {
		return err
	}
	// 冻结批准依据后再采用新值，任一失败同事务回滚。
	if err = archive.Freeze(key, c.ID, grant); err != nil {
		return err
	}
	if err = t.adoptProfile(c, key, p); err != nil {
		return err
	}
	if err := t.closeProfileExclusion(); err != nil {
		return err
	}
	return t.refreshRenamed(p, c.ID)
}

// refreshRenamed 姓名生效时同步重派其他入职单的核对任务，不能留下已失效的空组凭据。
func (t *approvalTicket) refreshRenamed(p *profilePayload, cmd int64) error {
	if p.Field != "NAME" {
		return nil
	}
	person, err := t.Tx.HcmPerPerson.Get(t.ctx, p.Person)
	if err != nil {
		return err
	}
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), trigger: person, cmd: cmd, at: t.Now}
	return in.run()
}

// closeProfileExclusion 资料更正批准、退回或撤回后关闭在办占用，允许后续更正。
func (t *approvalTicket) closeProfileExclusion() error {
	n, err := t.Tx.HcmPerExclusion.Update().Where(e.TenantID(int64(t.Actor.TenantID)), e.CaseID(t.record.ID), e.RevisionID(t.row.ID),
		e.SubjectKey(t.body.Key), e.CompanyKey(t.record.CompanyKey), e.Kind(t.sourceKind()), e.ClosedAtIsNil()).
		SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}

// approverGrant 按当前全部工作重算终审授权，不能沿用页面或原提交范围。
func (t *approvalTicket) approverGrant(p *profilePayload) (per.ProfileGrant, error) {
	ps := &ProfileSession{x: t.workSession}
	grants, err := ps.Grants("approve", p.Subject, p.works(), profileReadFields(p.Field))
	if err != nil {
		return per.ProfileGrant{}, err
	}
	g := firstGrant(grants, "approve", p.ids())
	excluded := []string{p.Subject, p.Submitter.Actor}
	if p.Submitter.Principal != "" {
		excluded = append(excluded, p.Submitter.Principal)
	}
	if !g.Covers("approve", p.ids()) || !g.Independent(t.aliases, excluded) {
		return per.ProfileGrant{}, ErrForbidden
	}
	// 历史经办、复核及委托双方仍须回避本次批准。
	if t.owners != nil && (t.owners.excluded(g.Actor, t.aliases) || g.Principal != "" && t.owners.excluded(g.Principal, t.aliases)) {
		return per.ProfileGrant{}, ErrForbidden
	}
	return g, nil
}

// firstGrant 只选一份覆盖全部工作的授权，局部授权不能相加。
func firstGrant(grants []per.ProfileGrant, action string, works []int64) per.ProfileGrant {
	for _, g := range grants {
		if g.Covers(action, works) {
			return g
		}
	}
	return per.ProfileGrant{Action: action}
}

// verifyProfile 原值、工作、证据、期限和双方授权任一变化都不得采用。
func (t *approvalTicket) verifyProfile(key per.ApprovalKey, archive ProfileArchive, grant per.ProfileGrant, command int64) error {
	p := t.body.Profile
	sub, err := archive.ReadSubmission(key)
	if err != nil || !sub.Grant.Covers(p.Action, p.ids()) || !sub.Grant.Independent(t.aliases, []string{p.Subject}) {
		return ErrConflict
	}
	if err = t.verifyProfileParties(p, sub.Grant, grant); err != nil {
		return err
	}
	if !p.validChecks() {
		return ErrConflict
	}
	// 证件到期日按批准时当地业务日复查，过期须有另核凭据。
	if p.Field == "ID" && !p.Checks.validThrough(t.profileDay()) && p.Checks.ExpiryProof <= 0 {
		return ErrConflict
	}
	return t.verifyProfileState(p, sub.Grant, command)
}

// verifyProfileParties 批准人及其委托人不得是本人、原提交人或其委托双方。
func (t *approvalTicket) verifyProfileParties(p *profilePayload, sub, grant per.ProfileGrant) error {
	parties := []string{sub.Actor, sub.Principal, p.Subject}
	if slices.ContainsFunc(parties, func(party string) bool { return party != "" && (party == grant.Actor || party == grant.Principal) }) {
		return ErrForbidden
	}
	return nil
}

// verifyProfileState 批准前复核证明引用、提交人当前授权、现行版本和全部在职用途。
func (t *approvalTicket) verifyProfileState(p *profilePayload, sub per.ProfileGrant, command int64) error {
	if err := t.profileRefs(p); err != nil {
		return err
	}
	if err := t.currentSubmitter(p, sub); err != nil {
		return err
	}
	if err := t.profileCurrent(p); err != nil {
		return err
	}
	return t.profileUses(p, command)
}

// profileDay 采用办理账套当地业务日，过期复查不随服务器时区改变。
func (t *approvalTicket) profileDay() string {
	return (&ProfileSession{x: t.workSession}).BusinessDay()
}

// profileRefs 证明与原因引用必须真实存在且属于同一人员。
func (t *approvalTicket) profileRefs(p *profilePayload) error {
	rows, err := t.Tx.HcmPerSecret.Query().Where(s.TenantID(int64(t.Actor.TenantID)), s.PersonID(p.Person),
		s.IDIn(p.Proof, p.Reason), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.CipherNotNil()).All(t.ctx)
	if err != nil || len(rows) != 2 {
		return ErrConflict
	}
	for _, row := range rows {
		// 归单证明只认该原单已核看的附件，原因仍按原资料用途核验。
		if p.Attached && row.ID == p.Proof {
			if row.Item != "ASSET" || row.CaseID == nil || *row.CaseID != t.record.ID {
				return ErrConflict
			}
			continue
		}
		if row.Item != "PROFILE" && row.Item != "REASON" {
			return ErrConflict
		}
	}
	return nil
}

// currentSubmitter 审批时重算原提交人当前完整授权，撤权或换绑即不可采用。
func (t *approvalTicket) currentSubmitter(p *profilePayload, old per.ProfileGrant) error {
	ps := &ProfileSession{x: t.workSession}
	q := profileGrantQuery{actor: old.Actor, member: old.Member, binding: old.Binding, action: p.Action,
		subject: p.Subject, works: p.works(), fields: profileEditFields(p.Field)}
	grants, err := ps.memberGrants(q)
	if err != nil {
		return err
	}
	current := firstGrant(grants, p.Action, p.ids())
	if !current.Covers(p.Action, p.ids()) || !old.SameAuthority(current) || !current.Independent(t.aliases, []string{p.Subject}) {
		return ErrConflict
	}
	return nil
}

// validChecks 姓名和证件分别要求核名、查重与期限证据。
func (p *profilePayload) validChecks() bool {
	c := p.Checks
	if c.ProofRef <= 0 || c.EffectiveDay == "" {
		return false
	}
	if p.Field == "NAME" {
		return c.Holder && c.DocumentName
	}
	return c.MatchClear && p.Field == "ID" && c.Verified && (c.ExpiryProof > 0 || c.validThrough(c.EffectiveDay))
}

// validThrough 证件截止日不得早于生效日。
func (c profileIdentityChecks) validThrough(day string) bool {
	from, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return false
	}
	until, err := time.Parse(time.DateOnly, c.ValidThrough)
	return err == nil && !until.Before(from)
}

// profileCurrent 现行资料行必须仍是提交时的行和版本。
func (t *approvalTicket) profileCurrent(p *profilePayload) error {
	row, err := t.Tx.HcmPerProfile.Query().Where(pf.TenantID(int64(t.Actor.TenantID)), pf.PersonID(p.Person), pf.FieldCode(p.Field),
		pf.ActiveUntilIsNil()).Only(t.ctx)
	return p.checkPrevious(row, err)
}

// checkPrevious 缺号补录只认提交时无旧版且终审时仍未补号。
func (p *profilePayload) checkPrevious(row *ent.HcmPerProfile, err error) error {
	// 不能把查询失败、过期版本或缺失姓名当成首次补号。
	if ent.IsNotFound(err) && p.Field == "ID" && p.Previous == 0 && p.Expected == 0 {
		return nil
	}
	if err != nil || row == nil || row.ID != p.Previous || row.Version != p.Expected {
		return ErrConflict
	}
	return nil
}

// profileUses 锁内重算全部在职工作，与提交冻结的用途逐项一致。
func (t *approvalTicket) profileUses(p *profilePayload, command int64) error {
	a := data.ProfileAdoption{Tenant: int64(t.Actor.TenantID), Person: p.Person, Field: p.Field, Secret: p.Secret,
		Revision: &t.row.ID, Command: command, At: t.Now, Uses: profileUses(p)}
	if _, err := a.VerifyUses(t.ctx, t.Tx, p.Subject); err != nil {
		return err
	}
	return nil
}

// profileUses 把审批载荷还原为受控用途，不重复读取资料值。
func profileUses(p *profilePayload) []data.ProfileUse {
	out := make([]data.ProfileUse, 0, len(p.Works))
	for _, w := range p.Works {
		out = append(out, data.ProfileUse{Book: w.Book, Company: w.Company, Work: w.Work, Until: w.Until})
	}
	return out
}

// adoptProfile 采用新值并关闭原版；证件同时切换有效标记与更正明细。
func (t *approvalTicket) adoptProfile(c *ent.HcmCommand, key per.ApprovalKey, p *profilePayload) error {
	oldMarker, err := t.oldMarker(p)
	if err != nil {
		return err
	}
	a := data.ProfileAdoption{Keys: t.profileStore.Keys, Tenant: int64(t.Actor.TenantID), Person: p.Person, Field: p.Field,
		Previous: p.Previous, Expected: p.Expected, Secret: p.Secret, Revision: &t.row.ID, Command: c.ID, At: t.Now, Uses: profileUses(p)}
	// 提交到批准之间可能新增他人证件归属，采用前再查重一次。
	if p.Field == "ID" {
		if err = a.RequireDocumentOwner(t.ctx, t.Tx); err != nil {
			return err
		}
	}
	if _, err = data.AdoptProfile(t.ctx, t.Tx, a); err != nil {
		return err
	}
	if p.Field != "ID" {
		return nil
	}
	return data.SwitchIdentity(t.ctx, t.Tx, data.IdentitySwitch{Tenant: a.Tenant, Book: t.Actor.BookID, Person: a.Person, Kind: p.Kind,
		Secret: a.Secret, Revision: t.row.ID, Proof: p.Proof, At: a.At, OldMarker: oldMarker})
}

// oldMarker 清除后仍按本人的不可还原标记核对，不取旧号码或原件。
func (t *approvalTicket) oldMarker(p *profilePayload) (string, error) {
	if p.Field != "ID" || p.Previous <= 0 {
		return "", nil
	}
	row, err := t.Tx.HcmPerProfile.Get(t.ctx, p.Previous)
	if err != nil || row.PersonID != p.Person || row.FieldCode != "ID" || row.SecretID == nil {
		return "", ErrConflict
	}
	// 标记只在同企业、同人和证件用途下匹配。
	old, err := t.Tx.HcmPerSecret.Query().Where(s.ID(*row.SecretID), s.TenantID(row.TenantID), s.PersonID(p.Person), s.Item("ID")).Select(s.FieldMarker).Only(t.ctx)
	if err != nil {
		return "", err
	}
	if old.Marker == nil {
		return "", nil
	}
	return *old.Marker, nil
}
