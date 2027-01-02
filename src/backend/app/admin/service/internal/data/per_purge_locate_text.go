// 在草稿、快照和名单的文字里逐字查找本件号码。号码只在内存比对，不进入查询语句和日志。
package data

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"regexp"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// locateWord 字母数字连续七位以上才可能是证件或银行卡号码。
var locateWord = regexp.MustCompile(`[A-Z0-9]{7,}`)

// locateDigits 号码至少含五个数字，排除英文单词。
const locateDigits = 5

// readTokens 照片没有可查找的文字。号码和整卡必须能读出号码，否则不能证明别处没有。
func (v *locateScope) readTokens(keys *PersonnelKeys) error {
	if v.row.Item == "ASSET" {
		return nil
	}
	plain, err := v.open(keys)
	if err != nil {
		return err
	}
	defer clear(plain)
	// 证件号码整串查找，避免较短的号码漏掉。
	if v.row.Item == "ID" {
		v.tokens = [][]byte{normalText(plain)}
		if len(v.tokens[0]) < locateDigits {
			return errSecret
		}
		return nil
	}
	v.tokens = numberTokens(plain)
	if v.row.Item == "CARD" && len(v.tokens) == 0 {
		return errSecret
	}
	return nil
}

// open 验读本件密文。外置的非照片资料没有读取途径，按不能核对处理。
func (v *locateScope) open(keys *PersonnelKeys) ([]byte, error) {
	ring := keys.Tenant(v.tenant)
	if ring == nil || v.row.Cipher == nil || len(*v.row.Cipher) == 0 {
		return nil, errSecret
	}
	plain, err := ring.verify(v.row)
	if err != nil {
		return nil, errSecret
	}
	return plain, nil
}

// normalText 去掉空格和连字符并统一大写，分段书写的号码也能比对。
func normalText(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	for _, c := range bytes.ToUpper(raw) {
		if c != ' ' && c != '-' && c != '\t' {
			out = append(out, c)
		}
	}
	return out
}

// numberTokens 取出内容里的长号码。八位日期不算号码，否则会与其他日期误配。
func numberTokens(plain []byte) [][]byte {
	text := normalText(plain)
	defer clear(text)
	var out [][]byte
	for _, word := range locateWord.FindAll(text, -1) {
		digits := 0
		for _, c := range word {
			if c >= '0' && c <= '9' {
				digits++
			}
		}
		// 位数不够的是英文词，能当日期解释的不作号码。
		if _, err := time.Parse("20060102", string(word)); digits < locateDigits || err == nil {
			continue
		}
		out = append(out, bytes.Clone(word))
	}
	return out
}

// clean 任一号码出现在文字里就不放行。
func (v *locateScope) clean(texts ...[]byte) bool {
	for _, text := range texts {
		normal := normalText(text)
		for _, token := range v.tokens {
			if bytes.Contains(normal, token) {
				return false
			}
		}
	}
	return true
}

// revisions 同一人或同一原单的全部修订。没有要查找的号码时不读取内容。
func (v *locateScope) revisions(ctx context.Context) ([]*ent.HcmRevision, error) {
	if len(v.tokens) == 0 {
		return nil, nil
	}
	return v.tx.HcmRevision.Query().Where(r.TenantID(v.tenant), r.Or(r.CaseIDIn(v.cases...), r.SubjectKeyIn(v.subjects...))).
		Select(r.FieldPayload, r.FieldSnapshot, r.FieldDecisionReason).All(ctx)
}

// drafts 申请、草稿、退改内容和单据表单。
func (v *locateScope) drafts(ctx context.Context) (string, error) {
	rows, err := v.revisions(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if !v.clean(row.Payload) {
			return "", ErrPurgePending
		}
	}
	return v.forms(ctx)
}

// forms 办理中的单据表单。没有要查找的号码时不读取内容。
func (v *locateScope) forms(ctx context.Context) (string, error) {
	if len(v.tokens) == 0 {
		return locateAbsent, nil
	}
	rows, err := v.tx.HcmPerDocket.Query().Where(d.TenantID(v.tenant), d.CaseIDIn(v.cases...)).Select(d.FieldForm).All(ctx)
	if err != nil {
		return "", err
	}
	// 表单按原文整段查找，不依赖字段名。
	for _, row := range rows {
		if !v.clean(row.Form) {
			return "", ErrPurgePending
		}
	}
	return locateAbsent, nil
}

// snapshots 审批快照和审批意见。
func (v *locateScope) snapshots(ctx context.Context) (string, error) {
	rows, err := v.revisions(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if !v.clean(row.Snapshot, []byte(textOf(row.DecisionReason))) {
			return "", ErrPurgePending
		}
	}
	return locateAbsent, nil
}

// roster 名册上的姓名、备注和任职依据。
func (v *locateScope) roster(ctx context.Context) (string, error) {
	if len(v.tokens) == 0 {
		return locateAbsent, nil
	}
	// 人员编号和人员键任一命中都算同一人。
	people, err := v.tx.HcmPerPerson.Query().Where(p.TenantID(v.tenant), p.Or(p.IDIn(v.people...), p.PersonKeyIn(v.subjects...))).
		Select(p.FieldDisplayName, p.FieldNote).All(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range people {
		if !v.clean([]byte(row.DisplayName), []byte(textOf(row.Note))) {
			return "", ErrPurgePending
		}
	}
	return v.rosterBasis(ctx)
}

// rosterBasis 任职依据按工作段查找。
func (v *locateScope) rosterBasis(ctx context.Context) (string, error) {
	segments, err := v.tx.HcmPerSegment.Query().Where(g.TenantID(v.tenant), g.EmploymentIDIn(v.jobs...)).IDs(ctx)
	if err != nil {
		return "", err
	}
	// 依据和附带证据都要看。
	rows, err := v.tx.HcmPerBasis.Query().Where(b.TenantID(v.tenant), b.SegmentIDIn(segments...)).Select(b.FieldFacts, b.FieldEvidence).All(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		evidence, err := json.Marshal(row.Evidence)
		if err != nil || !v.clean(row.Facts, evidence) {
			return "", ErrPurgePending
		}
	}
	return locateAbsent, nil
}

// search 系统没有搜索索引和缓存表，由测试守住表清单。
func (v *locateScope) search(context.Context) (string, error) { return locateAbsent, nil }
