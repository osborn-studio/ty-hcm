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

-- 新核准版本必须接续已收口前版，同日起作废换版保留原收口链。
CREATE OR REPLACE FUNCTION per_policy_confirm(n hcm_per_policy) RETURNS void LANGUAGE plpgsql AS $guard$
DECLARE previous hcm_per_policy; replacement hcm_per_policy;
BEGIN
 SELECT * INTO replacement FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.kind=n.kind
  AND p.policy_key=n.policy_key AND p.valid_from=n.valid_from AND p.state='VOIDED' ORDER BY p.revision_no DESC LIMIT 1;
 SELECT * INTO previous FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.kind=n.kind
  AND p.policy_key=n.policy_key AND p.valid_from<n.valid_from AND p.state IN ('LEGACY','CONFIRMED')
  ORDER BY p.valid_from DESC,p.revision_no DESC LIMIT 1;
 IF previous.id IS NOT NULL AND (previous.valid_until IS DISTINCT FROM n.valid_from
  OR previous.closed_by IS DISTINCT FROM coalesce(replacement.id,n.id)) THEN
  RAISE EXCEPTION '后继核准前必须精确收口前版' USING ERRCODE='23514';
 END IF;
 IF EXISTS(SELECT FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.kind=n.kind
  AND p.policy_key=n.policy_key AND p.id<>n.id AND p.valid_from=n.valid_from AND p.state IN ('LEGACY','CONFIRMED')) THEN
  RAISE EXCEPTION '同日起有效政策必须先作废未采用旧版' USING ERRCODE='23514';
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
 SELECT * INTO successor FROM hcm_per_policy p WHERE p.tenant_id=n.tenant_id AND p.id=n.closed_by;
 IF successor.id IS NULL OR successor.kind<>o.kind OR successor.policy_key<>o.policy_key
  OR successor.valid_from IS DISTINCT FROM n.valid_until OR successor.state<>'REQUESTED' OR successor.revision_no<=o.revision_no THEN
  RAISE EXCEPTION '收口后继必须同键且从截止日起生效' USING ERRCODE='23514';
 END IF;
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
 IF o.state='CONFIRMED' AND n.state='VOIDED' AND n.voided_at IS NOT NULL AND o.closed_by IS NULL
  AND (n.valid_until,n.closed_by,n.maker_binding_id,n.checker_binding_id,n.decision_at) IS NOT DISTINCT FROM
      (o.valid_until,o.closed_by,o.maker_binding_id,o.checker_binding_id,o.decision_at)
  AND NOT per_policy_adopted(o) AND NOT EXISTS(SELECT FROM hcm_per_policy p WHERE p.tenant_id=o.tenant_id AND p.closed_by=o.id) THEN RETURN;
 END IF;
 RAISE EXCEPTION '政策状态变更不符合核准或作废约束' USING ERRCODE='23514';
END
$guard$;

-- 同名函数统一入口，所有更新先验版本和内容，再分流到收口或状态机。
CREATE OR REPLACE FUNCTION check_per_policy_version() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
 IF TG_OP='DELETE' THEN
  RAISE EXCEPTION '不得删除政策历史' USING ERRCODE='23514';
 ELSIF TG_OP='INSERT' THEN
  IF NEW.state<>'REQUESTED' OR NEW.version<>1 OR NEW.maker_binding_id IS NULL
   OR num_nonnulls(NEW.checker_binding_id,NEW.closed_by,NEW.decision_at,NEW.voided_at)>0 THEN
   RAISE EXCEPTION '新政策必须先提交待核版本' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END IF;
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
 IF NEW.closed_by IS DISTINCT FROM OLD.closed_by AND NOT EXISTS (
 SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.kind,p.policy_key,p.id)=
 (NEW.tenant_id,NEW.kind,NEW.policy_key,NEW.closed_by)
 AND p.valid_from=NEW.valid_until AND p.state='CONFIRMED') THEN
  RAISE EXCEPTION '未核准后继不能收口' USING ERRCODE='23514';
 END IF;
 IF NEW.state='VOIDED' AND NOT EXISTS (
 SELECT FROM hcm_per_policy p WHERE (p.tenant_id,p.kind,p.policy_key,p.valid_from)=
 (NEW.tenant_id,NEW.kind,NEW.policy_key,NEW.valid_from)
 AND p.id<>NEW.id AND p.state='CONFIRMED' AND p.revision_no>NEW.revision_no) THEN
  RAISE EXCEPTION '同日起替换须核准新版本' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END
$guard$;

-- 仅在内容不可变、未采用且新版本已就绪时，才可对旧版作废换版。
DROP TRIGGER IF EXISTS tr_per_policy_continuity ON hcm_per_policy;
CREATE CONSTRAINT TRIGGER tr_per_policy_continuity AFTER UPDATE ON hcm_per_policy
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION per_policy_continuity();
