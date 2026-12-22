-- 0009 人事受理、来源与交接。仅扩展人事受理域，保留旧命令及事件。
-- 只有字面前缀 PER_ 的命令采用企业、账套、身份、动作和请求号防重。
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_per_request ON hcm_command
    (tenant_id,book_id,actor_key,action_code,request_key)
    WHERE book_id IS NOT NULL AND left(action_code,4)='PER_';

DO $effect$
BEGIN
    -- 在办来源只认本企业本账套修订，释放和采用均需有实际结束时刻。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_claim'::regclass AND conname='fk_per_claim_book') THEN
        ALTER TABLE hcm_per_claim ADD CONSTRAINT fk_per_claim_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_claim'::regclass AND conname='fk_per_claim_revision') THEN
        ALTER TABLE hcm_per_claim ADD CONSTRAINT fk_per_claim_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_claim'::regclass AND conname='ck_per_claim') THEN
        ALTER TABLE hcm_per_claim ADD CONSTRAINT ck_per_claim
            CHECK (id>0 AND source_system ~ '[^[:space:]]' AND source_kind ~ '[^[:space:]]'
                AND source_key ~ '[^[:space:]]' AND source_version ~ '[^[:space:]]' AND digest ~ '^[0-9a-fA-F]{64}$'
                AND version>0 AND state IN ('OPEN','APPLIED','RELEASED')
                AND (state='OPEN')=(closed_at IS NULL));
    END IF;

    -- 生效来源和执行指令必须属于当前企业与同一办理账套。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_effect'::regclass AND conname='fk_per_effect_book') THEN
        ALTER TABLE hcm_per_effect ADD CONSTRAINT fk_per_effect_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_effect'::regclass AND conname='fk_per_effect_revision') THEN
        ALTER TABLE hcm_per_effect ADD CONSTRAINT fk_per_effect_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_effect'::regclass AND conname='fk_per_effect_execution') THEN
        ALTER TABLE hcm_per_effect ADD CONSTRAINT fk_per_effect_execution
            FOREIGN KEY (tenant_id,book_id,execution_id) REFERENCES hcm_execution(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_effect'::regclass AND conname='ck_per_effect') THEN
        ALTER TABLE hcm_per_effect ADD CONSTRAINT ck_per_effect
            CHECK (id>0 AND source_system ~ '[^[:space:]]' AND source_kind ~ '[^[:space:]]'
                AND source_key ~ '[^[:space:]]' AND source_version ~ '[^[:space:]]' AND digest ~ '^[0-9a-fA-F]{64}$'
                AND result_ref ~ '[^[:space:]]');
    END IF;

    -- 人事办理必须选账。原平台命令继续保留无账套受理方式。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_command'::regclass AND conname='ck_per_request_book') THEN
        ALTER TABLE hcm_command ADD CONSTRAINT ck_per_request_book
            CHECK (left(action_code,4)<>'PER_' OR book_id IS NOT NULL);
    END IF;

    -- 受控前后像留存引用，受理及审批必须与当前账套相符。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_change'::regclass AND conname='fk_per_change_book') THEN
        ALTER TABLE hcm_per_change ADD CONSTRAINT fk_per_change_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_change'::regclass AND conname='fk_per_change_revision') THEN
        ALTER TABLE hcm_per_change ADD CONSTRAINT fk_per_change_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_change'::regclass AND conname='fk_per_change_command') THEN
        ALTER TABLE hcm_per_change ADD CONSTRAINT fk_per_change_command
            FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_change'::regclass AND conname='fk_per_change_event') THEN
        ALTER TABLE hcm_per_change ADD CONSTRAINT fk_per_change_event
            FOREIGN KEY (tenant_id,event_id) REFERENCES hcm_event(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_change'::regclass AND conname='ck_per_change') THEN
        ALTER TABLE hcm_per_change ADD CONSTRAINT ck_per_change
            CHECK (id>0 AND object_id>0 AND object_version>0 AND object_kind ~ '[^[:space:]]'
                AND after_ref ~ '[^[:space:]]' AND (before_ref IS NULL OR before_ref ~ '[^[:space:]]'));
    END IF;

    -- 雇佣以企业为界，授予命令以原账套为界。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_access_link'::regclass AND conname='fk_per_access_link_book') THEN
        ALTER TABLE hcm_per_access_link ADD CONSTRAINT fk_per_access_link_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_access_link'::regclass AND conname='fk_per_access_command') THEN
        ALTER TABLE hcm_per_access_link ADD CONSTRAINT fk_per_access_command
            FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_access_link'::regclass AND conname='fk_per_access_employment') THEN
        ALTER TABLE hcm_per_access_link ADD CONSTRAINT fk_per_access_employment
            FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_access_link'::regclass AND conname='ck_per_access_link') THEN
        ALTER TABLE hcm_per_access_link ADD CONSTRAINT ck_per_access_link
            CHECK (id>0 AND version>0 AND grant_row_id>0 AND proof_ref ~ '[^[:space:]]'
                AND kind IN ('ASSIGNMENT','DIRECT_GRANT','DELEGATION'));
    END IF;

    -- 交接补差指回同账原件。确认回执不可空，未确认不伪造成功结果。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='fk_per_handoff_book') THEN
        ALTER TABLE hcm_per_handoff ADD CONSTRAINT fk_per_handoff_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='fk_per_handoff_revision') THEN
        ALTER TABLE hcm_per_handoff ADD CONSTRAINT fk_per_handoff_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='fk_per_handoff_job') THEN
        ALTER TABLE hcm_per_handoff ADD CONSTRAINT fk_per_handoff_job
            FOREIGN KEY (tenant_id,employment_id) REFERENCES hcm_per_employment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='fk_per_handoff_prior') THEN
        ALTER TABLE hcm_per_handoff ADD CONSTRAINT fk_per_handoff_prior
            FOREIGN KEY (tenant_id,book_id,prior_id) REFERENCES hcm_per_handoff(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_handoff'::regclass AND conname='ck_per_handoff') THEN
        ALTER TABLE hcm_per_handoff ADD CONSTRAINT ck_per_handoff
            CHECK (id>0 AND version>0 AND attempt>=0 AND prior_id IS DISTINCT FROM id
                AND kind ~ '[^[:space:]]' AND source_item ~ '[^[:space:]]' AND period_key ~ '[^[:space:]]'
                AND owner_key ~ '[^[:space:]]' AND instruction_key ~ '[^[:space:]]' AND payload_ref ~ '[^[:space:]]'
                AND state IN ('PENDING','CHECKING','CONFIRMED','MANUAL')
                AND (state='CONFIRMED')=(receipt_ref IS NOT NULL)
                AND (receipt_ref IS NULL OR receipt_ref ~ '[^[:space:]]'));
    END IF;
END
$effect$;

-- 只在原受理上结束登记，其他业务变更另立修订。
CREATE OR REPLACE FUNCTION check_per_claim_state() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' OR (TG_OP='INSERT' AND NEW.state<>'OPEN') THEN
        RAISE EXCEPTION '来源必须从在办登记开始并保留历史' USING ERRCODE='23514';
    END IF;
    IF TG_OP='UPDATE' AND (OLD.state<>'OPEN' OR NEW.state='OPEN' OR NEW.version<>OLD.version+1
        OR (to_jsonb(OLD)-'state'-'closed_at'-'updated_at'-'version')
          IS DISTINCT FROM (to_jsonb(NEW)-'state'-'closed_at'-'updated_at'-'version')) THEN
        RAISE EXCEPTION '不得覆盖来源版本或重开旧受理' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_claim'::regclass AND tgname='tr_per_claim_state') THEN
        CREATE TRIGGER tr_per_claim_state BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_claim
            FOR EACH ROW EXECUTE FUNCTION check_per_claim_state();
    END IF;
END
$bind$;

-- 生效记录永久保留原始执行与回执引用。
CREATE OR REPLACE FUNCTION check_per_effect_history() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    RAISE EXCEPTION '已采用来源不得删除或覆盖' USING ERRCODE='23514';
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_effect'::regclass AND tgname='tr_per_effect_history') THEN
        CREATE TRIGGER tr_per_effect_history BEFORE UPDATE OR DELETE ON hcm_per_effect
            FOR EACH ROW EXECUTE FUNCTION check_per_effect_history();
    END IF;
END
$bind$;

-- 仅人事修订需要逐行核对来源、采用事实和指令。事务内可以先登记明细再写回执。
CREATE OR REPLACE FUNCTION check_per_effect_group() RETURNS trigger LANGUAGE plpgsql AS $validate$
BEGIN
    -- 先核对已签回执是否遗留在办来源，其他平台指令不要求人事登记。
    IF TG_TABLE_NAME='hcm_execution' AND EXISTS (
        SELECT FROM hcm_per_claim c WHERE c.tenant_id=NEW.tenant_id AND c.book_id=NEW.book_id
          AND c.revision_id=NEW.revision_id AND c.state<>'APPLIED'
    ) THEN
        RAISE EXCEPTION '执行回执早于人事来源采用' USING ERRCODE='23514';
    END IF;
    IF TG_TABLE_NAME='hcm_per_claim' THEN
        -- 只凭退回、撤回或确证终止的原单放开。投递未核清时仍阻止其他账套办理。
        IF NEW.state='RELEASED' AND NOT EXISTS (
            SELECT FROM hcm_revision r
            LEFT JOIN hcm_execution x ON (x.tenant_id,x.book_id,x.revision_id)=(r.tenant_id,r.book_id,r.id)
            WHERE (r.tenant_id,r.book_id,r.id)=(NEW.tenant_id,NEW.book_id,NEW.revision_id)
              AND ((x.id IS NULL AND r.approval_state IN ('RETURNED','WITHDRAWN'))
                OR (x.state='TERMINATED' AND x.evidence_ref ~ '[^[:space:]]'))
        ) THEN
            RAISE EXCEPTION '未确认退回、撤回或封止，不能释放来源' USING ERRCODE='23514';
        END IF;
    END IF;
    IF NOT EXISTS (SELECT FROM hcm_per_effect
         WHERE tenant_id=NEW.tenant_id AND book_id=NEW.book_id AND revision_id=NEW.revision_id)
       AND NOT EXISTS (SELECT FROM hcm_per_claim
         WHERE tenant_id=NEW.tenant_id AND book_id=NEW.book_id AND revision_id=NEW.revision_id AND state='APPLIED') THEN
        RETURN NULL;
    END IF;
    -- 有任何一项采用，整份修订内的来源都必须有匹配版本和摘要。
    IF EXISTS (
        WITH claims AS (
            SELECT * FROM hcm_per_claim
            WHERE tenant_id=NEW.tenant_id AND book_id=NEW.book_id AND revision_id=NEW.revision_id
        ), results AS (
            SELECT * FROM hcm_per_effect
            WHERE tenant_id=NEW.tenant_id AND book_id=NEW.book_id AND revision_id=NEW.revision_id
        )
        SELECT FROM claims c FULL JOIN results e USING (source_system,source_kind,source_key,source_version,digest)
        LEFT JOIN hcm_execution x ON (x.tenant_id,x.book_id,x.id,x.revision_id)=(e.tenant_id,e.book_id,e.execution_id,e.revision_id)
        WHERE c.state IS DISTINCT FROM 'APPLIED' OR e.id IS NULL OR x.state IS DISTINCT FROM 'APPLIED'
           OR x.receipt_key !~ '[^[:space:]]' OR x.result_ref !~ '[^[:space:]]'
    ) THEN
        RAISE EXCEPTION '整组来源与实际生效回执必须一致' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END
$validate$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_execution'::regclass AND tgname='tr_per_execution_group') THEN
        CREATE CONSTRAINT TRIGGER tr_per_execution_group AFTER INSERT OR UPDATE OF state ON hcm_execution
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.state='APPLIED') EXECUTE FUNCTION check_per_effect_group();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_claim'::regclass AND tgname='tr_per_claim_group') THEN
        CREATE CONSTRAINT TRIGGER tr_per_claim_group AFTER INSERT OR UPDATE ON hcm_per_claim
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_effect_group();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_effect'::regclass AND tgname='tr_per_effect_group') THEN
        CREATE CONSTRAINT TRIGGER tr_per_effect_group AFTER INSERT ON hcm_per_effect
            DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_per_effect_group();
    END IF;
END
$bind$;

-- 企业间可以独立采用相同来源，企业内改版必须走原单更正。
CREATE OR REPLACE FUNCTION check_per_claim_source() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    -- 与主写路径共用企业锁。先查旧版本，再看是否必须指回最新采用的原单。
    PERFORM 1 FROM hcm_tenant_guard WHERE tenant_id=NEW.tenant_id FOR UPDATE;
    IF EXISTS (SELECT FROM hcm_per_effect e
        WHERE (e.tenant_id,e.source_system,e.source_kind,e.source_key,e.source_version)
          =(NEW.tenant_id,NEW.source_system,NEW.source_kind,NEW.source_key,NEW.source_version)) THEN
        RAISE EXCEPTION '来源版本已采用，请回查原结果' USING ERRCODE='23505';
    END IF;
    IF EXISTS (
        WITH latest AS (
            SELECT e.book_id,e.revision_id FROM hcm_per_effect e
            WHERE (e.tenant_id,e.source_system,e.source_kind,e.source_key)
                =(NEW.tenant_id,NEW.source_system,NEW.source_kind,NEW.source_key)
            ORDER BY e.id DESC LIMIT 1
        )
        SELECT FROM latest e
        JOIN hcm_revision orig ON (orig.tenant_id,orig.book_id,orig.id)=(NEW.tenant_id,e.book_id,e.revision_id)
        WHERE NOT EXISTS (
            SELECT FROM hcm_revision r
            JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id,c.current_no)=(r.tenant_id,r.book_id,r.case_id,r.revision_no)
            WHERE (r.tenant_id,r.book_id,r.id)=(NEW.tenant_id,NEW.book_id,NEW.revision_id)
                AND c.book_id=orig.book_id AND c.correction_of_id=orig.case_id
        )
    ) THEN
        RAISE EXCEPTION '新版须关联上次采用的原单' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_claim'::regclass AND tgname='tr_per_claim_source') THEN
        CREATE TRIGGER tr_per_claim_source BEFORE INSERT ON hcm_per_claim
            FOR EACH ROW EXECUTE FUNCTION check_per_claim_source();
    END IF;
END
$bind$;

-- 只限制已经关联人事生效记录的回执，其他流程由原平台处理。
CREATE OR REPLACE FUNCTION check_per_execution_result() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF OLD.state='APPLIED' AND EXISTS (SELECT FROM hcm_per_effect
        WHERE tenant_id=OLD.tenant_id AND book_id=OLD.book_id AND execution_id=OLD.id) THEN
        IF NEW.revision_id IS DISTINCT FROM OLD.revision_id THEN
            RAISE EXCEPTION '采用结果不得转属其他修订' USING ERRCODE='23503';
        END IF;
        IF (OLD.state,OLD.receipt_key,OLD.result_ref,OLD.finished_at)
            IS DISTINCT FROM (NEW.state,NEW.receipt_key,NEW.result_ref,NEW.finished_at) THEN
            RAISE EXCEPTION '已采用人事结果须保留原回执' USING ERRCODE='23514';
        END IF;
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_execution'::regclass AND tgname='tr_per_execution_result') THEN
        CREATE TRIGGER tr_per_execution_result BEFORE UPDATE OF state,revision_id,receipt_key,result_ref,finished_at ON hcm_execution
            FOR EACH ROW EXECUTE FUNCTION check_per_execution_result();
    END IF;
END
$bind$;

-- 事件必须属于当前操作，禁止拼接同账套其他命令的审计记录。
CREATE OR REPLACE FUNCTION check_per_change_event() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP<>'INSERT' THEN
        RAISE EXCEPTION '已提交的变更仅允许回查' USING ERRCODE='23514';
    END IF;
    IF NOT EXISTS (
        SELECT FROM hcm_event e
        WHERE (e.tenant_id,e.book_id,e.command_id,e.id)
            =(NEW.tenant_id,NEW.book_id,NEW.command_id,NEW.event_id) FOR SHARE
    ) THEN
        RAISE EXCEPTION '审计事件与受理主体不一致' USING ERRCODE='23503';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_change'::regclass AND tgname='tr_per_change_event') THEN
        CREATE TRIGGER tr_per_change_event BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_change
            FOR EACH ROW EXECUTE FUNCTION check_per_change_event();
    END IF;
END
$bind$;

-- 三类原始授权以类型和原记录共同定位。
CREATE OR REPLACE FUNCTION check_per_access_origin() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' OR (TG_OP='UPDATE' AND (
        OLD.ended_at IS NOT NULL OR NEW.ended_at IS NULL OR NEW.version<>OLD.version+1
        OR (to_jsonb(OLD)-'ended_at'-'updated_at'-'version')
        IS DISTINCT FROM (to_jsonb(NEW)-'ended_at'-'updated_at'-'version'))) THEN
        RAISE EXCEPTION '授权来源只能登记和结束' USING ERRCODE='23514';
    END IF;
    -- 只读取原表，保留三类授权的独立身份，不根据角色名称推算来源。
    CASE NEW.kind
        WHEN 'ASSIGNMENT' THEN
            PERFORM 1 FROM hcm_assignment WHERE tenant_id=NEW.tenant_id
              AND book_id=NEW.book_id AND id=NEW.grant_row_id FOR SHARE;
        WHEN 'DIRECT_GRANT' THEN
            PERFORM 1 FROM hcm_direct_grant WHERE tenant_id=NEW.tenant_id
              AND book_id=NEW.book_id AND id=NEW.grant_row_id FOR SHARE;
        WHEN 'DELEGATION' THEN
            PERFORM 1 FROM hcm_delegation WHERE tenant_id=NEW.tenant_id
              AND book_id=NEW.book_id AND id=NEW.grant_row_id FOR SHARE;
        ELSE
            RAISE EXCEPTION '无效授权类别' USING ERRCODE='23514';
    END CASE;
    IF NOT FOUND THEN
        RAISE EXCEPTION '原账套不存在该授权记录' USING ERRCODE='23503';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_access_link'::regclass AND tgname='tr_per_access_origin') THEN
        CREATE TRIGGER tr_per_access_origin BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_access_link
            FOR EACH ROW EXECUTE FUNCTION check_per_access_origin();
    END IF;
END
$bind$;

-- 原交接只推进核验状态，后续补差另立交接。
CREATE OR REPLACE FUNCTION check_per_handoff_result() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION '已有交接必须保留' USING ERRCODE='23514';
    END IF;
    IF NEW.employment_id IS NULL AND NOT EXISTS (
        SELECT FROM hcm_per_resolution r
        WHERE (r.tenant_id,r.book_id,r.revision_id)=(NEW.tenant_id,NEW.book_id,NEW.revision_id)
          AND r.target_type='HANDOFF' AND r.target_key=NEW.instruction_key
    ) THEN
        RAISE EXCEPTION '无雇佣的交接须指向本次纠错对象' USING ERRCODE='23514';
    END IF;
    -- 允许按同一编号核验投递结果。已确认记录不可再修改。
    IF TG_OP='UPDATE' AND (OLD.state='CONFIRMED' OR NEW.version<>OLD.version+1 OR NEW.attempt<OLD.attempt
        OR (OLD.id,OLD.tenant_id,OLD.book_id,OLD.revision_id,OLD.employment_id,OLD.instruction_key,
            OLD.kind,OLD.source_item,OLD.period_key,OLD.prior_id,OLD.payload_ref)
         IS DISTINCT FROM (NEW.id,NEW.tenant_id,NEW.book_id,NEW.revision_id,NEW.employment_id,NEW.instruction_key,
            NEW.kind,NEW.source_item,NEW.period_key,NEW.prior_id,NEW.payload_ref)) THEN
        RAISE EXCEPTION '交接依据及已确认回执不可改写' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_handoff'::regclass AND tgname='tr_per_handoff_result') THEN
        CREATE TRIGGER tr_per_handoff_result BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_handoff
            FOR EACH ROW EXECUTE FUNCTION check_per_handoff_result();
    END IF;
END
$bind$;

-- 只保护已被人事变更引用的事件，保留平台其他业务的原有处理。
CREATE OR REPLACE FUNCTION check_per_event_origin() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF (NEW.tenant_id,NEW.book_id,NEW.command_id) IS DISTINCT FROM (OLD.tenant_id,OLD.book_id,OLD.command_id)
       AND EXISTS (SELECT FROM hcm_per_change WHERE tenant_id=OLD.tenant_id AND event_id=OLD.id) THEN
        RAISE EXCEPTION '已有变更引用的审计事件不可转属其他受理' USING ERRCODE='23503';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_event'::regclass AND tgname='tr_per_event_origin') THEN
        CREATE TRIGGER tr_per_event_origin BEFORE UPDATE OF tenant_id,book_id,command_id ON hcm_event
            FOR EACH ROW EXECUTE FUNCTION check_per_event_origin();
    END IF;
END
$bind$;
