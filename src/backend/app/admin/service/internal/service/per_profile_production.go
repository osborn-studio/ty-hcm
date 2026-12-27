// 共用资料生产适配把锁内授权、密封采用和命令回执接到既有规则服务。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// profileProduction 只保存当前事务所需的非敏感状态，不跨请求复用。
type profileProduction struct {
	session         *directory.ProfileSession // 统一事务及授权适配
	target          directory.ProfileTarget   // 本次人员与原单
	write           bool                      // 直改需持锁，预览只读
	expected        string                    // 页面预取的范围版本
	command         *ent.HcmCommand           // 本次受理命令
	storeRepo       data.SecretRepo           // Platform 注入的真实资料仓储
	works           []directory.ProfileWork   // 锁内重算的全部工作
	previous        int64                     // 当前资料行
	expectedVersion int64                     // 当前资料行版本
	basis           string                    // 本次范围版本
	reply           *api.ProfilePhoneReply    // 已脱敏回执
}

// LockProfile 按当前人员、全部工作和一份完整授权构造规则输入。
func (r *profileProduction) LockProfile(ctx context.Context, tx *ent.Tx, in Correction) (ProfileContext, error) {
	if r.session == nil || r.target.Person <= 0 {
		return ProfileContext{}, roles.ErrInvalid
	}
	operator := r.session.Operator()
	// 直改需持锁，预览只读同一事务。
	if r.write {
		if err := operator.Lock(ctx, tx, r.target.Revision, []int64{r.target.Person}); err != nil {
			return ProfileContext{}, err
		}
	}
	works, err := r.session.Works(r.target.Person, r.session.Now())
	if err != nil {
		return ProfileContext{}, err
	}
	r.works = works
	return r.profileContext(in, operator, works)
}

// profileContext 装配人员主体、授权、现值摘要和在办状态。
func (r *profileProduction) profileContext(in Correction, operator data.EntryOperator, works []directory.ProfileWork) (ProfileContext, error) {
	person, err := r.session.Person(r.target.Person)
	if err != nil || person.TenantID != int64(operator.Actor.TenantID) {
		return ProfileContext{}, roles.ErrNotFound
	}
	// 授权、别名、冻结入职和现值都在同一锁内取得。
	scope, err := r.profileScope(in, operator.Actor.BookID, person, works)
	if err != nil {
		return ProfileContext{}, err
	}
	if !scope.allows(profileAction(in.Field)) {
		return ProfileContext{}, roles.ErrForbidden
	}
	// 回执中的冻结依据必须与当前范围一致，旧页面不能沿用。
	r.basis = profileDigest(scope.Basis, scope.Profile, scope.Submitter.Authority)
	if r.expected != "" && r.expected != r.basis {
		return ProfileContext{}, roles.ErrConflict
	}
	return scope, nil
}

// profileFacts 一次锁内读取授权、别名、冻结入职和现值，不循环查库。
type profileFacts struct {
	grants   []per.ProfileGrant   // 全部办理授权
	aliases  map[string]string    // 已核别名
	sent     bool                 // 已有冻结入职
	profiles []*ent.HcmPerProfile // 本人全部资料版本
}

// profileFacts 读取本次范围所需的全部受控事实。
func (r *profileProduction) profileFacts(in Correction, person *ent.HcmPerPerson, works []directory.ProfileWork) (profileFacts, error) {
	var f profileFacts
	var err error
	if f.grants, err = r.session.Grants(profileAction(in.Field), person.PersonKey, works, profileFields(in.Field)); err != nil {
		return f, err
	}
	if f.aliases, err = r.session.Aliases(); err != nil {
		return f, err
	}
	if f.sent, err = r.session.EntrySubmitted(person.ID, person.PersonKey); err != nil {
		return f, err
	}
	f.profiles, err = r.session.CurrentProfiles(person.ID)
	return f, err
}

// profileScope 按人员、工作集和真实现值形成本次范围摘要。
func (r *profileProduction) profileScope(in Correction, book int64, person *ent.HcmPerPerson, works []directory.ProfileWork) (ProfileContext, error) {
	f, err := r.profileFacts(in, person, works)
	if err != nil {
		return ProfileContext{}, err
	}
	// 现值版本与提交范围同时冻结，后续任一变化都使旧依据失配。
	r.previous, r.expectedVersion = profileVersion(f.profiles, in.Field)
	ids := profileWorkIDs(works)
	submitter := firstProfileGrant(f.grants, profileAction(in.Field), ids)
	return ProfileContext{Tenant: person.TenantID, Book: book, Subject: person.PersonKey, Works: ids,
		Submitter: submitter, Aliases: f.aliases, EntrySubmitted: f.sent,
		Basis: profileDigest(person.ID, works, f.grants), Profile: profileDigest(f.profiles)}, nil
}

// profileVersion 找到当前在用版本，缺项时明确使用首版。
func profileVersion(rows []*ent.HcmPerProfile, field string) (int64, int64) {
	for _, row := range rows {
		if row.FieldCode == field && row.ActiveUntil == nil {
			return row.ID, row.Version
		}
	}
	return 0, 0
}

// profileFields 只向权限层提供本次真实修改字段。
func profileFields(field string) []string {
	switch field {
	case "PHONE":
		return []string{"phone"}
	case "NAME":
		return []string{"name", "changeProof"}
	case "ID":
		return []string{"identity.kind", "identity.number", "identity.photo", "changeProof"}
	case "CARD":
		return []string{"bank.name", "bank.number", "bank.photo"}
	}
	return nil
}

// profileWorkIDs 保持仓储返回的真实工作顺序。
func profileWorkIDs(works []directory.ProfileWork) []int64 {
	ids := make([]int64, 0, len(works))
	for _, work := range works {
		ids = append(ids, work.Use.Work)
	}
	return ids
}

// firstProfileGrant 只选择一份覆盖全部工作的授权，局部授权不能相加。
func firstProfileGrant(grants []per.ProfileGrant, action string, works []int64) per.ProfileGrant {
	for _, grant := range grants {
		if grant.Covers(action, works) {
			return grant
		}
	}
	return per.ProfileGrant{Action: action}
}

// SaveProfile 手机号只在同一事务内密封、采用、写变更事件并返回掩码。
func (r *profileProduction) SaveProfile(ctx context.Context, tx *ent.Tx, w ProfileWrite) error {
	if w.Field != "PHONE" || w.Decision != "APPLY" {
		return roles.ErrInvalid
	}
	if r.command == nil {
		return roles.ErrConflict
	}
	adoption, refs, err := r.sealPhone(ctx, tx, w)
	if err != nil {
		return err
	}
	// 采用先复验密文和原因引用，再写回执与变更事件。
	application := ProfileApplication{Operator: r.session.Operator(), Decision: ProfileDecision{Field: w.Field, Current: w.Scope}, Version: adoption}
	application.Materials = profileMaterialProof(refs)
	if err = application.Apply(ctx, tx); err != nil {
		return err
	}
	return r.finishPhone(ctx, tx, phoneDone{write: w, refs: refs, adoption: application.Version})
}

// sealPhone 使用本次命令建立独立用途和新密文，不改变当前版本。
func (r *profileProduction) sealPhone(ctx context.Context, tx *ent.Tx, w ProfileWrite) (data.ProfileAdoption, ProfileRefs, error) {
	use := data.SecretUse{Tenant: w.Scope.Tenant, Book: w.Scope.Book, Command: r.command.ID, Person: r.target.Person,
		Company: r.works[0].Use.Company, Subject: w.Scope.Subject, Scope: "profile/change/phone"}
	materials := ProfileMaterials{Store: r.store(ctx), Use: use}
	refs, err := materials.SealChange(ctx, tx, w.Correction)
	adoption := data.ProfileAdoption{Keys: materials.Store.Keys, Tenant: use.Tenant, Person: use.Person, Field: w.Field,
		Previous: r.previous, Expected: r.expectedVersion, Secret: refs.Value.ID, Command: r.command.ID, At: r.session.Now(), Uses: r.uses()}
	return adoption, refs, err
}

// store 取当前企业的受控资料仓储，密钥和会话均由平台装配。
func (r *profileProduction) store(_ context.Context) data.SecretRepo {
	store := r.storeRepo
	store.Session = r.session.Operator().Actor
	return store
}

// uses 把真实工作及各自账套公司转换为采用用途，不从请求选择公司。
func (r *profileProduction) uses() []data.ProfileUse {
	uses := make([]data.ProfileUse, 0, len(r.works))
	for _, work := range r.works {
		uses = append(uses, work.Use)
	}
	return uses
}

// profileMaterialProof 复验新值及原因的密封引用，未附原因不得采用。
func profileMaterialProof(refs ProfileRefs) func(context.Context, *ent.Tx, ProfileDecision, data.ProfileAdoption) error {
	return func(_ context.Context, _ *ent.Tx, _ ProfileDecision, adoption data.ProfileAdoption) error {
		if refs.Value.ID != adoption.Secret || refs.Value.UID == "" || refs.Reason.ID <= 0 {
			return roles.ErrConflict
		}
		return nil
	}
}

// phoneDone 手机号采用结果与密封引用，回写事件和可重放回执。
type phoneDone struct {
	write    ProfileWrite         // 本次已核直改
	refs     ProfileRefs          // 新值与原因引用
	adoption data.ProfileAdoption // 已采用版本
}

// finishPhone 采用成功后补齐变更事件和可重放回执。
func (r *profileProduction) finishPhone(ctx context.Context, tx *ent.Tx, done phoneDone) error {
	row, err := currentProfileRow(ctx, tx, done.adoption)
	if err != nil {
		return err
	}
	if err = r.session.RecordChange(r.command, row, fmt.Sprint(done.adoption.Previous), done.refs.Value.UID); err != nil {
		return err
	}
	// 回执只给掩码和版本，不出明文号码或原因。
	r.reply = &api.ProfilePhoneReply{State: "APPLIED", Masked: maskProfilePhone(done.write.Value), ProfileId: fmt.Sprint(row.ID), Edition: row.Edition}
	return r.session.FinishCommand(r.command, r.reply)
}

// currentProfileRow 回读本事务实际采用的资料版本，不信任调用方提交的状态。
func currentProfileRow(ctx context.Context, tx *ent.Tx, adoption data.ProfileAdoption) (*ent.HcmPerProfile, error) {
	return tx.HcmPerProfile.Query().Where(hcmperprofile.TenantID(adoption.Tenant), hcmperprofile.PersonID(adoption.Person),
		hcmperprofile.FieldCode(adoption.Field), hcmperprofile.SecretID(adoption.Secret), hcmperprofile.CommandID(adoption.Command)).Only(ctx)
}

// maskProfilePhone 只保留末尾四位用于回读，完整号码只存密文。
func maskProfilePhone(value string) string {
	if len(value) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(value)-4) + value[len(value)-4:]
}

// profileDigest 使用确定性 JSON 摘要，不将原文写入日志或命令结果。
func profileDigest(values ...any) string {
	raw, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// profileRules 仅接已明确的号码规则，未知属地或证件类型默认拒绝。
type profileRules struct{}

// PhoneAllowed 校验中国大陆手机号，其他属地未配置时不推定合法。
func (profileRules) PhoneAllowed(region, local string) bool {
	return region == "86" && len(local) == 11 && local[0] == '1' && per.ProfileDigits(local)
}

// DocumentAllowed 非居民身份证按通用文本长度校验，不扩展支持的类别。
func (profileRules) DocumentAllowed(kind, number string) bool {
	_, err := per.BusinessKey(number)
	return kind != "" && kind != "CN_ID" && err == nil && len(number) <= 64
}
