// 名册读取沿用资料版、原密文和工作使用区间，只对已获权的引用批量查询。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// phoneSource 每种记录一次加载，使用工作用途定位，不按手机号合并。
type phoneSource struct {
	profiles map[int64]*ent.HcmPerProfile      // 实际生效的资料。
	secrets  map[int64]*ent.HcmPerSecret       // 同企业的可读手机密文。
	uses     map[[2]int64]*ent.HcmPerRetention // 按资料版和工作定位唯一份额。
}

// read 按原顺序交付，每行独立拒绝，禁止使用人事详情或复制权限补齐。
func (f *phoneRead) read(ctx context.Context) error {
	allowed, err := f.grant(ctx)
	if err != nil {
		return secretDenied(err)
	}
	f.out = make([]ExportPhoneValue, len(f.rows))
	profiles, secrets := f.candidates(allowed)
	if len(profiles) == 0 {
		return nil
	}
	// 只在已通过授权之后按资料、密文、用途三类读取。
	src, err := f.source(ctx, profiles, secrets)
	if err != nil {
		return err
	}
	for i, row := range f.rows {
		if allowed[row] && row.valid(f.batch.TenantID) {
			f.out[i].body = f.openRow(src, row)
		}
	}
	return nil
}

// candidates 未获准行不得查库，即使授权方额外返回了非手机的许可。
func (f *phoneRead) candidates(allowed map[ExportPhoneRow]bool) ([]int64, []int64) {
	var profiles, secrets []int64
	for _, row := range f.rows {
		if row.valid(f.batch.TenantID) && allowed[row] {
			profiles = append(profiles, row.Profile)
			secrets = append(secrets, row.Ref.ID)
		}
	}
	return profiles, secrets
}

// source 不使用 FOR UPDATE。上游统一人员锁覆盖本事务，所有查询都使用原连接。
func (f *phoneRead) source(ctx context.Context, profiles, secrets []int64) (phoneSource, error) {
	var src phoneSource
	t := f.batch.TenantID
	ps, err := f.tx.HcmPerProfile.Query().Where(p.TenantID(t), p.FieldCode("PHONE"), p.IDIn(profiles...)).
		Select(p.FieldID, p.FieldPersonID, p.FieldEdition, p.FieldVersion, p.FieldSecretID, p.FieldActiveFrom, p.FieldActiveUntil).All(ctx)
	if err != nil {
		return src, err
	}
	ss, err := f.tx.HcmPerSecret.Query().Where(s.TenantID(t), s.IDIn(secrets...), s.Item("PHONE"), s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).All(ctx)
	if err != nil || len(ss) == 0 {
		return src, err
	}
	// 只把实际读到的手机号密文交给混件与计期守卫。
	uses, err := f.shares(ctx, viewRows{secrets: ss}.links())
	if err != nil {
		return src, err
	}
	return indexPhones(ps, ss, uses), nil
}

// shares 计期服务故障时停办，单件缺少有效范围或期限时仅拒绝该件。
func (f *phoneRead) shares(ctx context.Context, links []SecretLink) ([]*ent.HcmPerRetention, error) {
	g := f.repo.Uses
	if g.Scopes == nil || g.Clock == nil {
		return nil, errSecretFault
	}
	batch := originalBatch{tenant: f.batch.TenantID}
	for _, link := range links {
		batch.secrets = append(batch.secrets, link.ID)
	}
	scopes, err := g.Scopes(ctx, f.tx, links)
	if err != nil {
		return nil, errSecretFault
	}
	// 与核看复用同一份逐件判定，未决、漏判及混件不得互借期限。
	rows, decisions, err := batch.classify(ctx, f.tx, g.Clock)
	if err != nil {
		return nil, err
	}
	return originalShares(rows, scopes, decisions, links), nil
}

// indexPhones 相同工作和资料版出现多份现行用途时不得任选一份。
func indexPhones(ps []*ent.HcmPerProfile, ss []*ent.HcmPerSecret, uses []*ent.HcmPerRetention) phoneSource {
	src := phoneSource{map[int64]*ent.HcmPerProfile{}, map[int64]*ent.HcmPerSecret{}, map[[2]int64]*ent.HcmPerRetention{}}
	for _, row := range ps {
		src.profiles[row.ID] = row
	}
	for _, row := range ss {
		src.secrets[row.ID] = row
	}
	// 原单和历史访问的份额不能代替现工作手机号用途。
	for _, row := range uses {
		if row.ProfileID == nil || row.EmploymentID == nil || row.CaseID != nil || row.ScopeKey != fmt.Sprintf("profile:%d:PHONE", *row.EmploymentID) {
			continue
		}
		key := [2]int64{*row.ProfileID, *row.EmploymentID}
		if _, exists := src.uses[key]; exists {
			row = nil
		}
		src.uses[key] = row
	}
	return src
}

// openRow 必须同时命中冻结工作、本人的现值以及同一原用途，过期和无法按原版验读一律留空。
func (f *phoneRead) openRow(src phoneSource, row ExportPhoneRow) []byte {
	profile, secret, use := src.profiles[row.Profile], src.secrets[row.Ref.ID], src.uses[[2]int64{row.Profile, row.Work}]
	if !row.current(profile) || secret == nil || reference(secret) != row.Ref || secret.PersonID == nil || *secret.PersonID != row.Person {
		return nil
	}
	if use == nil || use.SecretID != secret.ID || use.BookID != f.batch.BookID || use.CompanyKey == nil || *use.CompanyKey != row.Company || !usable(use) {
		return nil
	}
	// 只验证实际登记版本，不尝试其他用途、当前活跃版或旧号。
	body, err := f.repo.Keys.verify(secret)
	if err != nil {
		return nil
	}
	f.limit(profile.ActiveUntil)
	f.limit(use.UseUntil)
	f.limit(use.DueAt)
	return body
}

// current 严格核对资料版和左闭右开的现行时间区间。
func (row ExportPhoneRow) current(profile *ent.HcmPerProfile) bool {
	now := time.Now()
	return profile != nil && profile.PersonID == row.Person && profile.Edition == row.Edition && profile.Version == row.Version &&
		profile.SecretID != nil && *profile.SecretID == row.Ref.ID && !now.Before(profile.ActiveFrom) &&
		(profile.ActiveUntil == nil || now.Before(*profile.ActiveUntil))
}
