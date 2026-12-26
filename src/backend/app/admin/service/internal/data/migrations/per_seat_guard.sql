-- 调用方已锁表并负责四列唯一键。整个替换沿用安装事务，不在此处提交。
ALTER TABLE hcm_per_seat DROP CONSTRAINT IF EXISTS ex_per_seat_unit;
ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_unit
 EXCLUDE USING gist (tenant_id WITH =,quota_key WITH =,unit_key WITH =,
    daterange(valid_from,valid_until,'[)') WITH &&)
 WHERE (superseded_by IS NULL AND (state IN ('HELD','USED') OR segment_id IS NOT NULL));

-- 同一企业的稳定段号在任一业务日仅占一次，换单位、换修订或换片号不能重复占用。
ALTER TABLE hcm_per_seat DROP CONSTRAINT IF EXISTS ex_per_seat_segment;
ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_segment
 EXCLUDE USING gist (tenant_id WITH =,segment_no WITH =,daterange(valid_from,valid_until,'[)') WITH &&)
 WHERE (superseded_by IS NULL AND (state IN ('HELD','USED') OR segment_id IS NOT NULL));

-- 普通流转保留原段、起日及核准单位，只有实际释放才能收短已用期间。
CREATE OR REPLACE FUNCTION per_seat_transition(prior hcm_per_seat, fresh hcm_per_seat)
RETURNS boolean LANGUAGE sql STABLE AS $transition$
 SELECT prior.state<>'RELEASED'
   AND (to_jsonb(prior)-mutable)=(to_jsonb(fresh)-mutable)
   -- 已用不得回到预占或换段。取消预占不能凭空产生实占。
   AND (prior.state<>'USED' OR (fresh.segment_id IS NOT DISTINCT FROM prior.segment_id
     AND fresh.state<>'HELD' AND (prior.valid_until IS NOT DISTINCT FROM fresh.valid_until
       OR (fresh.state='RELEASED' AND fresh.valid_until IS NOT NULL
         AND (prior.valid_until IS NULL OR fresh.valid_until<prior.valid_until)))))
   AND (prior.state<>'HELD' OR fresh.state<>'RELEASED' OR fresh.segment_id IS NULL)
 FROM (SELECT ARRAY['version','updated_at','state','valid_until','segment_id','released_at','release_ref'] AS mutable) allowed
$transition$;

-- 追溯更正只标记一次。冻结原值，批准范围、回执与新片在提交前共同核验。
CREATE OR REPLACE FUNCTION check_per_seat_history() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
 -- 禁止删除、插入即隐藏、反向复活或跳过原版本。
 IF TG_OP='DELETE' OR (TG_OP='INSERT' AND NEW.superseded_by IS NOT NULL) THEN
  RAISE EXCEPTION '席位原件必须留存' USING ERRCODE='23514';
 ELSIF TG_OP='INSERT' THEN
  RETURN NEW;
 END IF;
 -- 预占重切要先正常释放，不能用替代绕开状态流转。
 IF OLD.superseded_by IS NOT NULL OR NEW.version<>OLD.version+1 OR
    (CASE WHEN NEW.superseded_by IS NULL THEN NOT per_seat_transition(OLD,NEW)
    ELSE OLD.segment_id IS NULL OR OLD.revision_id=NEW.superseded_by OR
     (to_jsonb(NEW)-'version'-'updated_at'-'superseded_by') <>
     (to_jsonb(OLD)-'version'-'updated_at'-'superseded_by') END) THEN
  RAISE EXCEPTION '不得改写席位历史或核准归属' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END
$guard$;

-- 清单按原席位编号索引。before 保存标记前版本，after 按新席位编号记录每片。
CREATE OR REPLACE FUNCTION per_seat_image(u hcm_per_seat, v bigint)
RETURNS jsonb LANGUAGE sql STABLE AS $image$
 SELECT jsonb_build_object('revisionId',u.revision_id::text,'version',v::text,
    'segmentId',u.segment_id::text,'sliceNo',u.slice_no,'quotaKey',u.quota_key,
    'unitKey',u.unit_key,'occupancyKey',u.occupancy_key,'shareKey',u.share_key,
    'amount',u.amount,'state',u.state,'validFrom',u.valid_from,'validUntil',u.valid_until)
$image$;

-- 同企业同账套的当前批准更正须直指原办件，证据不能由已批准的其他案件借用。
CREATE OR REPLACE FUNCTION per_seat_authority(src hcm_per_seat)
RETURNS hcm_per_evidence LANGUAGE sql VOLATILE AS $approval$
 SELECT e.* FROM hcm_revision orig
 JOIN hcm_case parent ON (parent.tenant_id,parent.book_id,parent.id)=(orig.tenant_id,orig.book_id,orig.case_id)
 JOIN hcm_case c ON (c.tenant_id,c.book_id,c.correction_of_id)=(orig.tenant_id,orig.book_id,orig.case_id)
 JOIN hcm_revision r ON (r.tenant_id,r.book_id,r.case_id,r.revision_no)=(c.tenant_id,c.book_id,c.id,c.current_no)
 -- 同一修订必须已有最终回执，冻结快照逐项等于本命令证据。
 JOIN hcm_execution x ON (x.tenant_id,x.book_id,x.revision_id)=(r.tenant_id,r.book_id,r.id)
 JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.revision_id)=(r.tenant_id,r.book_id,r.id)
 WHERE (orig.tenant_id,orig.book_id,orig.id)=(src.tenant_id,src.origin_book_id,src.revision_id)
   AND c.business_code='PER' AND parent.business_code='PER' AND parent.company_key=c.company_key
   AND r.id=src.superseded_by AND r.approval_state='APPROVED' AND x.state='APPLIED'
   AND e.event_key='SEAT_REPLACE' AND e.edition=1 AND jsonb_typeof(e.basis)='object'
   AND e.basis=r.snapshot->'seatReplacements'
 FOR SHARE OF orig,parent,c,r,x,e
$approval$;

-- 同命令的逐行审计。原件须有上版前像，新片须有自己版本的后像。
CREATE OR REPLACE FUNCTION per_seat_changes(proof hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $audit$
 SELECT NOT EXISTS (
  SELECT FROM hcm_per_seat u
  LEFT JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
    (proof.tenant_id,proof.book_id,proof.revision_id,proof.command_id)
    AND (ch.object_kind,ch.object_id,ch.object_version)=('SEAT',u.id,u.version)
  -- 不允许旧版、其他对象或其他账套的记录补位。
  WHERE u.tenant_id=proof.tenant_id AND proof.revision_id IN (u.superseded_by,u.revision_id)
    AND (u.origin_book_id<>proof.book_id OR ch.id IS NULL
      OR ch.after_ref IS DISTINCT FROM format('SEAT:%s:%s',u.id,u.version)
      OR (u.superseded_by=proof.revision_id AND
          ch.before_ref IS DISTINCT FROM format('SEAT:%s:%s',u.id,u.version-1))))
$audit$;

-- 两组编号按多重集合比对，逐片只属于一个原件，拒绝漏写、夹带和重复抵扣。
CREATE OR REPLACE FUNCTION per_seat_members(proof hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $members$
 WITH items AS (SELECT key,value FROM jsonb_each(proof.basis)),
 expected AS (
  SELECT jsonb_object_keys(value->'after') AS piece FROM items
 ), actual AS (
  SELECT id::text AS seat_id,superseded_by,revision_id FROM hcm_per_seat
  WHERE tenant_id=proof.tenant_id AND proof.revision_id IN (superseded_by,revision_id)
 )
 -- 分别对齐原行和全部补写的结果，不按数量或部分包含放行。
 SELECT ARRAY(SELECT key FROM items ORDER BY key)=
        ARRAY(SELECT seat_id FROM actual WHERE superseded_by=proof.revision_id ORDER BY seat_id)
    AND ARRAY(SELECT piece FROM expected ORDER BY piece)=
        ARRAY(SELECT seat_id FROM actual WHERE revision_id=proof.revision_id ORDER BY seat_id)
$members$;

-- 日期差集按业务日升序冻结。没有差额时清单省略相应数组，空上界仍表示无穷。
CREATE OR REPLACE FUNCTION per_seat_days(days datemultirange)
RETURNS jsonb LANGUAGE sql STABLE AS $days$
 SELECT coalesce(jsonb_agg(jsonb_build_object('validFrom',lower(span),'validUntil',upper(span))
    ORDER BY lower(span)),'[]'::jsonb) FROM unnest(days) AS periods(span)
$days$;

-- 原已释放的真实占用不得挪动截止日，未释放的差额必须逐日对齐批准结果。
CREATE OR REPLACE FUNCTION per_seat_delta(src hcm_per_seat, item jsonb, days datemultirange)
RETURNS boolean LANGUAGE sql STABLE AS $delta$
 SELECT (src.state<>'RELEASED' OR days=original)
   AND per_seat_days(original-days)=coalesce(item->'removed','[]'::jsonb)
   AND per_seat_days(days-original)=coalesce(item->'added','[]'::jsonb)
 FROM (SELECT datemultirange(daterange(src.valid_from,src.valid_until,'[)')) AS original) baseline
$delta$;

-- 按新段识别工作，切片不能转给其他雇佣。已释放实占须保留原单位及释放依据。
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
 SELECT jsonb_object_agg((seat).id::text,per_seat_image(seat,(seat).version))=item->'after'
   AND bool_and((previous IS NULL OR NOT (previous && span)) AND (seat).state=src.state
     AND (src.state<>'RELEASED' OR ((seat).quota_key,(seat).unit_key,(seat).release_ref,(seat).released_at)
        IS NOT DISTINCT FROM (src.quota_key,src.unit_key,src.release_ref,src.released_at)))
   AND per_seat_delta(src,item,range_agg(span))
 FROM pieces
$slices$;

-- 基于最终事务状态核对核准范围、逐项变更和原件版本，任意缺失均不通过。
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
 -- 空结果或空集聚合不得视为成功。
 RETURN (per_seat_members(proof) AND per_seat_changes(proof) AND per_seat_slices(src,item)) IS TRUE;
END
$replacement$;

-- 真实实占双向归属。历史释放仍核对原凭据与整段覆盖，只有核准替代的原件例外。
CREATE OR REPLACE FUNCTION per_seat_owned(enterprise bigint, number_key text)
RETURNS boolean LANGUAGE sql STABLE AS $owned$
 SELECT NOT EXISTS (
  SELECT FROM hcm_per_seat u
  JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(u.tenant_id,u.segment_id)
  WHERE u.tenant_id=enterprise AND u.segment_no=number_key AND u.superseded_by IS NULL
    AND (s.kind='SECONDMENT' OR s.seat_exempt OR s.replaced_by IS NOT NULL
      OR (u.quota_key,u.occupancy_key,u.share_key) IS DISTINCT FROM (s.quota_key,s.occupancy_key,s.share_key)
      OR NOT daterange(s.valid_from,s.valid_until,'[)') @> daterange(u.valid_from,u.valid_until,'[)')))
$owned$;

-- 从冻结快照识别替代修订，不能以尚未标记原件为由提前占用或事后夹带。
CREATE OR REPLACE FUNCTION per_seat_insert_allowed(u hcm_per_seat)
RETURNS boolean LANGUAGE sql STABLE AS $insert$
 SELECT NOT EXISTS (
  SELECT FROM hcm_revision r
  WHERE (r.tenant_id,r.book_id,r.id)=(u.tenant_id,u.origin_book_id,u.revision_id)
    AND r.snapshot ? 'seatReplacements'
    AND NOT EXISTS (
     SELECT FROM hcm_per_evidence e JOIN hcm_per_seat src
       ON (src.tenant_id,src.origin_book_id,src.superseded_by)=(e.tenant_id,e.book_id,e.revision_id)
     WHERE (e.tenant_id,e.book_id,e.revision_id)=(r.tenant_id,r.book_id,r.id)
       AND e.event_key='SEAT_REPLACE' AND e.edition=1 AND e.basis=r.snapshot->'seatReplacements'
       AND per_seat_members(e)))
$insert$;

-- 仍由原来的两个延迟触发器双向复核，允许同一事务先关原段再补片。
CREATE OR REPLACE FUNCTION check_per_seat_owner() RETURNS trigger LANGUAGE plpgsql AS $owner$
BEGIN
 IF TG_TABLE_NAME='hcm_per_seat' THEN
  -- 与修订提交互斥，防止在对方快照中同时看不到预占和替代清单。
  PERFORM 1 FROM hcm_revision WHERE (tenant_id,book_id,id)=(NEW.tenant_id,NEW.origin_book_id,NEW.revision_id) FOR SHARE;
  -- 新增与替代都看最终清单，预占也不能混入已核准的替代结果。
  IF (TG_OP='INSERT' AND NOT per_seat_insert_allowed(NEW)) OR
     (NEW.superseded_by IS NOT NULL AND NOT per_seat_replacement(NEW)) THEN
   RAISE EXCEPTION '席位替代与核准范围、逐片证据或执行结果不符' USING ERRCODE='23514';
  END IF;
  IF NEW.segment_id IS NULL THEN RETURN NULL; END IF;
  PERFORM 1 FROM hcm_per_segment WHERE tenant_id=NEW.tenant_id AND id=NEW.segment_id FOR UPDATE;
 END IF;
 -- 段侧修改也不能使现行占用越界或挂到其他凭据。
 IF NOT per_seat_owned(NEW.tenant_id,NEW.segment_no) THEN
  RAISE EXCEPTION '实占应指向有效的派出任职及其批准单位' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END
$owner$;

-- 同名替换，重启后也监听所有列，插入即带替代号的行不得进入历史。
DROP TRIGGER IF EXISTS tr_per_seat_history ON hcm_per_seat;
CREATE TRIGGER tr_per_seat_history BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_seat
 FOR EACH ROW EXECUTE FUNCTION check_per_seat_history();
DROP TRIGGER IF EXISTS tr_per_seat_owner ON hcm_per_seat;
CREATE CONSTRAINT TRIGGER tr_per_seat_owner AFTER INSERT OR UPDATE ON hcm_per_seat
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_seat_owner();
-- 任职重切、关段或修改凭据时反向核对仍处于排他范围的席位。
DROP TRIGGER IF EXISTS tr_per_segment_owner ON hcm_per_segment;
CREATE CONSTRAINT TRIGGER tr_per_segment_owner AFTER UPDATE ON hcm_per_segment
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_seat_owner();

-- 仅冻结席位替代清单，不影响其他业务填写快照或追加其他种类的证据。
DROP TRIGGER IF EXISTS tr_per_seat_plan ON hcm_revision;
CREATE TRIGGER tr_per_seat_plan BEFORE UPDATE ON hcm_revision FOR EACH ROW
 WHEN (OLD.submitted_at IS NOT NULL AND
   ((OLD.snapshot->'seatReplacements') IS DISTINCT FROM (NEW.snapshot->'seatReplacements')
    OR (OLD.snapshot ? 'seatReplacements' AND NEW.submitted_at IS NULL)))
 EXECUTE FUNCTION per_material_history();
-- 逐行变更沿用原不可改约束，替代证据本身也不能事后删改。
DROP TRIGGER IF EXISTS tr_per_seat_proof ON hcm_per_evidence;
CREATE TRIGGER tr_per_seat_proof BEFORE UPDATE OR DELETE ON hcm_per_evidence FOR EACH ROW
 WHEN (OLD.event_key='SEAT_REPLACE') EXECUTE FUNCTION per_material_history();

-- 从修订、原单和执行侧回查，不能先提交预占再写入清单，或事后撤掉替代依据。
CREATE OR REPLACE FUNCTION per_seat_origin() RETURNS trigger LANGUAGE plpgsql AS $origin$
BEGIN
 IF TG_TABLE_NAME='hcm_revision' AND EXISTS (
  SELECT FROM hcm_per_seat u WHERE (u.tenant_id,u.origin_book_id,u.revision_id)=(NEW.tenant_id,NEW.book_id,NEW.id)
   AND NOT per_seat_insert_allowed(u)) THEN
  RAISE EXCEPTION '已有占用超出核准清单' USING ERRCODE='23514',CONSTRAINT='ck_per_seat_manifest';
 END IF;
 -- 当前原单、修订和执行回执必须始终支持已经标记的原件。
 IF EXISTS (SELECT FROM hcm_per_seat src WHERE src.tenant_id=OLD.tenant_id AND src.origin_book_id=OLD.book_id
  AND src.superseded_by IS NOT NULL AND (per_seat_authority(src)).id IS NULL) THEN
  RAISE EXCEPTION '已有替代失去原单或执行依据' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END
$origin$;

DROP TRIGGER IF EXISTS tr_per_revision_seats ON hcm_revision;
CREATE CONSTRAINT TRIGGER tr_per_revision_seats AFTER UPDATE OF snapshot,case_id,approval_state,revision_no ON hcm_revision
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_seat_origin();
DROP TRIGGER IF EXISTS tr_per_case_seats ON hcm_case;
CREATE CONSTRAINT TRIGGER tr_per_case_seats AFTER UPDATE OF business_code,company_key,correction_of_id,current_no ON hcm_case
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_seat_origin();
DROP TRIGGER IF EXISTS tr_per_execution_seats ON hcm_execution;
CREATE CONSTRAINT TRIGGER tr_per_execution_seats AFTER UPDATE OF state,revision_id,tenant_id,book_id OR DELETE ON hcm_execution
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_seat_origin();

-- 重装时也要检查没有任何原件指向的替代修订，不能仅从已标记原件反查。
DO $manifest$
BEGIN
 IF EXISTS (SELECT FROM hcm_per_seat u WHERE NOT per_seat_insert_allowed(u)) THEN
  RAISE EXCEPTION '存量占用不在核准清单内' USING ERRCODE='23514',CONSTRAINT='ck_per_seat_manifest';
 END IF;
 IF EXISTS (SELECT FROM hcm_per_seat u WHERE u.segment_id IS NOT NULL AND NOT per_seat_owned(u.tenant_id,u.segment_no)) THEN
  RAISE EXCEPTION '占用与任职归属不符' USING ERRCODE='23514',CONSTRAINT='ck_per_seat_owner';
 END IF;
END
$manifest$;

-- 原核准的单位、段号、起日等永久保留。仅允许后续版本真实释放并缩短截至日或再度更正。
CREATE OR REPLACE FUNCTION per_seat_preserved(u hcm_per_seat, frozen jsonb)
RETURNS boolean LANGUAGE sql STABLE AS $preserved$
 SELECT CASE WHEN u.version=v THEN per_seat_image(u,v)=frozen AND u.superseded_by IS NULL
  ELSE u.version>v AND (per_seat_image(u,v)-'state'-'validUntil')=(frozen-'state'-'validUntil')
   AND ((u.state=frozen->>'state' AND u.valid_until IS NOT DISTINCT FROM until_day)
    OR (frozen->>'state'='USED' AND u.state='RELEASED'
     AND (until_day IS NULL OR u.valid_until<=until_day)))
 END
 FROM (SELECT (frozen->>'version')::bigint v,(frozen->>'validUntil')::date until_day) approved
$preserved$;

-- 由证据展开当时各片，复核原命令的后像、雇佣和日期差额，不借用之后的审计版本。
CREATE OR REPLACE FUNCTION per_seat_archive(src hcm_per_seat, proof hcm_per_evidence)
RETURNS boolean LANGUAGE sql STABLE AS $archive$
 WITH plan AS (SELECT proof.basis->(src.id::text) AS item), pieces AS (
  SELECT key,value,daterange((value->>'validFrom')::date,(value->>'validUntil')::date,'[)') AS span
  FROM plan,jsonb_each(item->'after'))
 -- 每片回查被冻结的占用及变更记录，释放后的原片还要保持释放依据。
 SELECT bool_and((per_seat_preserved(u,p.value) AND p.value->>'state'=src.state AND g.employment_id=o.employment_id
    AND ch.after_ref=format('SEAT:%s:%s',p.key,p.value->>'version')
    AND (src.state<>'RELEASED' OR (u.quota_key,u.unit_key,u.release_ref,u.released_at)
      IS NOT DISTINCT FROM (src.quota_key,src.unit_key,src.release_ref,src.released_at))) IS TRUE)
  AND per_seat_delta(src,(SELECT item FROM plan),range_agg(p.span))
 FROM pieces p LEFT JOIN hcm_per_seat u ON u.tenant_id=src.tenant_id AND u.id::text=p.key
 LEFT JOIN hcm_per_segment g ON (g.tenant_id,g.id)=(u.tenant_id,u.segment_id)
 LEFT JOIN hcm_per_segment o ON (o.tenant_id,o.id)=(src.tenant_id,src.segment_id)
 LEFT JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
   (proof.tenant_id,proof.book_id,proof.revision_id,proof.command_id)
  AND (ch.object_kind,ch.object_id,ch.object_version)=('SEAT',u.id,(p.value->>'version')::bigint)
$archive$;

-- 安装前已有的隐藏行也须有原件、核准和不可变更的命令前后像。
-- 重启时新片可能已正常释放或另行更正，核对冻结版与编号，不要求后续版本回退。
DO $installed$
BEGIN
 IF EXISTS (
  SELECT FROM hcm_per_seat src
  LEFT JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.revision_id)=
   (src.tenant_id,src.origin_book_id,src.superseded_by) AND e.event_key='SEAT_REPLACE' AND e.edition=1
  LEFT JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
   (e.tenant_id,e.book_id,e.revision_id,e.command_id)
   AND (ch.object_kind,ch.object_id,ch.object_version)=('SEAT',src.id,src.version)
  -- 旧脚本未保护替代号时，缺少任一依据就让整次安装回滚。
  WHERE src.superseded_by IS NOT NULL AND (src.segment_id IS NULL OR e.id IS NULL
    OR (per_seat_authority(src)).id IS DISTINCT FROM e.id OR NOT per_seat_members(e)
    OR per_seat_archive(src,e) IS NOT TRUE
    OR e.basis->(src.id::text)->'before' IS DISTINCT FROM per_seat_image(src,src.version-1)
    OR ch.before_ref IS DISTINCT FROM format('SEAT:%s:%s',src.id,src.version-1)
    OR ch.after_ref IS DISTINCT FROM format('SEAT:%s:%s',src.id,src.version))
 ) THEN
  RAISE EXCEPTION '存量席位缺少核准替代依据' USING ERRCODE='23514',CONSTRAINT='ck_per_seat_evidence';
 END IF;
END
$installed$;
