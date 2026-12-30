// 同一文件逐人核对时，以已核人组的原单、独立决定和证件归属区分批内同名与新增旧档。
package data

import (
	"encoding/json"
	"maps"
	"slices"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// openingPeerFile 受理时从完整原表生成，客户端无法单独指定姓名组或归属。
type openingPeerFile struct {
	Batch     string // 同一次整表预检凭据
	NameGroup int    // 同名组首行
	Person    int64  // 提交时是否为现档
}

// openingPeers 只在逐人决定时核验同一核对人先前已办的行，提交派发不删候选。
func (c OpeningNameCall) openingPeers(rows []perstore.Candidate, q CandidateQuery) ([]perstore.Candidate, []string, error) {
	var file openingPeerFile
	if c.CheckBinding <= 0 || len(rows) == 0 || json.Unmarshal(c.Docket.Form, &file) != nil || file.Batch == "" || file.NameGroup < 2 {
		return rows, nil, nil
	}
	// 只有本次文件独立新建的同名异证根才可按批内逐人核对处理。
	people := map[string]int64{}
	for _, row := range rows {
		if !row.Strong && row.ID == row.Root && row.Person == row.Owner {
			people[row.Owner] = row.ID
		}
	}
	verified, err := c.approvedPeers(file, people, q)
	if err != nil {
		return nil, nil, err
	}
	other, peers := splitOpeningPeers(rows, verified)
	return other, peers, nil
}

// approvedPeers 先查同一实名经办、同一文件及姓名组，再用同一核对人的独立签署筛选。
func (c OpeningNameCall) approvedPeers(file openingPeerFile, people map[string]int64, q CandidateQuery) (map[int64]bool, error) {
	doc := c.Docket
	docs, err := c.Tx.HcmPerDocket.Query().Where(d.TenantID(doc.TenantID), d.BookID(doc.BookID), d.Kind("REVIEW"),
		d.OwnerBindingID(doc.OwnerBindingID), d.SubjectKeyIn(slices.Sorted(maps.Keys(people))...)).All(c.Context)
	if err != nil {
		return nil, err
	}
	revisions := map[int64]int64{}
	for _, v := range docs {
		var prev openingPeerFile
		if json.Unmarshal(v.Form, &prev) == nil && prev.Person == 0 && prev.Batch == file.Batch && prev.NameGroup == file.NameGroup {
			revisions[v.RevisionID] = people[v.SubjectKey]
		}
	}
	return c.signedPeers(revisions, q)
}

// signedPeers 同一修订必须同时有核准证据及未被替换的在职名单证件标记。
func (c OpeningNameCall) signedPeers(revisions map[int64]int64, q CandidateQuery) (map[int64]bool, error) {
	doc := c.Docket
	var signed []int64
	err := c.Tx.HcmPerReview.Query().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.Kind("REVIEW"), r.State("APPROVED"),
		r.CheckBindingID(c.CheckBinding), r.ProofIDNotNil(), r.RevisionIDIn(slices.Sorted(maps.Keys(revisions))...)).Select(r.FieldRevisionID).Scan(c.Context, &signed)
	if err != nil {
		return nil, err
	}
	// 核准标记必须与本人、账套、修订逐一对应，不能挪用过期标记。
	ids, err := c.Tx.HcmPerIdentifier.Query().Where(id.TenantID(doc.TenantID), id.OriginBookID(doc.BookID), id.Kind("VERIFIED"),
		id.SourceKey("opening"), id.RevisionIDIn(signed...), id.ReplacedByIsNil(), id.ValueKeyNEQ(q.Marker),
		id.ValidFromLTE(c.At), id.Or(id.ValidUntilIsNil(), id.ValidUntilGT(c.At))).All(c.Context)
	if err != nil {
		return nil, err
	}
	verified := map[int64]bool{}
	for _, v := range ids {
		if revisions[v.RevisionID] == v.PersonID && v.ProofRef != "" {
			verified[v.PersonID] = true
		}
	}
	return verified, nil
}

// splitOpeningPeers 已核同批人员仍参与本人回避，其他候选继续按原代逐一验结论。
func splitOpeningPeers(rows []perstore.Candidate, verified map[int64]bool) ([]perstore.Candidate, []string) {
	var peers []string
	other := rows[:0]
	for _, row := range rows {
		if verified[row.ID] {
			peers = append(peers, row.Owner)
		} else {
			other = append(other, row)
		}
	}
	return other, peers
}
