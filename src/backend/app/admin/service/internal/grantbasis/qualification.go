// 存量核对和实时决策使用同一原件身份与工作时段判定。o 是调用方建立的原授权投影。
package grantbasis

// FirstAdmin 仅放行带初始化、开账或恢复审批记录的未绑定管理分配。
const FirstAdmin = `(o.kind='ASSIGNMENT' AND o.binding_id IS NULL AND EXISTS (
 SELECT FROM hcm_event ev JOIN hcm_member_scope s ON (s.tenant_id,s.book_id,s.assignment_id)=(o.tenant_id,o.book_id,o.id)
 JOIN hcm_grant g ON (g.tenant_id,g.book_id,g.id)=(s.tenant_id,s.book_id,s.grant_id)
 WHERE (ev.tenant_id,ev.book_id)=(o.tenant_id,o.book_id) AND ev.outcome='COMPLETED'
 AND g.rule_key='hcm:platform:manage' AND g.effect='ALLOW' AND s.scope_kind='BOOK' AND s.scope_key=o.book_id::text
 AND ((ev.event_code IN ('ADMIN_INITIALIZED','BOOK_OPENED') AND ev.details#>>'{assignment,id}'=o.id::text
   AND ev.details#>>'{scope,id}'=s.id::text AND btrim(ev.details->>'evidence')<>'')
 OR (ev.event_code='ADMIN_RECOVERED' AND ev.details->>'assignmentId'=o.id::text
   AND ev.details->>'scopeId'=s.id::text AND btrim(ev.details->>'approvalDigest')<>''))))`

// Qualified 核实原账套、当事人、授权类别、绑定和实际可用期间，不接受同号异表。
const Qualified = basisIdentity + ` AND ((b.state='INDEPENDENT' AND b.source_key=o.kind AND b.access_link_id IS NULL)
 OR (b.state='WORK' AND ` + working + `)))`

// qualifiedWork 兼容期逾期人员仅能沿用另一份仍有效且可追溯的工作授权。
const qualifiedWork = basisIdentity + " AND b.state='WORK' AND " + working + ")"

// basisIdentity 同一原件、绑定、凭据和有效期间是所有来源的共同前提。
const basisIdentity = `EXISTS (
 SELECT FROM hcm_per_grant_basis b JOIN hcm_person_binding a ON a.id=b.binding_id
 JOIN sys_memberships m ON (m.tenant_id,m.user_id,m.id)=(o.tenant_id,a.user_id,o.member_id)
 WHERE (b.tenant_id,b.book_id,b.grant_row_id,b.binding_id)=(o.tenant_id,o.book_id,o.id,o.binding_id)
 AND a.bound_at<=b.start_at AND (a.ended_at IS NULL OR a.ended_at>o.at)
 AND b.start_at<=o.at AND (b.end_at IS NULL OR b.end_at>o.at) AND btrim(b.proof_ref)<>'' AND b.kind=b.state`

// working 当前来源必须同人、同一授予命令且有工作；最后工作日仍在册，已实际停权或属地已过最后工作日才不可用，
// 不等待清退任务自动收回。
const working = `EXISTS (
 SELECT FROM hcm_per_access_link l
 JOIN hcm_command c ON (c.tenant_id,c.book_id,c.id)=(l.tenant_id,l.book_id,l.command_id)
 JOIN hcm_per_employment j ON (j.tenant_id,j.id)=(l.tenant_id,l.employment_id)
 JOIN hcm_per_person p ON (p.tenant_id,p.id,p.person_key)=(j.tenant_id,j.person_id,a.person_key)
 JOIN hcm_book z ON (z.tenant_id,z.id)=(j.tenant_id,j.origin_book_id)
 WHERE (l.tenant_id,l.book_id,l.grant_row_id,l.kind,l.id)=(o.tenant_id,o.book_id,o.id,o.kind,b.access_link_id)
 AND b.source_key IN (l.kind,l.kind||'.'||l.employment_id::text) AND l.proof_ref=b.proof_ref
 AND (l.ended_at IS NULL OR l.ended_at>o.at) AND p.state='ACTIVE' AND p.canonical_id IS NULL AND btrim(j.relation_proof)<>''
 AND daterange(j.valid_from,j.valid_until,'[)') @> (o.at AT TIME ZONE z.time_zone)::date
 AND NOT EXISTS (SELECT FROM hcm_per_exit_current x WHERE (x.tenant_id,x.employment_id)=(j.tenant_id,j.id)
  AND x.closed_at IS NULL AND (x.cut_at<=o.at OR x.last_day<(o.at AT TIME ZONE z.time_zone)::date)))`
