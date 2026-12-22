-- 0008 雇佣、主职时间线、依据及名额，沿用 0007 的企业级永久人员。
-- 直接核对份额原文，与 orgfacts 的十进制语法和有效数字限制一致。
CREATE OR REPLACE FUNCTION per_valid_quantity(amount text) RETURNS boolean
    LANGUAGE sql IMMUTABLE STRICT AS $decimal$
    SELECT amount ~ '^(0|[1-9][0-9]*)([.][0-9]{1,8})?$'
        AND length(ltrim(replace(amount,'.',''),'0'))<=20;
$decimal$;

DO $employment$
BEGIN
    -- 雇佣关系必须有本企业的原始档案和真实的办理修订。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_employment'::regclass AND conname='fk_per_employment_person') THEN
        ALTER TABLE hcm_per_employment ADD CONSTRAINT fk_per_employment_person
            FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id);
    END IF;

    -- 用工关系的批准凭据与雇佣号不跨企业，首日和末日须有序。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_employment'::regclass AND conname='ck_per_employment') THEN
        ALTER TABLE hcm_per_employment ADD CONSTRAINT ck_per_employment
            CHECK (id>0 AND version>0 AND last_event_id>0 AND employment_no ~ '[^[:space:]]'
                AND employer_key ~ '[^[:space:]]' AND relation_kind ~ '[^[:space:]]'
                AND relation_proof ~ '[^[:space:]]' AND (exit_ref IS NULL OR exit_ref ~ '[^[:space:]]')
                AND (valid_until IS NULL OR valid_from<valid_until));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_employment'::regclass AND conname='fk_per_employment_revision') THEN
        ALTER TABLE hcm_per_employment ADD CONSTRAINT fk_per_employment_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;

    -- 同一雇佣的当前主职半开区间排他，平台组织和修订均限定企业。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='ck_per_segment') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT ck_per_segment
            CHECK (id>0 AND version>0 AND segment_no ~ '[^[:space:]]'
                AND kind IN ('PRIMARY','PART_TIME','SECONDMENT') AND org_id BETWEEN 1 AND 4294967295
                AND worksite_key ~ '[^[:space:]]' AND site_zone ~ '[^[:space:]]' AND position_key ~ '[^[:space:]]'
                AND share_key ~ '[^[:space:]]' AND quota_key ~ '[^[:space:]]' AND occupancy_key ~ '[^[:space:]]'
                AND pay_group ~ '[^[:space:]]' AND payor_key ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]'
                AND currency ~ '^[A-Z]{3}$' AND (valid_until IS NULL OR valid_from<valid_until)
                AND (replaced_by IS NULL OR replaced_by>0) AND per_valid_quantity(fte));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_revision') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT fk_per_segment_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_org') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT fk_per_segment_org
            FOREIGN KEY (tenant_id,org_id) REFERENCES sys_org_units(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_employment') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT fk_per_segment_employment
            FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='ex_per_segment_primary') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT ex_per_segment_primary
            EXCLUDE USING gist (tenant_id WITH =,employment_id WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&)
            WHERE (replaced_by IS NULL AND kind='PRIMARY');
    END IF;

    -- 支援只可引用同雇佣的其他任职段，派出关系在提交时核对整段。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='ck_per_segment_support') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT ck_per_segment_support
            CHECK ((kind='SECONDMENT')=(parent_id IS NOT NULL) AND parent_id IS DISTINCT FROM id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_segment'::regclass AND conname='fk_per_segment_support') THEN
        ALTER TABLE hcm_per_segment ADD CONSTRAINT fk_per_segment_support
            FOREIGN KEY (tenant_id,employment_id,parent_id) REFERENCES hcm_per_segment(tenant_id,employment_id,id);
    END IF;

    -- 任职依据可分期换版。责任与成本有多个来源，按职责、来源和成本中心另核。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_basis'::regclass AND conname='fk_per_basis_revision') THEN
        ALTER TABLE hcm_per_basis ADD CONSTRAINT fk_per_basis_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_basis'::regclass AND conname='fk_per_basis_segment') THEN
        ALTER TABLE hcm_per_basis ADD CONSTRAINT fk_per_basis_segment
            FOREIGN KEY (tenant_id,segment_id) REFERENCES hcm_per_segment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_basis'::regclass AND conname='ck_per_basis') THEN
        ALTER TABLE hcm_per_basis ADD CONSTRAINT ck_per_basis
            CHECK (id>0 AND source_version>0 AND kind IN ('ORG','POSITION','QUOTA','PAY_GROUP','RESPONSIBILITY','COST')
                AND source_key ~ '[^[:space:]]' AND object_key ~ '[^[:space:]]' AND evidence ~ '[^[:space:]]'
                AND jsonb_typeof(facts)='object' AND facts<>'{}'::jsonb AND digest ~ '^[0-9a-fA-F]{64}$'
                AND (valid_until IS NULL OR valid_from<valid_until) AND (replaced_by IS NULL OR replaced_by>0));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_basis'::regclass AND conname='ex_per_basis_current') THEN
        ALTER TABLE hcm_per_basis ADD CONSTRAINT ex_per_basis_current
            EXCLUDE USING gist (tenant_id WITH =,segment_id WITH =,kind WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&)
            WHERE (replaced_by IS NULL AND kind IN ('ORG','POSITION','QUOTA','PAY_GROUP'));
    END IF;

    -- 同一雇佣的各属性轴分别排他，试用状态与职级可在同日生效。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_term'::regclass AND conname='fk_per_term_revision') THEN
        ALTER TABLE hcm_per_term ADD CONSTRAINT fk_per_term_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_term'::regclass AND conname='fk_per_term_employment') THEN
        ALTER TABLE hcm_per_term ADD CONSTRAINT fk_per_term_employment
            FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_term'::regclass AND conname='ck_per_term') THEN
        ALTER TABLE hcm_per_term ADD CONSTRAINT ck_per_term
            CHECK (id>0 AND axis IN ('STATUS','GRADE','PAY_BASIS')
                AND value_key ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]'
                AND (axis<>'STATUS' OR value_key IN ('PROBATION','REGULAR'))
                AND (valid_until IS NULL OR valid_from<valid_until) AND (replaced_by IS NULL OR replaced_by>0));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_term'::regclass AND conname='ex_per_term_current') THEN
        ALTER TABLE hcm_per_term ADD CONSTRAINT ex_per_term_current
            EXCLUDE USING gist (tenant_id WITH =,employment_id WITH =,axis WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&) WHERE (replaced_by IS NULL);
    END IF;

    -- 按批准名额中的单位及期间互斥。释放真实占用仍保留使用过的期间。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_seat'::regclass AND conname='ex_per_seat_unit') THEN
        ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_unit
            EXCLUDE USING gist (tenant_id WITH =,quota_key WITH =,unit_key WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&)
            WHERE (state IN ('HELD','USED') OR segment_id IS NOT NULL);
    END IF;

    -- 段号随实占段一并验证。释放预占不产生虚假的实际任职记录。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_seat'::regclass AND conname='fk_per_seat_revision') THEN
        ALTER TABLE hcm_per_seat ADD CONSTRAINT fk_per_seat_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_seat'::regclass AND conname='fk_per_seat_segment') THEN
        ALTER TABLE hcm_per_seat ADD CONSTRAINT fk_per_seat_segment
            FOREIGN KEY (tenant_id,segment_id,segment_no) REFERENCES hcm_per_segment(tenant_id,id,segment_no);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_seat'::regclass AND conname='ck_per_seat') THEN
        ALTER TABLE hcm_per_seat ADD CONSTRAINT ck_per_seat
            CHECK (id>0 AND version>0 AND segment_no ~ '[^[:space:]]' AND quota_key ~ '[^[:space:]]'
                AND unit_key ~ '[^[:space:]]' AND occupancy_key ~ '[^[:space:]]' AND share_key ~ '[^[:space:]]'
                AND per_valid_quantity(amount) AND (valid_until IS NULL OR valid_from<valid_until)
                AND ((state='HELD' AND segment_id IS NULL AND release_ref IS NULL AND released_at IS NULL)
                  OR (state='USED' AND segment_id IS NOT NULL AND release_ref IS NULL AND released_at IS NULL)
                  OR (state='RELEASED' AND release_ref IS NOT NULL AND release_ref ~ '[^[:space:]]' AND released_at IS NOT NULL)));
    END IF;
END
$employment$;

-- 统一串行检查同一雇佣的最终有效主职并集。半开区间首尾相接会自动合并。
CREATE OR REPLACE FUNCTION check_per_timeline() RETURNS trigger LANGUAGE plpgsql AS $timeline$
DECLARE
    enterprise bigint;
    employment bigint;
    duration daterange;
    active datemultirange;
BEGIN
    IF TG_TABLE_NAME='hcm_per_employment' THEN
        enterprise:=NEW.tenant_id;
        employment:=NEW.id;
    ELSIF TG_OP='DELETE' THEN
        enterprise:=OLD.tenant_id;
        employment:=OLD.employment_id;
    ELSE
        enterprise:=NEW.tenant_id;
        employment:=NEW.employment_id;
    END IF;
    SELECT daterange(valid_from,valid_until,'[)') INTO duration
    FROM hcm_per_employment WHERE tenant_id=enterprise AND id=employment FOR UPDATE;
    SELECT range_agg(daterange(valid_from,valid_until,'[)')) INTO active FROM hcm_per_segment
    WHERE tenant_id=enterprise AND employment_id=employment AND kind='PRIMARY' AND replaced_by IS NULL;
    IF duration IS NULL OR active IS DISTINCT FROM datemultirange(duration) THEN
        RAISE EXCEPTION '主职必须完整覆盖雇佣期间' USING ERRCODE='23514';
    END IF;
    -- 防止通过重绑任职段在原雇佣中留下未被核验的空档。
    IF TG_TABLE_NAME='hcm_per_segment' AND TG_OP='UPDATE' THEN
        IF (OLD.tenant_id,OLD.employment_id) IS DISTINCT FROM (NEW.tenant_id,NEW.employment_id) THEN
            RAISE EXCEPTION '任职段不能转属其他雇佣' USING ERRCODE='23514';
        END IF;
    END IF;
    -- 检查派出和接收两侧的最终状态。只比较十进制值，允许 1 和 1.0 表示同一份额。
    IF EXISTS (
        SELECT FROM hcm_per_segment s
        LEFT JOIN hcm_per_segment p ON p.tenant_id=s.tenant_id
            AND p.employment_id=s.employment_id AND p.id=s.parent_id
        WHERE s.tenant_id=enterprise AND s.employment_id=employment AND s.replaced_by IS NULL
        AND (NOT duration @> daterange(s.valid_from,s.valid_until,'[)') OR
            (s.kind='SECONDMENT' AND (p.id IS NULL OR p.kind='SECONDMENT' OR p.replaced_by IS NOT NULL
            OR NOT daterange(p.valid_from,p.valid_until,'[)') @> daterange(s.valid_from,s.valid_until,'[)')
            OR (s.share_key,s.fte::numeric,s.pay_group,s.payor_key,s.currency)
                IS DISTINCT FROM (p.share_key,p.fte::numeric,p.pay_group,p.payor_key,p.currency))))
    ) THEN
        RAISE EXCEPTION '任职越界或派出依据不符' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END
$timeline$;

-- 在事务结束后核对最终状态，允许同一笔调动先关闭原段再新增下一段。
DO $triggers$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_employment'::regclass AND tgname='tr_per_employment_timeline') THEN
        CREATE CONSTRAINT TRIGGER tr_per_employment_timeline AFTER INSERT OR UPDATE ON hcm_per_employment
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_timeline();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_segment'::regclass AND tgname='tr_per_segment_timeline') THEN
        CREATE CONSTRAINT TRIGGER tr_per_segment_timeline AFTER INSERT OR UPDATE OR DELETE ON hcm_per_segment
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_timeline();
    END IF;
END
$triggers$;

-- 保留版本及来源以支持更正回查。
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
    )) THEN
        RAISE EXCEPTION '须以原单的核准更正修订替代' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_basis'::regclass AND tgname='tr_per_basis_history') THEN
        CREATE TRIGGER tr_per_basis_history BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_basis
            FOR EACH ROW EXECUTE FUNCTION check_per_effective_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_term'::regclass AND tgname='tr_per_term_history') THEN
        CREATE TRIGGER tr_per_term_history BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_term
            FOR EACH ROW EXECUTE FUNCTION check_per_effective_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_segment'::regclass AND tgname='tr_per_segment_history') THEN
        CREATE TRIGGER tr_per_segment_history BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_segment
            FOR EACH ROW EXECUTE FUNCTION check_per_effective_history();
    END IF;
END
$bind$;

-- 原始占用持久保留，释放有据可查。
CREATE OR REPLACE FUNCTION check_per_seat_history() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' OR OLD.state='RELEASED' THEN
        RAISE EXCEPTION '占用与释放记录须留存' USING ERRCODE='23514';
    END IF;
    -- 版本、核准单位与原单不可任意更换。实占可结束，但不可缩去全部历史或退回预占。
    IF NEW.version<>OLD.version+1 OR
       (OLD.tenant_id,OLD.id,OLD.origin_book_id,OLD.revision_id,OLD.segment_no,OLD.quota_key,
        OLD.unit_key,OLD.share_key,OLD.occupancy_key,OLD.amount,OLD.valid_from)
        IS DISTINCT FROM
       (NEW.tenant_id,NEW.id,NEW.origin_book_id,NEW.revision_id,NEW.segment_no,NEW.quota_key,
        NEW.unit_key,NEW.share_key,NEW.occupancy_key,NEW.amount,NEW.valid_from)
       OR (OLD.state='USED' AND (OLD.segment_id IS DISTINCT FROM NEW.segment_id OR NEW.state='HELD'))
       OR (OLD.state='HELD' AND NEW.state='RELEASED' AND NEW.segment_id IS NOT NULL) THEN
        RAISE EXCEPTION '不得改写已核准的占用归属或版本' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_seat'::regclass AND tgname='tr_per_seat_history') THEN
        CREATE TRIGGER tr_per_seat_history BEFORE UPDATE OR DELETE ON hcm_per_seat
            FOR EACH ROW EXECUTE FUNCTION check_per_seat_history();
    END IF;
END
$bind$;

-- 实占期间与凭据在提交时双向核验，调动允许在一个事务内同步关闭原段和名额。
CREATE OR REPLACE FUNCTION check_per_seat_owner() RETURNS trigger LANGUAGE plpgsql AS $owner$
BEGIN
    IF TG_TABLE_NAME='hcm_per_seat' THEN
        IF NEW.segment_id IS NULL THEN
            RETURN NULL;
        END IF;
        PERFORM 1 FROM hcm_per_segment WHERE tenant_id=NEW.tenant_id AND id=NEW.segment_id FOR UPDATE;
    END IF;
    IF EXISTS (
        SELECT FROM hcm_per_seat u
        JOIN hcm_per_segment s ON (s.tenant_id,s.id)=(u.tenant_id,u.segment_id)
        WHERE u.tenant_id=NEW.tenant_id AND u.segment_no=NEW.segment_no
          AND (s.kind='SECONDMENT' OR (u.quota_key,u.occupancy_key,u.share_key)
                IS DISTINCT FROM (s.quota_key,s.occupancy_key,s.share_key)
            OR NOT daterange(s.valid_from,s.valid_until,'[)') @> daterange(u.valid_from,u.valid_until,'[)'))
    ) THEN
        RAISE EXCEPTION '实占应指向有效的派出任职及其批准单位' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END
$owner$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_seat'::regclass AND tgname='tr_per_seat_owner') THEN
        CREATE CONSTRAINT TRIGGER tr_per_seat_owner AFTER INSERT OR UPDATE ON hcm_per_seat
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_seat_owner();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_segment'::regclass AND tgname='tr_per_segment_owner') THEN
        CREATE CONSTRAINT TRIGGER tr_per_segment_owner AFTER UPDATE ON hcm_per_segment
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_seat_owner();
    END IF;
END
$bind$;
