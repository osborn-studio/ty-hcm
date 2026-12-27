// 兼容期只读回查原月件与 0038 已登记的日覆盖。没有凭据的日期不能从邻日或原回执推断。
package migrations

// legacyGaps8 两种既有月键按自然月核对。没有合法期间或同一来源存在多份月件时停切换。
const legacyGaps8 = `WITH old AS (
 SELECT h.*,CASE WHEN h.period_key ~ '^[0-9]{4}-?(0[1-9]|1[0-2])$' AND left(h.period_key,4)<>'0000'
 THEN make_date(left(h.period_key,4)::int,right(h.period_key,2)::int,1) END AS first_day,
 count(*) OVER (PARTITION BY h.book_id,h.employment_id,h.kind,h.source_item,replace(h.period_key,'-','')) AS copies
 FROM hcm_per_handoff h WHERE h.tenant_id=$1 AND h.format_code='LEGACY'
)
SELECT count(*) FROM old h WHERE h.state<>'CONFIRMED' OR h.receipt_ref IS NULL OR btrim(h.receipt_ref)=''
 OR h.first_day IS NULL OR h.copies<>1 OR h.next_check_at IS NOT NULL
 OR EXISTS (SELECT FROM generate_series(h.first_day::timestamp,h.first_day+interval '1 month' - interval '1 day',
 interval '1 day') AS days(day) WHERE NOT (` + legacyCoverage8 + `))`

// legacyCoverage8 一天只能有一份现行结论。逐项追到同人同公司、原工作、原修订与来源行。
const legacyCoverage8 = `SELECT count(*)=1 AND bool_and((` + legacyProof8 + `) IS TRUE)
 FROM hcm_per_employment w JOIN hcm_per_person p ON (p.tenant_id,p.id)=(w.tenant_id,w.person_id)
 JOIN hcm_per_followup f ON (f.tenant_id,f.book_id,f.employment_id)=(w.tenant_id,w.origin_book_id,w.id)
 LEFT JOIN hcm_per_handoff a ON (a.tenant_id,a.book_id,a.followup_id)=(f.tenant_id,f.book_id,f.id)
 LEFT JOIN hcm_per_delivery d ON (d.tenant_id,d.book_id,d.followup_id)=(f.tenant_id,f.book_id,f.id) AND d.kind='HANDOFF'
 LEFT JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.followup_id)=(f.tenant_id,f.book_id,f.id) AND e.proof_kind='REGISTER'
 LEFT JOIN sys_memberships m ON (m.tenant_id,m.id)=(e.tenant_id,e.member_id)
 LEFT JOIN hcm_person_binding b ON (b.user_id,b.id)=(m.user_id,e.binding_id)
 LEFT JOIN hcm_command c ON (c.tenant_id,c.book_id,c.id)=(e.tenant_id,e.book_id,e.command_id)
 WHERE (w.tenant_id,w.origin_book_id,w.id)=(h.tenant_id,h.book_id,h.employment_id)
 AND f.origin_line_key=h.source_item AND f.superseded_at IS NULL AND f.from_day=days.day::date
 AND CASE f.kind WHEN 'PAY' THEN 'SETTLEMENT' ELSE f.kind END=h.kind`

// legacyProof8 登记时的差额必须已按原指令办结。只承接、待查、错版、缺实证均不足以认定已结。
const legacyProof8 = `f.status='CLOSED' AND f.closed_at IS NOT NULL AND f.routing='WORK'
 AND f.kind IN ('ATTENDANCE','PAY','DISPUTE','HANDOFF','ACCESS','CUSTOM','PAID')
 AND f.revision_id=h.revision_id AND f.company_key=w.employer_key AND f.subject_key=p.person_key
 AND f.episode_key=coalesce(w.episode_key,'WORK.'||w.id) AND f.until_day=f.from_day+1
 AND (a.id,a.revision_id,a.employment_id,a.kind)=(f.handoff_id,h.revision_id,h.employment_id,h.kind)
 AND a.format_code='PER_DAY' AND a.period_key=to_char(days.day,'"D"YYYYMMDD') AND a.state='CONFIRMED'
 AND a.source_item='FR7.'||f.id AND a.instruction_key='PF7.'||f.id AND a.payload_ref<>h.payload_ref
 AND d.state='SUCCESS' AND d.lease_until IS NULL AND d.instruction_key=a.instruction_key AND d.revision_id=h.revision_id
 AND d.receipt_ref=a.receipt_ref AND btrim(d.receipt_key)<>'' AND btrim(d.target_ref)<>''
 -- 同一受理命令、核实人、原登记和投递摘要，禁止套用其他日证据。
 AND c.actor_key=e.actor_key AND b.person_key=e.actor_key AND c.outcome='COMPLETED'
 AND (e.revision_id,e.command_id,e.edition,e.event_key,e.proof_key,e.digest)=
 (h.revision_id,d.command_id,f.edition,a.instruction_key,a.instruction_key,d.payload_digest)
 AND e.digest ~ '^[0-9a-f]{64}$' AND ` + legacyBasis8

// legacyBasis8 逐字段重建原日登记，未识别的结构和无核实凭据的差额不作为切换依据。
const legacyBasis8 = `length(btrim(e.basis#>>'{legacy,proof}')) BETWEEN 1 AND 128
 AND e.basis=jsonb_build_object('source',a.source_item,'instruction',a.instruction_key,'item',f.item_key,
 'day',a.period_key,'edition',f.edition,'legacy',jsonb_build_object('handoff',h.id,'receipt',h.receipt_ref,
 'proof',e.basis#>>'{legacy,proof}','state','OPEN','difference',a.payload_ref),'change',NULL,'proof',f.proof_ref,
 'target',d.target_ref,'revision',h.revision_id,'work',h.employment_id,'arrival',coalesce(f.arrival_id,0))`
