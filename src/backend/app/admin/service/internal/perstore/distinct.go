// 同名异人只能凭独立、完整且仍有效的核准分别建档。
package perstore

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// distinctReview 以平面字符串固定办理范围、原件和唯一候选版本。
type distinctReview struct {
	Book             string `json:"bookId"`           // 办理账套
	Store            string `json:"store"`            // 办理门店
	Company          string `json:"company"`          // 新公司
	Source           string `json:"sourceKey"`        // 原始行键
	SourceVersion    string `json:"sourceVersion"`    // 原始核准版本
	FileDigest       string `json:"fileDigest"`       // 完整原件摘要
	Reviewer         string `json:"reviewer"`         // 独立复核人
	Decision         string `json:"decision"`         // 异人决定
	CandidateKey     string `json:"candidateKey"`     // 唯一候选人员键
	CandidateVersion string `json:"candidateVersion"` // 候选并发版本
}

// distinctAllowed 仅核准唯一同名弱候选，不返回或合并该候选。
func (s sourceSnapshot) distinctAllowed(ctx context.Context, db *ent.Client, h matches) error {
	if !s.distinctMatch(h) {
		return roles.ErrConflict
	}
	review, err := s.reviewPolicy(ctx, db)
	if err != nil {
		return err
	}
	candidate := h.people[0]
	// 批准范围、独立性和候选版本必须同时精确一致。
	if !s.reviewScope(review) || !review.candidate(candidate) {
		return roles.ErrConflict
	}
	return s.distinctOrigin(ctx, db, candidate)
}

// reviewPolicy 重新读取唯一有效批准，并验证独立引用和来源版本。
func (s sourceSnapshot) reviewPolicy(ctx context.Context, db *ent.Client) (distinctReview, error) {
	var review distinctReview
	row, err := s.policy(ctx, db, "APPROVAL", "distinct-"+s.Key)
	if err != nil {
		return review, reviewError(err)
	}
	// 受控批准摘要由 policy 核验，此处再检查独立性及正文。
	if decode(row.Spec, &review) != nil || row.ApprovalRef == "" || row.ApprovalRef == s.proof || row.RevisionNo != s.Version {
		return distinctReview{}, roles.ErrConflict
	}
	return review, nil
}

// reviewError 缺失、失效或多份批准都属于封闭的业务冲突。
func reviewError(err error) error {
	if ent.IsNotFound(err) || ent.IsNotSingular(err) || errors.Is(err, roles.ErrNotFound) {
		return roles.ErrConflict
	}
	return err
}

// distinctMatch 排除强命中、历史号、永久号、多候选和其他查重分型。
func (s sourceSnapshot) distinctMatch(h matches) bool {
	return h.outcome == "CANDIDATES" && len(h.identifiers) == 0 && len(h.people) == 1 &&
		s.row.PersonNo == "" && s.row.StaffNo == "" && s.distinctCandidate(h.people[0])
}

// distinctCandidate 候选人必须属于本企业原账套且尚未归并。
func (s sourceSnapshot) distinctCandidate(candidate *ent.HcmPerPerson) bool {
	return candidate.TenantID == s.Tenant && candidate.OriginBookID == s.Book && candidate.DisplayName == s.row.Name &&
		candidate.State == "ACTIVE" && candidate.CanonicalID == nil
}

// reviewScope 逐字段绑定新来源的完整办理范围及独立复核人。
func (s sourceSnapshot) reviewScope(review distinctReview) bool {
	version := strconv.FormatInt(s.Version, 10)
	return review.Book == strconv.FormatInt(s.Book, 10) && review.Store == s.Store && review.Company == s.scope.Company &&
		review.Source == s.Key && review.SourceVersion == version && review.FileDigest == s.scope.FileDigest &&
		review.Decision == "DISTINCT" && keys(review.Reviewer) && review.Reviewer != s.scope.Owner
}

// candidate 候选键和十进制版本不得指向其他同名人员。
func (r distinctReview) candidate(person *ent.HcmPerPerson) bool {
	return r.CandidateKey != "" && r.CandidateKey == person.PersonKey && r.CandidateVersion == strconv.FormatInt(person.Version, 10)
}

// distinctOrigin 核对候选人的已批准建档修订和实际受控核验标识。
func (s sourceSnapshot) distinctOrigin(ctx context.Context, db *ent.Client, candidate *ent.HcmPerPerson) error {
	r, err := db.HcmRevision.Query().Where(hcmrevision.TenantID(s.Tenant), hcmrevision.BookID(s.Book),
		hcmrevision.ID(candidate.RevisionID), hcmrevision.FormKey("entry"), hcmrevision.ApprovalState("APPROVED")).Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	// 候选来源必须与本次办理门店一致。
	var snap map[string]json.RawMessage
	if json.Unmarshal(r.Snapshot, &snap) != nil || !sameText(snap["store"], s.Store) {
		return roles.ErrConflict
	}
	return s.distinctIdentifiers(ctx, db, candidate.ID)
}

// distinctIdentifiers 一次读取候选人的有效受控标识，不在循环中查询。
func (s sourceSnapshot) distinctIdentifiers(ctx context.Context, db *ent.Client, personID int64) error {
	rows, err := db.HcmPerIdentifier.Query().Where(id.TenantID(s.Tenant), id.PersonID(personID), id.Kind("VERIFIED"),
		id.Namespace(s.row.DocumentType), id.SourceKey("verify"), id.ReplacedByIsNil(), activeID(s.Day)).All(ctx)
	if err != nil {
		return err
	}
	// 必须确有同证件域的受控标识，且值明确不同。
	if !controlledDistinct(rows, s.row.Verified) {
		return roles.ErrConflict
	}
	return nil
}

// controlledDistinct 拒绝空标识、相同证件值和无核准依据的归属。
func controlledDistinct(rows []*ent.HcmPerIdentifier, verified string) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if row.ValueKey == verified || !digestText.MatchString(row.ValueKey) || row.ProofRef == "" {
			return false
		}
	}
	return true
}
