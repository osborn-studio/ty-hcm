// 同案候选的独立副本只归该候选，无法证实归属的密文继续阻断无图认定。
package data

import (
	"context"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
)

// subjectPhoto 仅排除在本案同名任务中为其他人建立的独立副本。
func subjectPhoto(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, rows []*ent.HcmPerSecret) (string, error) {
	copies, err := isolateNameCopies(ctx, tx, map[int64]*ent.HcmPerDocket{doc.CaseID: doc}, rows)
	if err != nil {
		return "", err
	}
	var own []*ent.HcmPerSecret
	for _, v := range rows {
		if !copies[v.ID] {
			own = append(own, v)
		}
	}
	return archivePhotoState(doc, nil, own), nil
}

// nameCopyOwners 本次查询返回的独立记录不写回数据库。
type nameCopyOwners struct {
	copies map[int64]bool              // 只排除已核他人任务副本
	tenant int64                       // 本次企业
	docs   map[int64]*ent.HcmPerDocket // 案件对应的原单
	rows   map[int64]*ent.HcmPerSecret // 有归属、待核用途的密文
	people map[int64]string            // 原档对应的自然人
	tasks  map[int64]*ent.HcmPerReview // 同名任务
}

// isolateNameCopies 对整批原档一次核对用途、任务与候选，不因另一份用途存在就排除混件。
func isolateNameCopies(ctx context.Context, tx *ent.Tx, docs map[int64]*ent.HcmPerDocket, rows []*ent.HcmPerSecret) (map[int64]bool, error) {
	b := nameCopyOwners{copies: map[int64]bool{}, docs: docs, rows: map[int64]*ent.HcmPerSecret{}, people: map[int64]string{}, tasks: map[int64]*ent.HcmPerReview{}}
	var ids []int64
	for _, v := range rows {
		if v.CaseID == nil || v.PersonID == nil || docs[*v.CaseID] == nil {
			continue
		}
		// 原单本人名下的一律参与原档核验。
		doc := docs[*v.CaseID]
		if doc.PersonID == nil || *doc.PersonID != *v.PersonID {
			b.tenant = doc.TenantID
			ids = append(ids, v.ID)
			b.rows[v.ID] = v
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return b.copies, b.check(ctx, tx, ids)
}

// check 无法确认唯一用途时保留原来的案件归属。
func (b nameCopyOwners) check(ctx context.Context, tx *ent.Tx, ids []int64) error {
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(b.tenant), u.SecretIDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	count := map[int64]int{}
	var reviews, people []int64
	for _, v := range uses {
		count[v.SecretID]++
		reviews = append(reviews, copyTaskID(v.ScopeKey))
		people = append(people, *b.rows[v.SecretID].PersonID)
	}
	// 按任务和人员的真实主键批量校验，不能只凭用途前缀。
	if err = b.load(ctx, tx, reviews, people); err != nil {
		return err
	}
	for _, v := range uses {
		if count[v.SecretID] == 1 && b.matches(v) {
			b.copies[v.SecretID] = true
		}
	}
	return nil
}

// load 同一企业中的名单、入职或更正任务共用同一归属规则。
func (b nameCopyOwners) load(ctx context.Context, tx *ent.Tx, reviews, people []int64) error {
	if len(reviews) == 0 {
		return nil
	}
	tasks, err := tx.HcmPerReview.Query().Where(r.TenantID(b.tenant), r.IDIn(reviews...), r.Kind("NAME"), r.PhotoState("AVAILABLE")).ForShare().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range tasks {
		b.tasks[v.ID] = v
	}
	// 任务中的候选编号与用途中的自然人须一致。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(b.tenant), p.IDIn(people...)).Select(p.FieldID, p.FieldPersonKey, p.FieldTenantID).ForShare().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		b.people[v.ID] = v.PersonKey
	}
	return nil
}

// matches 独立副本须对应同案、同修订、同命令及另一位候选。
func (b nameCopyOwners) matches(v *ent.HcmPerRetention) bool {
	sec := b.rows[v.SecretID]
	doc, r := b.docs[*sec.CaseID], b.tasks[copyTaskID(v.ScopeKey)]
	if r == nil || r.CandidateID == nil || *r.CandidateID != *sec.PersonID || sec.CommandID == nil || r.CommandID != *sec.CommandID {
		return false
	}
	return r.TenantID == doc.TenantID && r.BookID == doc.BookID && r.RevisionID == doc.RevisionID && doc.TenantID == sec.TenantID && copyOwnerMatches(doc, v, b.people[*sec.PersonID])
}

// copyOwnerMatches 副本独立用途与原案的实际主体不能混用。
func copyOwnerMatches(doc *ent.HcmPerDocket, v *ent.HcmPerRetention, key string) bool {
	return v.CaseID != nil && *v.CaseID == doc.CaseID && v.BookID == doc.BookID &&
		v.SubjectKey != nil && *v.SubjectKey == key && key != "" && doc.SubjectKey != key && v.CompanyKey != nil && *v.CompanyKey == doc.CompanyKey
}

// copyTaskID 严格匹配旧单件或整套槽位，不能用未知格式跳过原件核对。
func copyTaskID(scope string) int64 {
	parts := strings.Split(scope, "/")
	if len(parts) != 2 && len(parts) != 4 {
		return 0
	}
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	count, index := 1, 1
	if len(parts) == 4 {
		count, _ = strconv.Atoi(parts[2])
		index, _ = strconv.Atoi(parts[3])
	}
	if id <= 0 || index < 1 || index > count || scope != nameCopyScope(id, count, index-1) {
		return 0
	}
	return id
}
