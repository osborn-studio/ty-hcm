// 历史号主、当前根和同名岗位版本必须按完整作用域追溯。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// per0006HistoryOwnerFixture 原号主均为 P2，四种用途使用不同公司工号。
const per0006HistoryOwnerFixture = `[
 {"id":171,"staff_no":"C1-W-0001","proof_key":"proof-work"},
 {"id":172,"staff_no":"C1-C-0002","proof_key":"proof-company"},
 {"id":173,"staff_no":"C1-A-0003","proof_key":"proof-alias"},
 {"id":174,"staff_no":"C1-R-0004","proof_key":"proof-replaced"}
]`

// per0006HistoryUseFixture 当前根均为 P1，已替代工作主号保留独立历史值。
const per0006HistoryUseFixture = `[
 {"id":151,"employment_id":31,"owner_id":171,"role":"WORK","valid_from":"2028-02-01","valid_until":"2028-03-01","replaced_by":null},
 {"id":152,"employment_id":null,"owner_id":172,"role":"COMPANY","valid_from":"2028-02-01","valid_until":"2028-03-01","replaced_by":null},
 {"id":153,"employment_id":null,"owner_id":173,"role":"ALIAS","valid_from":"2028-01-01","valid_until":"2029-01-01","replaced_by":null},
 {"id":154,"employment_id":31,"owner_id":174,"role":"WORK","valid_from":"2028-01-01","valid_until":"2028-02-01","replaced_by":2}
]`

// per0006HistoryPostFixture 同名 P11 干扰行分别错在公司、账套、雇主、组织版本、岗位号和额度键。
const per0006HistoryPostFixture = `[
 {"id":101,"company_key":"C1","employer_key":"C1","book_id":1,"org_id":11,"org_version_id":1,"department_id":11,"position_key":"P11","position_id":11,"location_key":"W11","quota_key":"Q1","valid_from":"2028-02-01","valid_until":"2028-02-16"},
 {"id":102,"company_key":"C1","employer_key":"C1","book_id":1,"org_id":12,"org_version_id":2,"department_id":12,"position_key":"P12","position_id":12,"location_key":"W12","quota_key":"Q1","valid_from":"2028-02-16","valid_until":"2028-03-01"},
 {"id":201,"company_key":"C2","employer_key":"C1","book_id":1,"org_id":11,"org_version_id":1,"department_id":11,"position_key":"P11","position_id":11,"location_key":"W11","quota_key":"Q1","valid_from":"2028-02-01","valid_until":"2028-02-16"},
 {"id":202,"company_key":"C1","employer_key":"C1","book_id":2,"org_id":11,"org_version_id":1,"department_id":11,"position_key":"P11","position_id":11,"location_key":"W11","quota_key":"Q1","valid_from":"2028-02-01","valid_until":"2028-02-16"},
 {"id":203,"company_key":"C1","employer_key":"E2","book_id":1,"org_id":11,"org_version_id":1,"department_id":11,"position_key":"P11","position_id":11,"location_key":"W11","quota_key":"Q1","valid_from":"2028-02-01","valid_until":"2028-02-16"},
 {"id":204,"company_key":"C1","employer_key":"C1","book_id":1,"org_id":11,"org_version_id":99,"department_id":11,"position_key":"P11","position_id":99,"location_key":"W11","quota_key":"Q1","valid_from":"2028-02-01","valid_until":"2028-02-16"},
 {"id":205,"company_key":"C1","employer_key":"C1","book_id":1,"org_id":11,"org_version_id":1,"department_id":11,"position_key":"P11","position_id":11,"location_key":"W11","quota_key":"Q9","valid_from":"2028-02-01","valid_until":"2028-02-16"}
]`

// per0006HistoryOwnerInsert 以绑定 JSON 集合一次登记四个永久号主。
const per0006HistoryOwnerInsert = `INSERT INTO hcm_per_staff_owner
 (id,tenant_id,company_key,staff_no,subject_key,proof_key,revision_id)
 SELECT v.id,$1,$2,v.staff_no,$3,v.proof_key,$4 FROM jsonb_to_recordset($5::jsonb)
 AS v(id bigint,staff_no text,proof_key text)`

// per0006HistoryUseInsert 以绑定 JSON 集合一次登记现用、公司、别号及替代历史。
const per0006HistoryUseInsert = `INSERT INTO hcm_per_staff_use
 (id,tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,valid_until,origin_book_id,revision_id,replaced_by)
 SELECT v.id,$1,$2,$3,v.employment_id,v.owner_id,v.role,v.valid_from,v.valid_until,$4,$5,v.replaced_by
 FROM jsonb_to_recordset($6::jsonb) AS v(id bigint,employment_id bigint,owner_id bigint,role text,
 valid_from date,valid_until date,replaced_by bigint)`

// per0006HistoryPostInsert 以绑定 JSON 集合一次建立目标岗位及同名干扰版本。
const per0006HistoryPostInsert = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,
 position_key,position_id,location_key,quota_key,valid_from,valid_until)
 SELECT v.id,$1,$2,v.company_key,v.employer_key,v.book_id,v.org_id,v.org_version_id,v.department_id,
 v.position_key,v.position_id,v.location_key,v.quota_key,v.valid_from,v.valid_until
 FROM jsonb_to_recordset($3::jsonb) AS v(id bigint,company_key text,employer_key text,book_id bigint,
 org_id bigint,org_version_id bigint,department_id bigint,position_key text,position_id bigint,
 location_key text,quota_key text,valid_from date,valid_until date)`

// per0006HistoryProofInsert 将原签发片绑定到当期工作主号和核准修订。
const per0006HistoryProofInsert = `INSERT INTO hcm_per_slice_proof
 (tenant_id,book_id,slice_id,pay_id,use_id,revision_id,source_rows,basis_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8)`

// per0006HistoryOwnerReadback 逐字段读回用途、永久号主和合并前后人员根。
const per0006HistoryOwnerReadback = `SELECT coalesce(jsonb_agg(jsonb_build_object(
 'id',u.id,'role',u.role,'personId',u.person_id,'employmentId',u.employment_id,
 'ownerId',u.owner_id,'identifierId',u.identifier_id,'replacedBy',u.replaced_by,
 'validFrom',u.valid_from,'validUntil',u.valid_until,'originBookId',u.origin_book_id,
 'revisionId',u.revision_id,'staffNo',o.staff_no,'historicalRoot',old.person_key,
 'historicalState',old.state,'canonicalId',old.canonical_id,'currentRoot',root.person_key
 ) ORDER BY u.id),'[]'::jsonb)=$1::jsonb
 FROM hcm_per_staff_use u
 JOIN hcm_per_staff_owner o ON o.tenant_id=u.tenant_id AND o.id=u.owner_id
 JOIN hcm_per_person root ON root.tenant_id=u.tenant_id AND root.id=u.person_id
 JOIN hcm_per_person old ON old.tenant_id=o.tenant_id AND old.person_key=o.subject_key
 WHERE u.tenant_id=$2 AND u.company_key=$3 AND u.id BETWEEN $4 AND $5`

// per0006HistoryPostReadback 从原片按全部已存维度回查两段依据，排除同名干扰。
const per0006HistoryPostReadback = `SELECT coalesce(jsonb_agg(jsonb_build_object(
 'segmentId',g.id,'basisId',h.id,'postId',p.id,'companyKey',p.company_key,
 'employerKey',p.employer_key,'bookId',p.book_id,'orgId',p.org_id,
 'orgVersionId',p.org_version_id,'positionId',p.position_id,'positionKey',p.position_key,
 'locationKey',p.location_key,'quotaKey',p.quota_key,'validFrom',p.valid_from,'validUntil',p.valid_until
 ) ORDER BY g.id),'[]'::jsonb)=$1::jsonb
 AND EXISTS(SELECT 1 FROM hcm_per_segment b WHERE b.tenant_id=$2 AND b.id=$3 AND b.parent_id=$4 AND b.kind=$5)
 -- 始终以原签发片为锚点。
 FROM hcm_per_slice_proof r
 JOIN hcm_per_slice s ON s.tenant_id=r.tenant_id AND s.book_id=r.book_id AND s.id=r.slice_id
 JOIN hcm_per_staff_use u ON u.tenant_id=r.tenant_id AND u.id=r.use_id AND u.role=$6 AND u.replaced_by IS NULL
 JOIN hcm_per_employment e ON e.tenant_id=u.tenant_id AND e.id=u.employment_id AND e.person_id=u.person_id
 JOIN hcm_per_segment original ON original.tenant_id=e.tenant_id AND original.id=s.segment_id AND original.employment_id=e.id
 JOIN hcm_per_segment g ON g.tenant_id=e.tenant_id AND g.employment_id=e.id AND g.kind=$7 AND g.replaced_by IS NULL
 JOIN hcm_per_basis h ON h.tenant_id=g.tenant_id AND h.segment_id=g.id AND h.kind=$8
 AND h.object_key=g.position_key AND h.valid_from=g.valid_from AND h.valid_until=g.valid_until AND h.replaced_by IS NULL
 -- 账套、岗位版本与额度三者都须和原依据相符。
 JOIN hcm_per_post_version p ON p.tenant_id=g.tenant_id AND p.company_key=u.company_key
 AND p.employer_key=e.employer_key AND p.book_id=h.origin_book_id AND p.org_id=g.org_id
 AND p.org_version_id=h.source_version AND p.position_id=(h.facts->>'positionId')::bigint
 AND p.position_key=g.position_key AND p.location_key=g.worksite_key AND p.quota_key=g.quota_key
 AND p.valid_from=g.valid_from AND p.valid_until=g.valid_until AND p.replaced_by IS NULL
 WHERE r.tenant_id=$2 AND r.slice_id=$9 AND r.pay_id=$10 AND r.use_id=$11 AND r.basis_digest=$12
 AND r.source_rows->>'segment'=$13 AND s.segment_id=$4`

// per0006HistoryExpectedOwners 明确 P2 为原号主、P1 为合并后的当前根。
const per0006HistoryExpectedOwners = `[
 {"id":151,"role":"WORK","personId":11,"employmentId":31,"ownerId":171,"identifierId":null,"replacedBy":null,"validFrom":"2028-02-01","validUntil":"2028-03-01","originBookId":1,"revisionId":1,"staffNo":"C1-W-0001","historicalRoot":"P2","historicalState":"MERGED","canonicalId":11
,"currentRoot":"P1"},
 {"id":152,"role":"COMPANY","personId":11,"employmentId":null,"ownerId":172,"identifierId":null,"replacedBy":null,"validFrom":"2028-02-01","validUntil":"2028-03-01","originBookId":1,"revisionId":1,"staffNo":"C1-C-0002","historicalRoot":"P2","historicalState":"MERGED","canonicalId":11,"currentRoot":"P1"},
 {"id":153,"role":"ALIAS","personId":11,"employmentId":null,"ownerId":173,"identifierId":null,"replacedBy":null,"validFrom":"2028-01-01","validUntil":"2029-01-01","originBookId":1,"revisionId":1,"staffNo":"C1-A-0003","historicalRoot":"P2","historicalState":"MERGED","canonicalId":11,"currentRoot":"P1"},
 {"id":154,"role":"WORK","personId":11,"employmentId":31,"ownerId":174,"identifierId":null,"replacedBy":2,"validFrom":"2028-01-01","validUntil":"2028-02-01","originBookId":1,"revisionId":1,"staffNo":"C1-R-0004","historicalRoot":"P2","historicalState":"MERGED","canonicalId":11,"currentRoot":"P1"}
]`

// per0006HistoryExpectedPosts 只允许两个完整作用域相符的目标版本进入结果。
const per0006HistoryExpectedPosts = `[
 {"segmentId":41,"basisId":51,"postId":101,"companyKey":"C1","employerKey":"C1","bookId":1,"orgId":11,"orgVersionId":1,"positionId":11,"positionKey":"P11","locationKey":"W11","quotaKey":"Q1","validFrom":"2028-02-01","validUntil":"2028-02-16"},
 {"segmentId":42,"basisId":52,"postId":102,"companyKey":"C1","employerKey":"C1","bookId":1,"orgId":12,"orgVersionId":2,"positionId":12,"positionKey":"P12","locationKey":"W12","quotaKey":"Q1","validFrom":"2028-02-16","validUntil":"2028-03-01"}
]`

// TestPER0006OwnerTimeline 在一个实库个案中核对历史用途、同名岗位干扰及旧事实回归。
func TestPER0006OwnerTimeline(t *testing.T) {
	db := perSupportDB(t)
	seedPERAudit(t, db)
	seedPERBatches(t, db)
	seedHistoricFiles5(t, db)
	seedPER0006OwnerTimeline(t, db)
	checkPER0006OwnerUses(t, db)
	checkPER0006PostTrace(t, db)
	checkTimelineRows(t, db)
	verifyHistoricFiles5(t, db)
}

// seedPER0006OwnerTimeline 复用既有签发链并追加本卡新模型事实。
func seedPER0006OwnerTimeline(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_person SET state=$1,canonical_id=$2 WHERE tenant_id=$3 AND id=$4`, "MERGED", 11, 1, 12))
	checkOK(t, execPER0004(t, db, per0006HistoryOwnerInsert, 1, "C1", "P2", 1, per0006HistoryOwnerFixture))
	checkOK(t, execPER0004(t, db, per0006HistoryUseInsert, 1, "C1", 11, 1, 1, per0006HistoryUseFixture))
	checkOK(t, execPER0004(t, db, perInsertBasis+`($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14)`,
		52, 1, 1, 1, 42, "POSITION", "PLATFORM", "P12", 2, "A2", `{"positionId":12,"version":2}`, strings.Repeat("e", 64), "2028-02-16", "2028-03-01"))
	checkOK(t, execPER0004(t, db, per0006HistoryPostInsert, 1, 81, per0006HistoryPostFixture))
	checkOK(t, execPER0004(t, db, per0006HistoryProofInsert, 1, 1, 78, 18, 151, 1, `{"segment":41}`, strings.Repeat("d", 64)))
}

// checkPER0006OwnerUses 一次读回四种用途及其原号主、当前根。
func checkPER0006OwnerUses(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	err := db.QueryRowContext(t.Context(), per0006HistoryOwnerReadback, per0006HistoryExpectedOwners, 1, "C1", 151, 154).Scan(&ok)
	checkOK(t, err)
	// 永久号主不可被当前根覆盖。
	if !ok {
		t.Fatal("工号用途、历史号主或当前根读回不符")
	}
}

// checkPER0006PostTrace 一次核对完整作用域、跨期依据和支援父段。
func checkPER0006PostTrace(t *testing.T, db *sql.DB) {
	t.Helper()
	var ok bool
	err := db.QueryRowContext(t.Context(), per0006HistoryPostReadback, per0006HistoryExpectedPosts,
		1, 45, 41, "SECONDMENT", "WORK", "PRIMARY", "POSITION", 78, 18, 151, strings.Repeat("d", 64), "41").Scan(&ok)
	checkOK(t, err)
	// 同名岗位不得造成错配或多行。
	if !ok {
		t.Fatal("同名岗位干扰未排除或历史追溯链不完整")
	}
}
