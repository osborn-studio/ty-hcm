-- 政策版本保护在既有锁表事务内安装，重复执行只替换同名定义。
-- 待核、拒绝和作废版本不参与有效区间排他，原 LEGACY 与已核版本继续参与。
ALTER TABLE hcm_per_policy DROP CONSTRAINT IF EXISTS ex_per_policy_period;
ALTER TABLE hcm_per_policy ADD CONSTRAINT ex_per_policy_period
 EXCLUDE USING gist (tenant_id WITH =,kind WITH =,policy_key WITH =,daterange(valid_from,valid_until,'[)') WITH &&)
 WHERE (state IN ('LEGACY','CONFIRMED'));

-- 除明确的状态、收口和审计列外，任何既有或后续新增内容列都保持原值。
CREATE OR REPLACE FUNCTION per_policy_content_unchanged(o hcm_per_policy,n hcm_per_policy)
 RETURNS boolean LANGUAGE sql IMMUTABLE AS $guard$
 SELECT (to_jsonb(o)-ARRAY['version','updated_at','valid_until','closed_by','state',
  'maker_binding_id','checker_binding_id','decision_at','voided_at'])
  IS NOT DISTINCT FROM (to_jsonb(n)-ARRAY['version','updated_at','valid_until','closed_by','state',
  'maker_binding_id','checker_binding_id','decision_at','voided_at'])
$guard$;

-- 任一实际业务引用都代表已经采用，后继引用也纳入保留链。
CREATE OR REPLACE FUNCTION per_policy_adopted(p hcm_per_policy)
 RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT EXISTS(SELECT FROM hcm_per_counter x WHERE x.tenant_id=p.tenant_id AND x.policy_id=p.id)
  OR EXISTS(SELECT FROM hcm_per_series x WHERE x.tenant_id=p.tenant_id AND x.policy_id=p.id)
  OR EXISTS(SELECT FROM hcm_per_registration x WHERE x.tenant_id=p.tenant_id AND x.template_id=p.id)
  OR EXISTS(SELECT FROM hcm_per_post_version x WHERE x.tenant_id=p.tenant_id AND (x.policy_id=p.id OR x.replaced_by=p.id))
  OR EXISTS(SELECT FROM hcm_per_capacity x WHERE x.tenant_id=p.tenant_id AND (x.policy_id=p.id OR x.superseded_by=p.id))
  OR EXISTS(SELECT FROM hcm_per_pay x WHERE x.tenant_id=p.tenant_id AND x.policy_id=p.id)
  OR EXISTS(SELECT FROM hcm_per_period_lock x WHERE x.tenant_id=p.tenant_id AND x.policy_id=p.id)
$guard$;

-- 版本只能由提交、决定、收口或作废各推进一次，恢复时也必须保留独立双人依据。
CREATE OR REPLACE FUNCTION per_policy_record(p hcm_per_policy) RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT CASE p.state
  WHEN 'LEGACY' THEN p.version=1+(p.closed_by IS NOT NULL)::int
   AND num_nonnulls(p.maker_binding_id,p.checker_binding_id,p.decision_at,p.voided_at)=0
  WHEN 'REQUESTED' THEN p.version=1 AND p.maker_binding_id IS NOT NULL
   AND num_nonnulls(p.checker_binding_id,p.decision_at,p.voided_at,p.closed_by)=0
  ELSE p.version=2+(p.closed_by IS NOT NULL)::int+(p.state='VOIDED')::int
   AND (p.state='CONFIRMED' OR p.closed_by IS NULL) AND (p.state='VOIDED')=(p.voided_at IS NOT NULL)
   AND p.decision_at IS NOT NULL AND EXISTS (
    SELECT FROM hcm_person_binding a JOIN hcm_person_binding b ON a.user_id<>b.user_id AND a.person_key<>b.person_key
    WHERE a.id=p.maker_binding_id AND b.id=p.checker_binding_id)
 END
$guard$;

-- 无收口记录只能是有效末版，或两份兼容期留下的首尾相接旧版。未核和作废不参与择期。
CREATE OR REPLACE FUNCTION per_policy_tail(p hcm_per_policy) RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT NOT EXISTS (SELECT FROM (
  SELECT q.state,q.valid_from FROM hcm_per_policy q
  WHERE (q.tenant_id,q.kind,q.policy_key)=(p.tenant_id,p.kind,p.policy_key)
   AND q.state IN ('LEGACY','CONFIRMED') AND q.valid_from>p.valid_from
  ORDER BY q.valid_from LIMIT 1) successor
 WHERE p.state<>'LEGACY' OR successor.state<>'LEGACY' OR p.valid_until IS DISTINCT FROM successor.valid_from)
$guard$;

-- 收口只指向最初的后继。后继已作废时，以同键、同日起更高版号找到实际生效版。
CREATE OR REPLACE FUNCTION per_policy_follows(p hcm_per_policy,n hcm_per_policy)
 RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT EXISTS (SELECT FROM hcm_per_policy first_version
  WHERE (first_version.tenant_id,first_version.kind,first_version.policy_key,first_version.id)=
   (p.tenant_id,p.kind,p.policy_key,p.closed_by)
   AND first_version.valid_from=p.valid_until AND first_version.revision_no>p.revision_no
   AND (first_version.tenant_id,first_version.kind,first_version.policy_key,first_version.valid_from)=
    (n.tenant_id,n.kind,n.policy_key,n.valid_from)
   AND (first_version.id=n.id OR
    (first_version.state='VOIDED' AND first_version.revision_no<n.revision_no)))
$guard$;

-- 既有收口和作废分别追溯已核准的跨日后继、同日起后继，不能仅凭状态字面值。
CREATE OR REPLACE FUNCTION per_policy_link(p hcm_per_policy) RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT (p.closed_by IS NULL AND p.state<>'VOIDED' AND
  (p.state NOT IN ('LEGACY','CONFIRMED') OR per_policy_tail(p))) OR EXISTS (
  SELECT FROM hcm_per_policy q WHERE (q.tenant_id,q.kind,q.policy_key)=(p.tenant_id,p.kind,p.policy_key)
   AND q.state='CONFIRMED' AND q.revision_no>p.revision_no AND
   ((p.closed_by IS NOT NULL AND q.valid_from=p.valid_until AND per_policy_follows(p,q))
    OR (p.state='VOIDED' AND p.valid_from=q.valid_from)))
$guard$;

-- 恢复可能先装数据再启用触发器。旧引用允许保留，未核准或已作废的引用必须隔离。
DO $adopted$
BEGIN
 IF EXISTS (SELECT FROM hcm_per_policy p WHERE NOT per_policy_record(p) OR NOT per_policy_link(p)) THEN
  RAISE EXCEPTION '政策缺少核准或换版依据' USING ERRCODE='23514',CONSTRAINT='ck_per_policy_record';
 END IF;
 IF EXISTS (SELECT FROM hcm_per_policy p WHERE p.state NOT IN ('LEGACY','CONFIRMED')
  AND per_policy_adopted(p)) THEN
  RAISE EXCEPTION '存量引用指向不可采用的政策' USING ERRCODE='23514',CONSTRAINT='ck_per_policy_adoption';
 END IF;
END
$adopted$;

-- 计数器换挂须在同一事务内先收口再核准。两个元组必须由本事务写入，不能事后补挂。
CREATE OR REPLACE FUNCTION per_counter_successor(enterprise bigint,prior bigint,chosen bigint)
 RETURNS boolean LANGUAGE sql VOLATILE AS $guard$
 SELECT EXISTS (SELECT FROM hcm_per_policy p JOIN hcm_per_policy q
  ON (q.tenant_id,q.kind,q.policy_key,q.id)=(p.tenant_id,p.kind,p.policy_key,p.closed_by)
  WHERE (p.tenant_id,p.id,q.id)=(enterprise,prior,chosen) AND p.kind='NUMBER'
   AND p.state IN ('LEGACY','CONFIRMED') AND q.state='CONFIRMED' AND p.valid_until=q.valid_from
   AND p.xmin=pg_current_xact_id()::xid AND q.xmin=pg_current_xact_id()::xid)
$guard$;

-- 同一引用一经写入就不得删改，模板和后继等可空列只允许首次登记。
CREATE OR REPLACE FUNCTION per_policy_keep() RETURNS trigger LANGUAGE plpgsql AS $guard$
DECLARE prior bigint := (to_jsonb(OLD)->>TG_ARGV[0])::bigint;
BEGIN
 IF prior IS NULL THEN RETURN coalesce(NEW,OLD); END IF;
 IF TG_OP='UPDATE' AND (NEW.tenant_id,NEW.id)=(OLD.tenant_id,OLD.id) THEN
  IF prior=(to_jsonb(NEW)->>TG_ARGV[0])::bigint THEN RETURN NEW; END IF;
  IF TG_TABLE_NAME='hcm_per_counter' THEN
   IF per_counter_successor(OLD.tenant_id,prior,NEW.policy_id) THEN RETURN NEW; END IF;
  END IF;
 END IF;
 RAISE EXCEPTION '政策采用历史不得移除或改挂' USING ERRCODE='23514',CONSTRAINT='ck_per_policy_history';
END
$guard$;

-- 新采用须与同版作废互斥。保留原历史引用时不重新授予采用资格。
CREATE OR REPLACE FUNCTION per_policy_reference() RETURNS trigger LANGUAGE plpgsql AS $guard$
DECLARE chosen bigint := (to_jsonb(NEW)->>TG_ARGV[0])::bigint; policy hcm_per_policy;
BEGIN
 IF chosen IS NULL OR (TG_OP='UPDATE' AND NEW.tenant_id=OLD.tenant_id
  AND chosen=(to_jsonb(OLD)->>TG_ARGV[0])::bigint) THEN RETURN NEW; END IF;
 -- 非键更新与共享锁互斥，防止并发作废和采用分别读到旧状态。
 SELECT * INTO policy FROM hcm_per_policy
  WHERE tenant_id=NEW.tenant_id AND id=chosen FOR SHARE;
 IF NOT FOUND THEN
  RAISE EXCEPTION '引用政策不存在' USING ERRCODE='23503';
 ELSIF policy.state<>'CONFIRMED' OR NOT per_policy_record(policy) THEN
  RAISE EXCEPTION '仅可新采用已核准政策' USING ERRCODE='23514',CONSTRAINT='ck_per_policy_adoption';
 END IF;
 RETURN NEW;
END
$guard$;

-- 与作废检查的七张引用表逐列对应；可空的后继政策与原政策分别核验。
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_counter
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_series
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');
CREATE OR REPLACE TRIGGER tr_per_keep_template_id BEFORE UPDATE OF id,tenant_id,template_id OR DELETE ON hcm_per_registration
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('template_id');
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_post_version
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');
CREATE OR REPLACE TRIGGER tr_per_keep_replaced_by BEFORE UPDATE OF id,tenant_id,replaced_by OR DELETE ON hcm_per_post_version
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('replaced_by');
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_capacity
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');
CREATE OR REPLACE TRIGGER tr_per_keep_superseded_by BEFORE UPDATE OF id,tenant_id,superseded_by OR DELETE ON hcm_per_capacity
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('superseded_by');
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_pay
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');
CREATE OR REPLACE TRIGGER tr_per_keep_policy_id BEFORE UPDATE OF id,tenant_id,policy_id OR DELETE ON hcm_per_period_lock
 FOR EACH ROW EXECUTE FUNCTION per_policy_keep('policy_id');

-- 只有新的政策编号需要验证采用资格并持有政策行共享锁。
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_counter
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_series
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,template_id ON hcm_per_registration
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('template_id');
-- 岗位、编制的历史行亦不得借替代字段采用已作废版本。
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_post_version
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');
CREATE OR REPLACE TRIGGER tr_per_policy_next BEFORE INSERT OR UPDATE OF tenant_id,replaced_by ON hcm_per_post_version
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('replaced_by');
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_capacity
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');
CREATE OR REPLACE TRIGGER tr_per_policy_next BEFORE INSERT OR UPDATE OF tenant_id,superseded_by ON hcm_per_capacity
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('superseded_by');
-- 待遇和期间闭锁都按各自采用的政策版本保存历史。
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_pay
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');
CREATE OR REPLACE TRIGGER tr_per_policy_use BEFORE INSERT OR UPDATE OF tenant_id,policy_id ON hcm_per_period_lock
 FOR EACH ROW EXECUTE FUNCTION per_policy_reference('policy_id');

-- 新核准版本必须接续已收口前版，同日起作废换版保留原收口链。
CREATE OR REPLACE FUNCTION per_policy_confirm(n hcm_per_policy) RETURNS void LANGUAGE plpgsql AS $guard$
DECLARE previous hcm_per_policy;
BEGIN
 -- 同键只有一个待核版本，锁定已有版本后同时复核其前后两个方向。
 PERFORM 1 FROM hcm_per_policy p WHERE (p.tenant_id,p.kind,p.policy_key)=(n.tenant_id,n.kind,n.policy_key)
  ORDER BY p.revision_no FOR UPDATE;
 SELECT * INTO previous FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.kind=n.kind
  AND p.policy_key=n.policy_key AND p.valid_from<n.valid_from AND p.state IN ('LEGACY','CONFIRMED')
  ORDER BY p.valid_from DESC,p.revision_no DESC LIMIT 1;
 IF previous.id IS NOT NULL AND NOT per_policy_follows(previous,n) THEN
  RAISE EXCEPTION '后继核准前必须精确收口前版' USING ERRCODE='23514';
 END IF;
 -- 不允许倒序补入，已作废的同日起版本也不能逆向使用较小版号。
 IF EXISTS(SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.kind,p.policy_key)=(n.tenant_id,n.kind,n.policy_key)
  AND ((p.valid_from>=n.valid_from AND p.state IN ('LEGACY','CONFIRMED'))
   OR (p.valid_from=n.valid_from AND p.state='VOIDED' AND p.revision_no>=n.revision_no))) THEN
  RAISE EXCEPTION '不得在有效后版之前补插，或绕过同日起作废' USING ERRCODE='23514';
 END IF;
END
$guard$;

-- 开放前版仅能向后继起日缩短一次，且不得夹带其他状态或内容变化。
CREATE OR REPLACE FUNCTION per_policy_close(o hcm_per_policy,n hcm_per_policy) RETURNS void LANGUAGE plpgsql AS $guard$
DECLARE successor hcm_per_policy;
BEGIN
 IF o.state NOT IN ('LEGACY','CONFIRMED') OR n.state<>o.state OR o.closed_by IS NOT NULL OR n.closed_by IS NULL
  OR n.valid_until IS NULL OR n.valid_until<=o.valid_from OR o.valid_until IS NOT NULL
  OR (n.maker_binding_id,n.checker_binding_id,n.decision_at,n.voided_at) IS DISTINCT FROM
     (o.maker_binding_id,o.checker_binding_id,o.decision_at,o.voided_at) THEN
  RAISE EXCEPTION '政策收口只能登记一次后继并缩短有效期' USING ERRCODE='23514';
 END IF;
 -- 收口先发生，此时后继必须仍为待核，提交时再检查最终决定。
 SELECT * INTO successor FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.id=n.closed_by;
 IF successor.id IS NULL OR successor.kind<>o.kind OR successor.policy_key<>o.policy_key
  OR successor.valid_from IS DISTINCT FROM n.valid_until OR successor.state<>'REQUESTED' OR successor.revision_no<=o.revision_no THEN
  RAISE EXCEPTION '收口后继必须同键且从截止日起生效' USING ERRCODE='23514';
 END IF;
END
$guard$;

-- 采用只持共享锁。作废拿到同一行的排他锁后，用新的语句快照核查所有引用。
CREATE OR REPLACE FUNCTION per_policy_unused(p hcm_per_policy) RETURNS boolean LANGUAGE plpgsql VOLATILE AS $guard$
BEGIN
 IF current_setting('transaction_isolation')<>'read committed' OR p.closed_by IS NOT NULL THEN
  RETURN false;
 END IF;
 PERFORM 1 FROM hcm_per_policy WHERE (tenant_id,id)=(p.tenant_id,p.id) FOR UPDATE;
 -- 前版对本版的收口指针是换版依据，真实采用由七张引用表判定。
 RETURN FOUND AND NOT per_policy_adopted(p);
END
$guard$;

-- 状态机只接受双人核准或拒绝，以及未采用版本的受控作废。
CREATE OR REPLACE FUNCTION per_policy_transition(o hcm_per_policy,n hcm_per_policy) RETURNS void LANGUAGE plpgsql AS $guard$
BEGIN
 IF o.state='REQUESTED' AND n.state IN ('CONFIRMED','DECLINED') AND n.maker_binding_id=o.maker_binding_id
  AND n.maker_binding_id IS NOT NULL AND n.checker_binding_id IS NOT NULL AND n.checker_binding_id<>n.maker_binding_id
  AND EXISTS (SELECT FROM hcm_person_binding a JOIN hcm_person_binding b ON a.user_id<>b.user_id
   AND a.person_key<>b.person_key WHERE a.id=n.maker_binding_id AND b.id=n.checker_binding_id)
  AND n.decision_at IS NOT NULL AND n.voided_at IS NULL AND (n.valid_until,n.closed_by) IS NOT DISTINCT FROM (o.valid_until,o.closed_by) THEN
  IF n.state='CONFIRMED' THEN PERFORM per_policy_confirm(n); END IF;
  RETURN;
 END IF;
 -- 作废只补记时间，保留原双人核准证据及有效期。
 IF o.state='CONFIRMED' AND n.state='VOIDED' AND n.voided_at IS NOT NULL AND o.closed_by IS NULL
  AND (n.valid_until,n.closed_by,n.maker_binding_id,n.checker_binding_id,n.decision_at) IS NOT DISTINCT FROM
      (o.valid_until,o.closed_by,o.maker_binding_id,o.checker_binding_id,o.decision_at)
  AND per_policy_unused(o) THEN RETURN;
 END IF;
 RAISE EXCEPTION '政策状态变更不符合核准或作废约束' USING ERRCODE='23514';
END
$guard$;

-- 同名函数统一入口，所有更新先验版本和内容，再分流到收口或状态机。
CREATE OR REPLACE FUNCTION check_per_policy_version() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION '不得删除政策历史' USING ERRCODE='23514'; END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.state<>'REQUESTED' OR NOT per_policy_record(NEW) THEN
   RAISE EXCEPTION '新政策必须先提交待核版本' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END IF;
 -- 收口和决定都只能基于上一份不可变内容推进一版。
 IF NEW.version<>OLD.version+1 OR NOT per_policy_content_unchanged(OLD,NEW) THEN
  RAISE EXCEPTION '核准政策内容不得改写' USING ERRCODE='23514';
 END IF;
 IF NEW.state=OLD.state AND (NEW.valid_until,NEW.closed_by) IS DISTINCT FROM (OLD.valid_until,OLD.closed_by) THEN
  PERFORM per_policy_close(OLD,NEW); RETURN NEW;
 END IF;
 PERFORM per_policy_transition(OLD,NEW);
 RETURN NEW;
END
$guard$;

-- 去掉旧列监听并覆盖全部更新列，重装不会叠加触发器。
DROP TRIGGER IF EXISTS tr_per_policy_version ON hcm_per_policy;
CREATE TRIGGER tr_per_policy_version BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_policy
 FOR EACH ROW EXECUTE FUNCTION check_per_policy_version();

-- 独立提交前版收口或作废会造成择期空窗，推迟到提交阶段核准实际后继。
CREATE OR REPLACE FUNCTION per_policy_continuity() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
 -- 同事务若又发生同日起更正，原收口与重启均追溯最终有效版。
 IF NEW.closed_by IS DISTINCT FROM OLD.closed_by AND NOT per_policy_link(NEW) THEN
  RAISE EXCEPTION '未核准后继不能收口' USING ERRCODE='23514';
 END IF;
 IF NEW.state='VOIDED' AND (per_policy_adopted(NEW) OR NOT per_policy_link(NEW)) THEN
  RAISE EXCEPTION '同日起替换须核准新版本' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END
$guard$;

-- 仅在内容不可变、未采用且新版本已就绪时，才可对旧版作废换版。
DROP TRIGGER IF EXISTS tr_per_policy_continuity ON hcm_per_policy;
CREATE CONSTRAINT TRIGGER tr_per_policy_continuity AFTER UPDATE ON hcm_per_policy
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_policy_continuity();
