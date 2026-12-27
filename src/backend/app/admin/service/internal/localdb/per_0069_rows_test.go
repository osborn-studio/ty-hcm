//go:build perload

// 0069 合成数据均从正整数序列产生，业务日固定为 2028-02-29。
package localdb

// statement69 仅用于本包测试的固定合成语句。
type statement69 struct {
	text string // 不包含外部文本
	args []any  // 人数、店数和段数
}

// queries 先装配原单，再写雇佣和连续主职，最后生成与导入表相同的合成预发号。
func (s scale69) queries() []statement69 {
	p := []any{s.people}
	return []statement69{
		{base69, nil}, {shops69, []any{s.stores}}, {org69, []any{s.stores}},
		{cases69, p}, {revisions69, p}, {people69, p}, {ids69, p},
		{work69, p}, {terms69, p}, {segments69, []any{s.people, s.stores, s.spans}},
		{registrations69, []any{s.hires}},
	}
}

// base69 仅合成经办人、账套和规则，不生成登录凭据。
const base69 = `
INSERT INTO hcm_tenant_guard(tenant_id) VALUES (1);
INSERT INTO hcm_book(id,tenant_id,code,name,time_zone,status) VALUES(1,1,'SYN','合成账套','Asia/Shanghai','ENABLED');
INSERT INTO sys_users(id,tenant_id,username,status) VALUES(1,1,'synthetic-0069','DISABLED');
INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(1,1,1);
INSERT INTO hcm_account_epoch(user_id) VALUES(1);
INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
VALUES (1,1,'SYN-OP','SYN-PROOF','2026-01-01 00:00Z');
INSERT INTO hcm_flow_rule(id,tenant_id,book_id,valid_from,valid_until,rule_key,company_key,
 business_code,form_key,scope_spec,nodes,published_by,published_at)
VALUES(1,1,1,'2026-01-01','2030-01-01','SYN-RULE','SYN-CO','PER','entry','{}','[{}]',1,'2026-01-01 00:00Z');`

// shops69 按店号直接生成独立门店。
const shops69 = `INSERT INTO sys_org_units(id,tenant_id,name,code)
SELECT 4000+i,1,'合成店'||i,'SYN-'||i FROM generate_series(1,$1::int) i`

// org69 保留组织业务日和当地时区。
const org69 = `INSERT INTO hcm_org_version
(tenant_id,org_id,kind,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence)
SELECT 1,4000+i,'STORE','合成店'||i,'SYN-'||i,'ON','2026-01-01','2025-12-31 16:00Z','SYN-ORG-'||i,1,'approved'
FROM generate_series(1,$1::int) i`

// cases69 每人独立的来源单与修订，延迟引用在提交时核实。
const cases69 = `INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key)
SELECT i,1,1,'PER','SYN-OBJ-'||i,'SYN-CO' FROM generate_series(1,$1::int) i`

// revisions69 仅合成原单表的核准状态，不执行真实审批。
const revisions69 = `INSERT INTO hcm_revision
(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,
 subject_key,business_date,approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no,decided_at)
SELECT i,1,1,i,1,1,1,'entry','v1','{}','SYN-P-'||i,date '2028-02-29'-400,'APPROVED','2026-01-02 00:00Z',
 '{"synthetic":true}',1,1,'SYN-N-'||i,'2026-01-03 00:00Z' FROM generate_series(1,$1::int) i`

// people69 人员号和导入新人号分属不同范围。
const people69 = `INSERT INTO hcm_per_person
(id,tenant_id,origin_book_id,revision_id,person_key,person_no,display_name,state,proof_ref)
SELECT i,1,1,i,'SYN-P-'||i,'P'||(10000+i),'合成员工'||i,'ACTIVE','SYN-REF-'||i
FROM generate_series(1,$1::int) i`

// ids69 独立公司工号均保留前导零。
const ids69 = `INSERT INTO hcm_per_identifier
(tenant_id,origin_book_id,revision_id,person_id,kind,namespace,source_key,value_key,proof_ref,valid_from)
SELECT 1,1,i,i,'STAFF','SYN-CO','staff',lpad(i::text,8,'0'),'SYN-ID-'||i,date '2028-02-29'-400
FROM generate_series(1,$1::int) i`

// work69 对应四段历史和一段当前主职。
const work69 = `INSERT INTO hcm_per_employment
(id,tenant_id,origin_book_id,revision_id,employment_no,person_id,employer_key,relation_kind,relation_proof,last_event_id,valid_from,hired_on)
SELECT i,1,1,i,'SYN-E-'||i,i,'SYN-CO','LABOR','SYN-REL-'||i,i,date '2028-02-29'-400,date '2028-02-29'-400
FROM generate_series(1,$1::int) i`

// terms69 在测量日内每人一份正式状态。
const terms69 = `INSERT INTO hcm_per_term(tenant_id,origin_book_id,revision_id,employment_id,axis,value_key,proof_ref,valid_from)
SELECT 1,1,i,i,'STATUS','REGULAR','SYN-STATE-'||i,date '2028-02-29'-400 FROM generate_series(1,$1::int) i`

// segments69 每人五段首尾相接，当日只留一段有效。各门店分配相同人数。
const segments69 = `INSERT INTO hcm_per_segment
(tenant_id,origin_book_id,revision_id,segment_no,employment_id,kind,org_id,worksite_key,site_zone,
 position_key,share_key,fte,quota_key,occupancy_key,pay_group,payor_key,currency,proof_ref,valid_from,valid_until)
SELECT 1,1,i,'SYN-S-'||i||'-'||j,i,'PRIMARY',4001+(i-1)%$2::int,'SYN-'||(1+(i-1)%$2::int),
 'Asia/Shanghai','SYN-POST','SYN-MAIN','1','SYN-Q-'||i,'SYN-O-'||i||'-'||j,
 'SYN-PAY','SYN-CO','CNY','SYN-SEG-'||i||'-'||j,date '2028-02-29'-($3::int-j)*100,
 CASE WHEN j<$3::int THEN date '2028-02-29'-($3::int-j-1)*100 END
FROM generate_series(1,$1::int) i CROSS JOIN generate_series(1,$3::int) j`

// registrations69 新人表使用预发号，无正式账号、真实员工或已收单据。
const registrations69 = `INSERT INTO hcm_per_registration
(tenant_id,reg_key,subject_key,issue_book_id,issuer_member,scope_digest,state)
SELECT 1,lpad(i::text,10,'0'),'SYN-HIRE-'||i,1,1,repeat('a',64),'ISSUED'
FROM generate_series(1,$1::int) i`
