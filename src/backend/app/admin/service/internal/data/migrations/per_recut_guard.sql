-- 多来源清单仍用已冻结的 seatReplacements。每个原占用可附 effective，
-- 按 表名:行号 索引，每项列出 before、按新行号索引的 after 和获批的 added、removed。
-- 先把三张事实表投影为一致的人、版本、期间，限定本次同账、同公司原件和结果。
CREATE OR REPLACE FUNCTION per_recut_rows(e hcm_per_evidence)
RETURNS TABLE(kind text,row_id bigint,origin bigint,job bigint,ver bigint,first_day date,last_day date,retired boolean)
LANGUAGE sql STABLE AS $rows$
 WITH facts(k,i,r,w,v,b,z,rep) AS (
  SELECT 'SEGMENT',s.id,s.revision_id,s.employment_id,s.version,s.valid_from,s.valid_until,s.replaced_by
  FROM hcm_per_segment s WHERE (s.tenant_id,s.origin_book_id)=(e.tenant_id,e.book_id)
   AND e.revision_id IN (s.revision_id,s.replaced_by)
  UNION ALL
  SELECT 'BASIS',b.id,b.revision_id,s.employment_id,1,b.valid_from,b.valid_until,b.replaced_by
  FROM hcm_per_basis b JOIN hcm_per_segment s ON (s.tenant_id,s.origin_book_id,s.id)=(b.tenant_id,b.origin_book_id,b.segment_id)
  WHERE (b.tenant_id,b.origin_book_id)=(e.tenant_id,e.book_id) AND e.revision_id IN (b.revision_id,b.replaced_by)
  UNION ALL
  SELECT 'TERM',t.id,t.revision_id,t.employment_id,1,t.valid_from,t.valid_until,t.replaced_by
  FROM hcm_per_term t WHERE (t.tenant_id,t.origin_book_id)=(e.tenant_id,e.book_id)
   AND e.revision_id IN (t.revision_id,t.replaced_by)
 )
 SELECT k,i,r,w,v,b,z,r<>e.revision_id FROM facts
 JOIN hcm_revision oldrev ON (oldrev.tenant_id,oldrev.book_id,oldrev.id)=(e.tenant_id,e.book_id,r)
 JOIN hcm_case parent ON (parent.tenant_id,parent.book_id,parent.id)=(e.tenant_id,e.book_id,oldrev.case_id)
 JOIN hcm_revision rev ON (rev.tenant_id,rev.book_id,rev.id)=(e.tenant_id,e.book_id,e.revision_id)
 JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id)=(e.tenant_id,e.book_id,rev.case_id)
 WHERE parent.business_code='PER' AND parent.company_key=c.company_key
  AND (r<>e.revision_id OR rep IS DISTINCT FROM e.revision_id)
$rows$;

-- 原件按 closeRow 的次版引用留痕，新增件按首版引用留痕。依据及属性没有可变版本列。
CREATE OR REPLACE FUNCTION per_recut_facts(src hcm_per_seat,e hcm_per_evidence)
RETURNS boolean LANGUAGE plpgsql STABLE AS $facts$
DECLARE items jsonb := e.basis->(src.id::text)->'effective'; employment bigint;
BEGIN
 IF items IS NULL THEN RETURN true; END IF;
 IF jsonb_typeof(items)<>'object' OR items='{}'::jsonb THEN RETURN false; END IF;
 -- 一个旧事实及一个新结果都只属于清单内的一项，不能重复冲抵期间。
 IF EXISTS (
  WITH approved AS (
   SELECT m.key,m.value FROM jsonb_each(e.basis) u CROSS JOIN LATERAL jsonb_each(u.value->'effective') m
  ), ids AS (
   SELECT key AS ref FROM approved UNION ALL
   SELECT split_part(key,':',1)||':'||jsonb_object_keys(value->'after') FROM approved
  ) SELECT FROM ids GROUP BY ref HAVING count(*)>1
 ) THEN RETURN false; END IF;
 SELECT employment_id INTO employment FROM hcm_per_segment
  WHERE (tenant_id,origin_book_id,id)=(src.tenant_id,src.origin_book_id,src.segment_id);
 RETURN NOT EXISTS (
  WITH facts AS (
   SELECT f.*,f.kind||':'||f.row_id AS code,
    CASE WHEN f.retired AND f.kind='SEGMENT' THEN f.ver-1 ELSE 1 END AS v
   FROM per_recut_rows(e) f WHERE f.job=employment
  ), audited AS (
   SELECT f.*,jsonb_build_object('revisionId',origin::text,'employmentId',job::text,'version',v::text,
      'validFrom',first_day,'validUntil',last_day) AS image
   FROM facts f JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
     (e.tenant_id,e.book_id,e.revision_id,e.command_id)
    AND (ch.object_kind,ch.object_id,ch.object_version)=(f.kind,f.row_id,CASE WHEN f.retired THEN f.v+1 ELSE 1 END)
    AND ch.after_ref=f.code||':'||ch.object_version
    AND (NOT f.retired OR ch.before_ref=f.code||':'||f.v)
  ), planned AS (
   SELECT key,value,old.kind,old.image,datemultirange(daterange(old.first_day,old.last_day,'[)')) AS original
   FROM jsonb_each(items) LEFT JOIN audited old ON old.code=key AND old.retired
  )
  SELECT FROM planned p LEFT JOIN LATERAL (
   SELECT jsonb_object_agg(n.row_id::text,n.image||jsonb_build_object('validUntil',d.until_day)) AS images,
          range_agg(daterange(n.first_day,d.until_day,'[)')) AS days
   FROM audited n CROSS JOIN LATERAL (
    SELECT (p.value->'after'->(n.row_id::text)->>'validUntil')::date AS until_day
   ) d WHERE NOT n.retired AND n.kind=p.kind AND (p.value->'after') ? n.row_id::text
    -- 重装允许结果后续依法收短，仍按原命令冻结的截止日核算差集。
    AND (n.last_day IS NOT DISTINCT FROM d.until_day OR (n.last_day IS NOT NULL
      AND (d.until_day IS NULL OR n.last_day<d.until_day)
      AND EXISTS (SELECT FROM hcm_per_change later
       WHERE (later.tenant_id,later.book_id,later.object_kind,later.object_id,later.object_version)=
        (e.tenant_id,e.book_id,n.kind,n.row_id,2)
        AND later.before_ref=n.code||':1' AND later.revision_id<>e.revision_id)))
  ) result ON true
  WHERE p.image IS NULL OR p.image IS DISTINCT FROM p.value->'before' OR result.images IS NULL
     OR result.images IS DISTINCT FROM p.value->'after'
     OR per_seat_days(original-days) IS DISTINCT FROM coalesce(p.value->'removed','[]'::jsonb)
     OR per_seat_days(days-original) IS DISTINCT FROM coalesce(p.value->'added','[]'::jsonb)
 );
END
$facts$;

-- 非直指来源必须与同一清单内被实际替代的直指原件同属一份工作。
-- 原审批、现版、最终回执、逐项明细、公司及账套的限制仍同时适用。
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
   AND (c.correction_of_id=orig.case_id OR EXISTS (
    SELECT FROM hcm_per_seat anchor
    JOIN hcm_revision a ON (a.tenant_id,a.book_id,a.id)=(anchor.tenant_id,anchor.origin_book_id,anchor.revision_id)
    JOIN hcm_per_segment s ON (s.tenant_id,s.origin_book_id,s.id)=(anchor.tenant_id,anchor.origin_book_id,anchor.segment_id)
    JOIN hcm_per_segment extra ON (extra.tenant_id,extra.origin_book_id,extra.id)=(src.tenant_id,src.origin_book_id,src.segment_id)
    WHERE (anchor.tenant_id,anchor.origin_book_id,anchor.superseded_by,a.case_id)=
      (src.tenant_id,src.origin_book_id,r.id,c.correction_of_id)
     AND extra.employment_id=s.employment_id AND e.basis ? anchor.id::text AND e.basis ? src.id::text
    FOR SHARE OF anchor,a,s,extra))
   AND per_recut_facts(src,e)
 FOR SHARE OF orig,parent,c,r,x,e
$approval$;

-- 仅当本事务已经标记清单内原占用时，才可由其延迟校验一并核对关联任职。
-- 变更、核准后像及 APPLIED 回执可在后续写入，任何缺项都由原席位约束回滚。
CREATE OR REPLACE FUNCTION check_per_effective_history() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION '任职依据历史不得删除' USING ERRCODE='23514';
    END IF;
    IF TG_OP='UPDATE' AND (OLD.replaced_by IS NOT NULL
        OR ((TG_TABLE_NAME<>'hcm_per_segment' OR NEW.replaced_by IS NOT NULL) AND
            (to_jsonb(NEW)-'valid_until'-'replaced_by'-'version'-'updated_at')
                IS DISTINCT FROM (to_jsonb(OLD)-'valid_until'-'replaced_by'-'version'-'updated_at'))
        OR (NEW.replaced_by IS NOT NULL AND OLD.valid_until IS DISTINCT FROM NEW.valid_until)) THEN
        RAISE EXCEPTION '保留核准事实，换版另立新行' USING ERRCODE='23514';
    END IF;
    -- 防止无关修订伪装成对原始单据的更正。
    IF NEW.replaced_by IS NOT NULL AND (TG_OP='INSERT' OR NOT EXISTS (
        SELECT FROM hcm_revision orig
        JOIN hcm_case c ON (c.tenant_id,c.book_id,c.correction_of_id)=(orig.tenant_id,orig.book_id,orig.case_id)
        JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.case_id,r.revision_no)=(c.tenant_id,c.book_id,c.id,c.current_no)
        WHERE orig.tenant_id=NEW.tenant_id AND orig.book_id=NEW.origin_book_id AND orig.id=NEW.revision_id
          AND r.id=NEW.replaced_by AND r.approval_state='APPROVED'
    ) AND NOT EXISTS (
        SELECT FROM hcm_revision r JOIN hcm_per_seat u
         ON (u.tenant_id,u.origin_book_id,u.superseded_by)=(r.tenant_id,r.book_id,r.id)
        WHERE (r.tenant_id,r.book_id,r.id)=(NEW.tenant_id,NEW.origin_book_id,NEW.replaced_by)
          AND r.approval_state='APPROVED' AND u.xmin=pg_current_xact_id()::xid
          AND r.snapshot->'seatReplacements'->(u.id::text)->'effective'
            ? (upper(substr(TG_TABLE_NAME,9))||':'||NEW.id)
          AND NEW.revision_id<>NEW.replaced_by
          AND (TG_TABLE_NAME<>'hcm_per_segment' OR (to_jsonb(NEW)->>'version')::bigint=(to_jsonb(OLD)->>'version')::bigint+1)
    )) THEN
        RAISE EXCEPTION '须以原单的核准更正修订替代' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

-- 反向核对恢复库中的间接替代，防止只有隐藏标记而没有冻结清单。
-- 逐席位复核随后还会逐行检查回执、雇佣、期间及原件和结果变更。
DO $recut$
BEGIN
 IF EXISTS (
  WITH originals(kind,id,tenant,book,origin,replacement) AS (
   SELECT 'SEGMENT',id,tenant_id,origin_book_id,revision_id,replaced_by FROM hcm_per_segment WHERE replaced_by IS NOT NULL
   UNION ALL SELECT 'BASIS',id,tenant_id,origin_book_id,revision_id,replaced_by FROM hcm_per_basis WHERE replaced_by IS NOT NULL
   UNION ALL SELECT 'TERM',id,tenant_id,origin_book_id,revision_id,replaced_by FROM hcm_per_term WHERE replaced_by IS NOT NULL
  )
  SELECT FROM originals o
  JOIN hcm_revision orig ON (orig.tenant_id,orig.book_id,orig.id)=(o.tenant,o.book,o.origin)
  LEFT JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.id)=(o.tenant,o.book,o.replacement)
  LEFT JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id)=(r.tenant_id,r.book_id,r.case_id)
  WHERE c.correction_of_id IS DISTINCT FROM orig.case_id AND NOT EXISTS (
    SELECT FROM hcm_per_seat u WHERE (u.tenant_id,u.origin_book_id,u.superseded_by)=(o.tenant,o.book,o.replacement)
     AND r.snapshot->'seatReplacements'->(u.id::text)->'effective' ? (o.kind||':'||o.id))
 ) THEN
  RAISE EXCEPTION '多来源任职替代缺少核准清单' USING ERRCODE='23514';
 END IF;
END
$recut$;
