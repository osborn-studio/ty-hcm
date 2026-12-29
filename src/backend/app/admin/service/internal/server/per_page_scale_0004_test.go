//go:build perload

// 只在已经核实过的万人随机模式内批量建立历史原单，不生成业务写入命令。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// seedPageLoad 模板各一份，另有一张待发起稿。总规模为入职一千、异动和离职各五百。
func seedPageLoad(t *testing.T, x *formal0037) {
	seedDaily69(t, x)
	values, err := x.keys.Tenant(1).PageSampleValues()
	ensure(t, err)
	tx, err := x.db.MaintenanceSQL().BeginTx(x.ctx, nil)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	// 固定集合语句在同一事务提交，不逐单读写。
	for _, q := range []string{pageLoadRoots, pageLoadRevisions, pageLoadDocuments, pageLoadCancelled} {
		_, err = tx.ExecContext(x.ctx, q)
		ensure(t, err)
	}
	result, err := tx.ExecContext(x.ctx, pageLoadSecrets, values)
	ensure(t, err)
	n, err := result.RowsAffected()
	ensure(t, err)
	require.EqualValues(t, 1248, n)
	ensure(t, tx.Commit())
}

// pageLoadRoots 用独立编号区间对应各自的当前修订和原单。
const pageLoadRoots = `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
 SELECT 100000+n,tenant_id,book_id,'PER','load-case-'||n,company_key
 FROM hcm_per_docket CROSS JOIN generate_series(1,1996)n WHERE kind='MOVE'`

// pageLoadRevisions 按真实绑定轮换经办人，异动和离职沿用各自的表单格式。
const pageLoadRevisions = `WITH operators AS (
 SELECT owner_member AS member, owner_binding_id AS binding FROM hcm_per_docket WHERE kind='MOVE'
 UNION ALL SELECT m.id,b.id FROM hcm_person_binding b JOIN sys_memberships m ON m.user_id=b.user_id
 WHERE b.person_key ~ '^load[0-9]+$' AND b.ended_at IS NULL
), owners AS (
 SELECT o.*,row_number() OVER (ORDER BY member)-1 AS slot,count(*) OVER () AS readers,b.person_key,
 jsonb_build_object('MemberID',member,'BindingID',binding,'PersonKey',b.person_key) AS actor
 FROM operators o JOIN hcm_person_binding b ON b.id=o.binding
)
INSERT INTO hcm_revision(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,subject_key,business_date,
 version,approval_state,flow_rule_id,submitted_at,snapshot,submitter_binding_id,accept_no,decided_at)
 SELECT 100000+n,d.tenant_id,d.book_id,100000+n,1,o.member,o.binding,r.form_key,r.form_version,
 CASE WHEN n<=250 THEN '{}'::jsonb WHEN d.kind='ENTRY' THEN
 jsonb_set(jsonb_set(jsonb_set(jsonb_set(r.payload::jsonb,'{Owner}',to_jsonb(o.person_key)),
 '{Progress,Owner}',o.actor),'{Progress,Submitter}',o.actor),'{Issued,Offer}',to_jsonb(200000+n))
 ELSE jsonb_set(jsonb_set(r.payload::jsonb,'{Owner}',to_jsonb(o.person_key)),
 '{Term,employmentNo}',to_jsonb('EP'||(10000+n))) END,r.subject_key,r.business_date,
 CASE WHEN n<=250 THEN 1 ELSE r.version END,CASE WHEN n<=250 THEN 'DRAFT' ELSE r.approval_state END,
 CASE WHEN n>250 THEN r.flow_rule_id END,CASE WHEN n>250 THEN r.submitted_at END,
 -- 受理快照与本单受控引用、经办人和提交人保持一致。
 CASE WHEN n BETWEEN 251 AND 998 THEN
 jsonb_set(jsonb_set(jsonb_set(jsonb_set(r.snapshot::jsonb,'{Owner}',o.actor),'{Submitter}',o.actor),
 '{Entry,Owner}',to_jsonb(o.person_key)),'{Entry,Issued,Offer}',to_jsonb(200000+n)) END,
 CASE WHEN n BETWEEN 251 AND 998 THEN o.binding END,CASE WHEN n BETWEEN 251 AND 998 THEN 'load-'||n END,
 CASE WHEN n>250 THEN r.decided_at END
 FROM generate_series(1,1996)n JOIN owners o ON n%o.readers=o.slot
 JOIN hcm_per_docket d ON d.kind=CASE WHEN n<=998 THEN 'ENTRY' WHEN n<=1497 THEN 'MOVE' ELSE 'EXIT' END
 JOIN hcm_revision r ON r.id=d.revision_id WHERE d.stage<>'DRAFT' OR d.kind<>'ENTRY'`

// pageLoadDocuments 页面读取办理进度，历史工作使用万人样本中的真实人员和雇佣编号。
const pageLoadDocuments = `INSERT INTO hcm_per_docket(tenant_id,book_id,case_id,root_case_id,revision_id,kind,subject_key,
 person_id,employment_id,company_key,org_id,owner_member,owner_binding_id,effective_on,stage,fill_mode,fill_epoch,allowed_fields,basis_digest,form)
 SELECT r.tenant_id,r.book_id,r.case_id,r.case_id,r.id,d.kind,coalesce(p.person_key,'load-applicant-'||n),
 p.id,e.id,d.company_key,d.org_id,r.owner_member_id,r.owner_binding_id,d.effective_on,
 CASE WHEN n<=250 THEN (ARRAY['FILL','VERIFY','PENDING','ARRIVAL','CANCELLED'])[1+n%5]
 WHEN n<=998 THEN 'COMPLETED' ELSE (ARRAY['DRAFT','PENDING','APPROVED','FAILED','COMPLETED','CANCELLED'])[1+n%6] END,
 d.fill_mode,d.fill_epoch,d.allowed_fields,d.basis_digest,
 CASE WHEN d.kind='ENTRY' THEN jsonb_build_object('revision',r.id,'offer',(200000+n)::text) ||
 CASE WHEN n<=250 THEN jsonb_build_object('fields',jsonb_build_object('name',jsonb_build_object('ref',(300000+n)::text,'edition','1','source','SELF'))) ELSE '{}'::jsonb END
 ELSE d.form END
 FROM generate_series(1,1996)n JOIN hcm_revision r ON r.id=100000+n
 JOIN hcm_per_docket d ON d.kind=CASE r.form_key WHEN 'entry' THEN 'ENTRY' WHEN 'term' THEN 'MOVE' ELSE 'EXIT' END
 LEFT JOIN hcm_per_person p ON n>250 AND p.person_key='load-'||n
 LEFT JOIN hcm_per_employment e ON e.person_id=p.id
 WHERE d.stage<>'DRAFT' OR d.kind<>'ENTRY'`

// pageLoadCancelled 已取消的申请必须有释放在办的凭据，方能按原期限读取姓名。
const pageLoadCancelled = `INSERT INTO hcm_per_exclusion(tenant_id,subject_key,case_id,revision_id,kind,slot_key,company_key,closed_at)
 SELECT tenant_id,subject_key,case_id,revision_id,kind,lpad(case_id::text,64,'0'),company_key,now()
 FROM hcm_per_docket WHERE stage='CANCELLED' AND kind='ENTRY'`

// pageLoadSecrets 受控字段和用途都绑定到新原单、本人和公司，原始姓名不进入表单。
const pageLoadSecrets = `WITH added AS (
 INSERT INTO hcm_per_secret(id,tenant_id,uid,item,case_id,cipher,key_version,digest)
 SELECT CASE item WHEN 'NAME' THEN 300000 ELSE 200000 END+n,1,uid,item,100000+n,decode(cipher,'base64'),version,digest
 FROM jsonb_to_recordset($1::jsonb) AS v(n int,uid text,item text,cipher text,version int,digest text)
 RETURNING id,case_id,item
)
INSERT INTO hcm_per_retention(tenant_id,secret_id,book_id,case_id,company_key,subject_key,scope_key,from_at,state)
 SELECT d.tenant_id,a.id,d.book_id,d.case_id,d.company_key,d.subject_key,
 'entry/'||d.revision_id||'/'||lower(a.item),now(),'OPEN'
 FROM added a JOIN hcm_per_docket d ON d.case_id=a.case_id`
