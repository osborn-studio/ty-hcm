// 同名待办按同一事务中的原单与修订取查重条件，不从旧任务反推现行姓名。
package data

import (
	"context"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// NameQueueFacts 按本次待核的修订批量复核内建来源，不产生核看记录。
type NameQueueFacts struct {
	refresh bool                           // 送审重算保留强命中，待办展示只接受弱命中组
	Store   SecretRepo                     // 当前办理人资料仓储
	At      time.Time                      // 事务时刻
	Docs    map[int64]*ent.HcmPerDocket    // 已核定的本账套原单
	Revs    map[int64]*ent.HcmRevision     // 当前修订
	Opening OpeningQueueQuery              // 启用名单来源提供的模板校验
	Queries map[int64]CandidateQuery       // 仅服务端使用的查重条件
	Groups  map[int64][]perstore.Candidate // 每稿最新候选全集
	Uses    []ProfileUse                   // 以工作原账套核对现行主店
	WorkIDs map[int64][]int64              // 归并根的在职工作
	People  map[int64]*ent.HcmPerPerson    // 本次匹配的档案
}

// Load 先核对各类来源的实际资料，再合并查重，过期的单独来源不取得查重条件。
func (b *NameQueueFacts) Load(ctx context.Context, tx *ent.Tx) error {
	b.Queries = map[int64]CandidateQuery{}
	b.Groups = map[int64][]perstore.Candidate{}
	if len(b.Docs) == 0 {
		return nil
	}
	if err := b.entries(ctx, tx); err != nil {
		return err
	}
	if err := b.profiles(ctx, tx); err != nil {
		return err
	}
	// 名单必须显式提供同源解析能力。
	if err := b.openings(ctx, tx); err != nil {
		return err
	}
	return b.match(ctx, tx)
}

// entries 只对本稿明确引用的姓名和证件核权，共享引用去重后再查全部用途。
func (b *NameQueueFacts) entries(ctx context.Context, tx *ent.Tx) error {
	pairs := map[int64]entryPair{}
	links := map[SecretLink]bool{}
	for rev, d := range b.Docs {
		if d.Kind != "ENTRY" {
			continue
		}
		// 表单的比较证据必须与本修订字段逐项一致。
		pair, err := entryCandidatePair(d)
		if err == nil {
			pairs[rev] = pair
			links[pair.name.Value], links[pair.id.Value] = true, true
		}
	}
	if len(pairs) == 0 {
		return nil
	}
	return b.entryValues(ctx, tx, pairs, slices.Collect(maps.Keys(links)))
}

// entryValues 先按主键加锁，后按完整用途核实；无法证明仍可用时不返回入职资料。
func (b *NameQueueFacts) entryValues(ctx context.Context, tx *ent.Tx, pairs map[int64]entryPair, links []SecretLink) error {
	var ids []int64
	for _, v := range links {
		ids = append(ids, v.ID)
	}
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(b.Store.Keys.tenant), secret.IDIn(ids...), secret.EraseState("OPEN"),
		secret.PurgedAtIsNil(), secret.EraseEpoch(0), secret.CipherNotNil()).Order(secret.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 密文存在不代表还在可用期，双份实际用途都要核准。
	uses, err := b.Store.Uses.readable(ctx, tx, links)
	if err != nil {
		return nil
	}
	b.verifiedPairs(tx, pairs, mapSecrets(rows), uses)
	return nil
}

// verifiedPairs 公用姓名与证件也必须各自有本修订的用途。
func (b *NameQueueFacts) verifiedPairs(tx *ent.Tx, pairs map[int64]entryPair, byID map[int64]*ent.HcmPerSecret, uses []*ent.HcmPerRetention) {
	for rev, p := range pairs {
		name, id := byID[p.name.Value.ID], byID[p.id.Value.ID]
		if !p.accepts(name) || !p.accepts(id) || p.verifyUses(tx, uses) != nil {
			continue
		}
		if q, e := p.query(b.Store, []*ent.HcmPerSecret{name, id}); e == nil {
			b.Queries[rev] = q
		}
	}
}

// accepts 与 entrySecrets 一致，仅允许本单或此人明确共享的两项引用。
func (p entryPair) accepts(s *ent.HcmPerSecret) bool {
	if s == nil {
		return false
	}
	if s.CaseID != nil && *s.CaseID == p.row.CaseID {
		return true
	}
	return p.row.PersonID != nil && s.PersonID != nil && *s.PersonID == *p.row.PersonID && slices.Contains(entrySharedIDs(p.row), s.ID)
}

// profiles 按所有更正人的现行证件资料号与本稿姓名密文号预载。
func (b *NameQueueFacts) profiles(ctx context.Context, tx *ent.Tx) error {
	refs := map[int64]*profileNameChange{}
	var people []int64
	for rev, d := range b.Docs {
		if d.Kind != "IDENTITY" || d.PersonID == nil {
			continue
		}
		if ref, err := decodeProfileNameRef(b.Revs[rev], d); err == nil {
			refs[rev] = ref
			people = append(people, ref.Person)
		}
	}
	// 更正人必须有自己已核准的现行证件版本。
	if len(refs) == 0 {
		return nil
	}
	rows, err := tx.HcmPerProfile.Query().Where(profile.TenantID(b.Store.Keys.tenant), profile.PersonIDIn(people...),
		profile.FieldCode("ID"), profile.ActiveUntilIsNil(), profile.SecretIDNotNil()).All(ctx)
	if err != nil {
		return err
	}
	return b.profileValues(ctx, tx, refs, rows)
}

// profileValues 当前证件版本必须唯一。标记的实际种类及归属在批量查重时再核定。
func (b *NameQueueFacts) profileValues(ctx context.Context, tx *ent.Tx, refs map[int64]*profileNameChange, versions []*ent.HcmPerProfile) error {
	ids, docs := queueDocumentIDs(versions)
	for _, ref := range refs {
		ids = append(ids, ref.Secret)
	}
	// 只装载本批修订涉及的未清除记录。
	rows, err := tx.HcmPerSecret.Query().Where(secret.TenantID(b.Store.Keys.tenant), secret.IDIn(ids...),
		secret.PurgedAtIsNil(), secret.EraseState("OPEN")).All(ctx)
	if err != nil {
		return err
	}
	byID := mapSecrets(rows)
	for rev, ref := range refs {
		b.profileQuery(rev, ref, byID[ref.Secret], byID[docs[ref.Person]])
	}
	return nil
}

// queueDocumentIDs 同一人若同时存在多个现行版本，不择一放行。
func queueDocumentIDs(versions []*ent.HcmPerProfile) ([]int64, map[int64]int64) {
	var ids []int64
	docs := map[int64]int64{}
	for _, v := range versions {
		ids = append(ids, *v.SecretID)
		id := *v.SecretID
		if _, seen := docs[v.PersonID]; seen {
			id = 0
		}
		docs[v.PersonID] = id
	}
	return ids, docs
}

// profileQuery 姓名只能取原单本人的新值，证件只使用已采用的不可还原标记。
func (b *NameQueueFacts) profileQuery(rev int64, ref *profileNameChange, name, id *ent.HcmPerSecret) {
	if name == nil || name.PersonID == nil || *name.PersonID != ref.Person || name.Item != "NAME" || name.Cipher == nil || id == nil || id.Marker == nil {
		return
	}
	text, err := profileClearName(b.Store, name)
	if err == nil {
		b.Queries[rev] = CandidateQuery{Tenant: name.TenantID, Name: text, Marker: *id.Marker, ExcludeRoot: ref.Person}
	}
}
