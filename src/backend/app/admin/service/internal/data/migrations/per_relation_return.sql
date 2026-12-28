-- 只认同一张类型变更单的独立终审。原件及送审快照不因后续核算而改写。
CREATE OR REPLACE FUNCTION per_relation_return(src hcm_per_seat, e hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $allowed$
 WITH approved AS (
  SELECT r.*,r.snapshot->'entry' AS entry,e.basis->(src.id::text) AS item
  FROM hcm_revision r WHERE (r.tenant_id,r.book_id,r.id)=(e.tenant_id,e.book_id,e.revision_id)
 )
 SELECT EXISTS (
 SELECT FROM approved r
 JOIN hcm_per_docket d ON (d.tenant_id,d.book_id,d.case_id,d.revision_id)=(r.tenant_id,r.book_id,r.case_id,r.id)
 JOIN hcm_per_segment s ON (s.tenant_id,s.origin_book_id,s.id,s.employment_id)=(r.tenant_id,r.book_id,src.segment_id,d.employment_id)
 JOIN hcm_per_employment j ON (j.tenant_id,j.id,j.employer_key)=(s.tenant_id,s.employment_id,d.company_key)
 JOIN hcm_per_secret k ON (k.tenant_id,k.person_id,k.id,k.item)=(j.tenant_id,j.person_id,s.exempt_ref,'EXEMPT_REASON')
 JOIN hcm_per_term t ON (t.tenant_id,t.origin_book_id,t.revision_id,t.employment_id)=(r.tenant_id,r.book_id,r.id,j.id)
 JOIN hcm_per_effect f ON (f.tenant_id,f.book_id,f.revision_id)=(r.tenant_id,r.book_id,r.id)
 JOIN hcm_book b ON (b.tenant_id,b.id)=(r.tenant_id,r.book_id)
 JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=(r.tenant_id,r.book_id,r.id,e.command_id)
 WHERE src.state='USED' AND s.kind='PART_TIME' AND s.seat_exempt AND s.replaced_by IS NULL
   AND (src.segment_no,src.quota_key,src.occupancy_key,src.share_key)=(s.segment_no,s.quota_key,s.occupancy_key,s.share_key)
   AND (ch.object_kind,ch.object_id,ch.object_version)=('SEGMENT',s.id,s.version)
   AND ch.before_ref=format('SEGMENT:%s:%s',s.id,s.version-1) AND ch.after_ref=format('SEGMENT:%s:%s',s.id,s.version)
   AND r.item=jsonb_build_object('before',per_seat_image(src,src.version-1),'after','{}'::jsonb,
       'removed',per_seat_days(datemultirange(daterange(src.valid_from,src.valid_until,'[)'))),
       'segment',s.segment_no,'position',s.position_key,'employment',j.id::text,'postVersion',(s.version-1)::text)
   -- 核准期间和工作均取自本单，不按今天的在职名单推测。
   AND f.source_kind='RELATION' AND t.axis='RELATION' AND t.value_key='LABOR'
   AND t.valid_from=r.business_date AND s.valid_until<=(f.applied_at AT TIME ZONE b.time_zone)::date
   AND daterange(t.valid_from,t.valid_until,'[)') @> daterange(s.valid_from,s.valid_until,'[)')
   AND daterange(s.valid_from,s.valid_until,'[)') @> daterange(src.valid_from,src.valid_until,'[)')
   AND r.entry->'Term' @> jsonb_build_object('axis','RELATION','value','LABOR','employmentNo',j.employment_no,
       'company',j.employer_key,'effectiveOn',t.valid_from,'bookId',r.book_id::text)
   AND r.entry->'RelationExempt' @> jsonb_build_object('Ref',s.exempt_ref,'Segments',jsonb_build_array(s.segment_no))
   AND r.entry->'RelationRanges' @> jsonb_build_array(jsonb_build_object('Segment',s.segment_no,'Store',s.org_id::text,
       'Period',jsonb_build_object('from',s.valid_from,'until',s.valid_until)))
   AND EXISTS (
    SELECT FROM hcm_per_involvement a JOIN hcm_per_evidence v
     ON (v.tenant_id,v.book_id,v.revision_id,v.command_id,v.actor_key)=(a.tenant_id,a.book_id,a.revision_id,a.command_id,a.actor_key)
    WHERE (a.tenant_id,a.book_id,a.case_id,a.revision_id,a.role_code)=(r.tenant_id,r.book_id,r.case_id,r.id,'APPROVER')
     AND v.event_key='APPROVE' AND a.binding_id<>r.submitter_binding_id
     AND NOT EXISTS (SELECT FROM hcm_per_involvement h WHERE h.tenant_id=a.tenant_id AND h.root_case_id=a.root_case_id
      AND h.role_code IN ('HANDLER','TAKEOVER','SUBMITTER') AND ARRAY[h.role_person_key,h.actor_key,h.principal_key]
          && ARRAY[a.actor_key,a.principal_key,a.role_person_key]))
 )
$allowed$;

-- 只有本次生效事务可以使用零后像。重装后新增的期间锁不追溯否定已核准的事实。
CREATE OR REPLACE FUNCTION per_relation_return_open(src hcm_per_seat, e hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $open$
 SELECT EXISTS (
 SELECT FROM hcm_per_effect f JOIN hcm_per_docket d
 ON (d.tenant_id,d.book_id,d.revision_id)=(f.tenant_id,f.book_id,f.revision_id)
 JOIN hcm_per_term t ON (t.tenant_id,t.origin_book_id,t.revision_id)=(f.tenant_id,f.book_id,f.revision_id)
 JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(src.tenant_id,src.segment_id)
 WHERE (f.tenant_id,f.book_id,f.revision_id)=(e.tenant_id,e.book_id,e.revision_id)
  AND f.xmin=pg_current_xact_id()::xid AND s.xmin=f.xmin AND t.xmin=f.xmin
  AND NOT EXISTS (SELECT FROM hcm_per_period_lock l WHERE (l.tenant_id,l.book_id,l.company_key)=(d.tenant_id,d.book_id,d.company_key)
   AND l.business_code NOT IN ('ENTRY','EXIT','TRANSFER') AND l.activated_at<=f.applied_at
   AND (l.revoked_at IS NULL OR l.revoked_at>f.applied_at)
   AND daterange(l.valid_from,l.valid_until,'[)') && daterange(t.valid_from,t.valid_until,'[)'))
 )
$open$;

-- 保留原多来源更正校验，只有零后像改走独立类型变更核验。
CREATE OR REPLACE FUNCTION per_seat_authority(src hcm_per_seat)
RETURNS hcm_per_evidence LANGUAGE sql VOLATILE AS $approval$
 SELECT e.* FROM hcm_revision orig
 JOIN hcm_case parent ON (parent.tenant_id,parent.book_id,parent.id)=(orig.tenant_id,orig.book_id,orig.case_id)
 JOIN hcm_case c ON (c.tenant_id,c.book_id)=(orig.tenant_id,orig.book_id)
 JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.case_id,r.revision_no)=(c.tenant_id,c.book_id,c.id,c.current_no)
 -- 同一修订必须已有最终回执，冻结快照逐项等于本命令证据。
 JOIN hcm_execution x ON (x.tenant_id,x.book_id,x.revision_id)=(r.tenant_id,r.book_id,r.id)
 JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.revision_id)=(r.tenant_id,r.book_id,r.id)
 WHERE (orig.tenant_id,orig.book_id,orig.id)=(src.tenant_id,src.origin_book_id,src.revision_id)
   AND c.business_code='PER' AND parent.business_code='PER' AND parent.company_key=c.company_key
   AND r.id=src.superseded_by AND r.approval_state='APPROVED' AND x.state='APPLIED'
   AND e.event_key='SEAT_REPLACE' AND e.edition=1 AND jsonb_typeof(e.basis)='object'
   AND e.basis=r.snapshot->'seatReplacements'
   AND CASE WHEN e.basis->(src.id::text)->'after'='{}'::jsonb
    THEN c.correction_of_id IS NULL AND per_relation_return(src,e)
    ELSE (c.correction_of_id=orig.case_id OR EXISTS (
    SELECT FROM hcm_per_seat anchor
    JOIN hcm_revision a ON (a.tenant_id,a.book_id,a.id)=(anchor.tenant_id,anchor.origin_book_id,anchor.revision_id)
    JOIN hcm_per_segment s ON (s.tenant_id,s.origin_book_id,s.id)=(anchor.tenant_id,anchor.origin_book_id,anchor.segment_id)
    JOIN hcm_per_segment extra ON (extra.tenant_id,extra.origin_book_id,extra.id)=(src.tenant_id,src.origin_book_id,src.segment_id)
    WHERE (anchor.tenant_id,anchor.origin_book_id,anchor.superseded_by,a.case_id)=
      (src.tenant_id,src.origin_book_id,r.id,c.correction_of_id)
     AND extra.employment_id=s.employment_id AND e.basis ? anchor.id::text AND e.basis ? src.id::text
    FOR SHARE OF anchor,a,s,extra)) END
   AND per_recut_facts(src,e)
 FOR SHARE OF orig,parent,c,r,x,e
$approval$;

CREATE OR REPLACE FUNCTION per_seat_slices(src hcm_per_seat, item jsonb)
RETURNS boolean LANGUAGE sql STABLE AS $slices$
 WITH pieces AS (
  SELECT u AS seat,daterange(u.valid_from,u.valid_until,'[)') AS span,
    lag(daterange(u.valid_from,u.valid_until,'[)')) OVER (ORDER BY u.valid_from,u.id) AS previous
  FROM hcm_per_seat u JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(u.tenant_id,u.segment_id)
  JOIN hcm_per_segment old_seg ON (old_seg.tenant_id,old_seg.id)=(src.tenant_id,src.segment_id)
  WHERE u.tenant_id=src.tenant_id AND u.revision_id=src.superseded_by AND u.superseded_by IS NULL
    AND s.employment_id=old_seg.employment_id AND (item->'after') ? u.id::text
 )
 -- 比较完整明细，另拒跨单位重叠，不能让区间合并掩盖重复占用。
 SELECT CASE WHEN count(*)=0 THEN item->'after'='{}'::jsonb AND per_seat_delta(src,item,'{}'::datemultirange)
 ELSE jsonb_object_agg((seat).id::text,per_seat_image(seat,(seat).version))=item->'after'
   AND bool_and((previous IS NULL OR NOT (previous && span)) AND (seat).state=src.state
     AND (src.state<>'RELEASED' OR ((seat).quota_key,(seat).unit_key,(seat).release_ref,(seat).released_at)
        IS NOT DISTINCT FROM (src.quota_key,src.unit_key,src.release_ref,src.released_at)))
   AND per_seat_delta(src,item,range_agg(span)) END
 FROM pieces
$slices$;

CREATE OR REPLACE FUNCTION per_seat_replacement(src hcm_per_seat)
RETURNS boolean LANGUAGE plpgsql AS $replacement$
DECLARE
 proof hcm_per_evidence;
 item jsonb;
BEGIN
 -- 证据及审批行加共享锁直到事务结束。
 proof := per_seat_authority(src);
 item := proof.basis->(src.id::text);
 IF proof.id IS NULL OR jsonb_typeof(item->'after') IS DISTINCT FROM 'object'
    OR item->'before' IS DISTINCT FROM per_seat_image(src,src.version-1) THEN
  RETURN false;
 END IF;
 -- 零后像另核本次执行和锁期，不允许事后单独补写。
 IF item->'after'='{}'::jsonb AND NOT per_relation_return_open(src,proof) THEN RETURN false; END IF;
 RETURN (per_seat_members(proof) AND per_seat_changes(proof) AND per_seat_slices(src,item)) IS TRUE;
END
$replacement$;

CREATE OR REPLACE FUNCTION per_seat_archive(src hcm_per_seat, proof hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $archive$
 WITH plan AS (SELECT proof.basis->(src.id::text) AS item), pieces AS (
  SELECT key,value,daterange((value->>'validFrom')::date,(value->>'validUntil')::date,'[)') AS span
  FROM plan,jsonb_each(item->'after'))
 -- 每片回查被冻结的占用及变更记录，释放后的原片还要保持释放依据。
 SELECT CASE WHEN count(*)=0 THEN (SELECT item->'after'='{}'::jsonb AND per_seat_delta(src,item,'{}'::datemultirange) FROM plan)
 ELSE bool_and((per_seat_preserved(u,p.value) AND p.value->>'state'=src.state AND g.employment_id=o.employment_id
    AND ch.after_ref=format('SEAT:%s:%s',p.key,p.value->>'version')
    AND (src.state<>'RELEASED' OR (u.quota_key,u.unit_key,u.release_ref,u.released_at)
      IS NOT DISTINCT FROM (src.quota_key,src.unit_key,src.release_ref,src.released_at))) IS TRUE)
  AND per_seat_delta(src,(SELECT item FROM plan),range_agg(p.span)) END
 FROM pieces p LEFT JOIN hcm_per_seat u ON u.tenant_id=src.tenant_id AND u.id::text=p.key
 LEFT JOIN hcm_per_segment g ON (g.tenant_id,g.id)=(u.tenant_id,u.segment_id)
 LEFT JOIN hcm_per_segment o ON (o.tenant_id,o.id)=(src.tenant_id,src.segment_id)
 LEFT JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
   (proof.tenant_id,proof.book_id,proof.revision_id,proof.command_id)
  AND (ch.object_kind,ch.object_id,ch.object_version)=('SEAT',u.id,(p.value->>'version')::bigint)
$archive$;

-- 原有未替代实占保持双向检查。整段免占后仍从任职端校验岗位、工作、日期和核准原因。
CREATE OR REPLACE FUNCTION per_seat_owned(enterprise bigint, number_key text)
RETURNS boolean LANGUAGE sql STABLE AS $owned$
 SELECT NOT EXISTS (
  SELECT FROM hcm_per_seat u
  JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(u.tenant_id,u.segment_id)
  WHERE u.tenant_id=enterprise AND u.segment_no=number_key AND u.superseded_by IS NULL
    AND (s.kind='SECONDMENT' OR s.seat_exempt OR s.replaced_by IS NOT NULL
      OR (u.quota_key,u.occupancy_key,u.share_key) IS DISTINCT FROM (s.quota_key,s.occupancy_key,s.share_key)
      OR NOT daterange(s.valid_from,s.valid_until,'[)') @> daterange(u.valid_from,u.valid_until,'[)')))
 AND NOT EXISTS (
  SELECT FROM hcm_per_seat u
  JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(u.tenant_id,u.segment_id)
  JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.revision_id)=(u.tenant_id,u.origin_book_id,u.superseded_by)
  WHERE u.tenant_id=enterprise AND number_key IN (u.segment_no,s.segment_no)
    AND e.event_key='SEAT_REPLACE' AND e.edition=1 AND e.basis->(u.id::text)->'after'='{}'::jsonb
    AND NOT per_relation_return(u,e))
$owned$;
