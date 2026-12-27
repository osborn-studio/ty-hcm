-- 仅在已锁定的保护增量里放行带凭据的零天退额，保留原段、起日和单位。
ALTER TABLE hcm_per_seat DROP CONSTRAINT IF EXISTS ck_per_seat;
ALTER TABLE hcm_per_seat ADD CONSTRAINT ck_per_seat
            CHECK (id>0 AND version>0 AND segment_no ~ '[^[:space:]]' AND quota_key ~ '[^[:space:]]'
                AND unit_key ~ '[^[:space:]]' AND occupancy_key ~ '[^[:space:]]' AND share_key ~ '[^[:space:]]'
                AND per_valid_quantity(amount) AND (valid_until IS NULL OR valid_from<valid_until
                  OR (state='RELEASED' AND segment_id IS NOT NULL AND release_ref IS NOT NULL
                      AND released_at IS NOT NULL AND valid_from=valid_until))
                AND ((state='HELD' AND segment_id IS NULL AND release_ref IS NULL AND released_at IS NULL)
                  OR (state='USED' AND segment_id IS NOT NULL AND release_ref IS NULL AND released_at IS NULL)
                  OR (state='RELEASED' AND release_ref IS NOT NULL AND release_ref ~ '[^[:space:]]' AND released_at IS NOT NULL)));

-- 普通流转保留原段、起日及核准单位，只有实际释放才能收短已用期间。
CREATE OR REPLACE FUNCTION per_seat_transition(prior hcm_per_seat, fresh hcm_per_seat)
RETURNS boolean LANGUAGE sql STABLE AS $transition$
 SELECT prior.state<>'RELEASED'
   AND (fresh.valid_until IS DISTINCT FROM fresh.valid_from OR (prior.state='USED' AND fresh.state='RELEASED'))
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
 IF TG_OP='DELETE' OR (TG_OP='INSERT' AND (NEW.superseded_by IS NOT NULL OR NEW.valid_until=NEW.valid_from)) THEN
  RAISE EXCEPTION '席位原件必须留存' USING ERRCODE='23514';
 ELSIF TG_OP='INSERT' THEN
  RETURN NEW;
 END IF;
 -- 预占重切要先正常释放，不能用替代绕开状态流转。
 IF OLD.valid_until=OLD.valid_from OR OLD.superseded_by IS NOT NULL OR NEW.version<>OLD.version+1 OR
    (CASE WHEN NEW.superseded_by IS NULL THEN NOT per_seat_transition(OLD,NEW)
    ELSE OLD.segment_id IS NULL OR OLD.revision_id=NEW.superseded_by OR
     (to_jsonb(NEW)-'version'-'updated_at'-'superseded_by') <>
     (to_jsonb(OLD)-'version'-'updated_at'-'superseded_by') END) THEN
  RAISE EXCEPTION '不得改写席位历史或核准归属' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END
$guard$;
