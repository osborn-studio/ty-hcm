-- 0007 人员与号码。表由 Ent 建立，引用和排他约束由统一迁移事务补齐。
DO $person$
BEGIN
    -- 编号规则按企业和规则名称精确衔接，重复执行不移除既有版本。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_policy'::regclass AND conname='ex_per_policy_period') THEN
        ALTER TABLE hcm_per_policy ADD CONSTRAINT ex_per_policy_period
            EXCLUDE USING gist (tenant_id WITH =,kind WITH =,policy_key WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&);
    END IF;

    -- 规则属于已开通企业。配置字段按类型在受理时校验，库内再拦截脚本、凭据与无效版本。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_policy'::regclass AND conname='fk_per_policy_tenant') THEN
        ALTER TABLE hcm_per_policy ADD CONSTRAINT fk_per_policy_tenant
            FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_policy'::regclass AND conname='ck_per_policy') THEN
        ALTER TABLE hcm_per_policy ADD CONSTRAINT ck_per_policy
            CHECK (id>0 AND revision_no>0 AND kind IN ('NUMBER','MATCH','TEMPLATE','APPROVAL')
                AND policy_key ~ '[^[:space:]]' AND approval_ref ~ '[^[:space:]]'
                AND digest ~ '^[0-9a-fA-F]{64}$' AND (valid_until IS NULL OR valid_from<valid_until)
                AND jsonb_typeof(spec)='object' AND spec<>'{}'::jsonb
                AND spec::text !~* '"(script|password|secret|token|api[_-]?key|credential|sql|command)"[[:space:]]*:');
    END IF;

    -- 人员号永久保留，原单修订同时核对企业与原账套。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='ck_per_person') THEN
        ALTER TABLE hcm_per_person ADD CONSTRAINT ck_per_person
            CHECK (id>0 AND version>0 AND person_key ~ '[^[:space:]]' AND person_no ~ '[^[:space:]]'
                AND display_name ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]'
                AND person_key !~ '[[:cntrl:]]' AND person_no !~ '[[:cntrl:]]'
                AND ((state='ACTIVE' AND canonical_id IS NULL) OR
                     (state='MERGED' AND canonical_id IS NOT NULL AND canonical_id<>id)));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='fk_per_person_tenant') THEN
        ALTER TABLE hcm_per_person ADD CONSTRAINT fk_per_person_tenant
            FOREIGN KEY (tenant_id) REFERENCES hcm_tenant_guard(tenant_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='fk_per_person_origin') THEN
        ALTER TABLE hcm_per_person ADD CONSTRAINT fk_per_person_origin
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_person'::regclass AND conname='fk_per_person_root') THEN
        ALTER TABLE hcm_per_person ADD CONSTRAINT fk_per_person_root
            FOREIGN KEY (tenant_id,canonical_id) REFERENCES hcm_per_person(tenant_id,id);
    END IF;

    -- 计数器限本企业已批准的序列，序号必须是正数。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_counter'::regclass AND conname='ck_per_counter') THEN
        ALTER TABLE hcm_per_counter ADD CONSTRAINT ck_per_counter
            CHECK (id>0 AND version>0 AND next_value>0 AND series_key ~ '[^[:space:]]');
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_counter'::regclass AND conname='fk_per_counter_policy') THEN
        ALTER TABLE hcm_per_counter ADD CONSTRAINT fk_per_counter_policy
            FOREIGN KEY (tenant_id,policy_id) REFERENCES hcm_per_policy(tenant_id,id);
    END IF;

    -- 同公司工号和同类型核验标识不因渠道不同而重复。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='ex_per_identifier_staff') THEN
        ALTER TABLE hcm_per_identifier ADD CONSTRAINT ex_per_identifier_staff
            EXCLUDE USING gist (tenant_id WITH =,kind WITH =,namespace WITH =,value_key WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&)
            WHERE (replaced_by IS NULL AND kind IN ('STAFF','VERIFIED'));
    END IF;

    -- 技术列给受控查重标识预留空间。来源业务号和工号仍以 64 字符为限。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='ck_per_identifier') THEN
        ALTER TABLE hcm_per_identifier ADD CONSTRAINT ck_per_identifier
            CHECK (id>0 AND version>0 AND kind IN ('STAFF','EXTERNAL','LEGACY','VERIFIED')
                AND namespace ~ '[^[:space:]]' AND source_key ~ '[^[:space:]]'
                AND value_key ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]'
                AND value_key !~ '[[:cntrl:]]|^[[:space:]]|[[:space:]]$'
                AND (kind='VERIFIED' OR (char_length(value_key)<=64
                    AND value_key !~ '^[+-]?([0-9]+([.][0-9]*)?|[.][0-9]+)[Ee][+-]?[0-9]+$'))
                AND (valid_until IS NULL OR valid_from<valid_until));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='fk_per_identifier_person') THEN
        ALTER TABLE hcm_per_identifier ADD CONSTRAINT fk_per_identifier_person
            FOREIGN KEY (tenant_id,person_id) REFERENCES hcm_per_person(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='fk_per_identifier_revision') THEN
        ALTER TABLE hcm_per_identifier ADD CONSTRAINT fk_per_identifier_revision
            FOREIGN KEY (tenant_id,origin_book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_identifier'::regclass AND conname='ex_per_identifier_source') THEN
        ALTER TABLE hcm_per_identifier ADD CONSTRAINT ex_per_identifier_source
            EXCLUDE USING gist (tenant_id WITH =,kind WITH =,namespace WITH =,source_key WITH =,value_key WITH =,
                daterange(valid_from,valid_until,'[)') WITH &&)
            WHERE (replaced_by IS NULL AND kind IN ('EXTERNAL','LEGACY'));
    END IF;

    -- 更正双方与原单必须归属同一企业，明细必须是已知对象，至少指向一方。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_resolution'::regclass AND conname='ck_per_resolution') THEN
        ALTER TABLE hcm_per_resolution ADD CONSTRAINT ck_per_resolution
            CHECK (id>0 AND ordinal>0 AND kind IN ('MERGE','SPLIT','NUMBER','OWNER')
                AND target_type IN ('IDENTIFIER','BINDING','EMPLOYMENT','SEGMENT','HANDOFF')
                AND (old_person_id IS NOT NULL OR new_person_id IS NOT NULL)
                AND target_key ~ '[^[:space:]]' AND before_ref ~ '[^[:space:]]'
                AND after_ref ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]');
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_resolution'::regclass AND conname='fk_per_resolution_book') THEN
        ALTER TABLE hcm_per_resolution ADD CONSTRAINT fk_per_resolution_book
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_resolution'::regclass AND conname='fk_per_resolution_revision') THEN
        ALTER TABLE hcm_per_resolution ADD CONSTRAINT fk_per_resolution_revision
            FOREIGN KEY (tenant_id,book_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_resolution'::regclass AND conname='fk_per_resolution_old') THEN
        ALTER TABLE hcm_per_resolution ADD CONSTRAINT fk_per_resolution_old
            FOREIGN KEY (tenant_id,old_person_id) REFERENCES hcm_per_person(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_resolution'::regclass AND conname='fk_per_resolution_new') THEN
        ALTER TABLE hcm_per_resolution ADD CONSTRAINT fk_per_resolution_new
            FOREIGN KEY (tenant_id,new_person_id) REFERENCES hcm_per_person(tenant_id,id);
    END IF;
END
$person$;

-- 永久标识在档案合并后仍保留，防止复用原号码。
CREATE OR REPLACE FUNCTION check_per_permanent() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' OR (OLD.tenant_id,OLD.id,OLD.person_key,OLD.person_no)
            IS DISTINCT FROM (NEW.tenant_id,NEW.id,NEW.person_key,NEW.person_no) THEN
        RAISE EXCEPTION '永久人员标识不得改写或删除' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_person'::regclass AND tgname='tr_per_permanent') THEN
        CREATE TRIGGER tr_per_permanent BEFORE UPDATE OR DELETE ON hcm_per_person
            FOR EACH ROW EXECUTE FUNCTION check_per_permanent();
    END IF;
END
$bind$;

-- 仅可直接指向企业内有效根；不得改变仍有旧档案指向的保留人员。
CREATE OR REPLACE FUNCTION check_per_root() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF NEW.state<>'MERGED' THEN
        RETURN NEW;
    END IF;
    -- 锁定对方可防止另一事务同时将它改成非根。外企业存在性只返回引用错误。
    PERFORM id FROM hcm_per_person WHERE tenant_id=NEW.tenant_id AND id=NEW.canonical_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION '无有效企业内保留档案' USING ERRCODE='23503';
    END IF;
    IF NEW.id=NEW.canonical_id OR EXISTS (
        SELECT 1 FROM hcm_per_person WHERE tenant_id=NEW.tenant_id
        AND ((id=NEW.canonical_id AND state<>'ACTIVE') OR canonical_id=NEW.id)
    ) THEN
        RAISE EXCEPTION '合并须直接指向有效根人员' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_person'::regclass AND tgname='tr_per_root') THEN
        CREATE TRIGGER tr_per_root BEFORE INSERT OR UPDATE OF state,canonical_id ON hcm_per_person
            FOR EACH ROW EXECUTE FUNCTION check_per_root();
    END IF;
END
$bind$;

-- 更正只改变替代修订，原号码归属和核准证据留存。
CREATE OR REPLACE FUNCTION check_per_identifier() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION '人员号码历史不得删除' USING ERRCODE='23514';
    END IF;
    IF TG_OP='UPDATE' AND ((OLD.tenant_id,OLD.id,OLD.person_id,OLD.kind,OLD.namespace,OLD.source_key,OLD.value_key,
            OLD.proof_ref,OLD.valid_from,OLD.origin_book_id,OLD.revision_id)
        IS DISTINCT FROM (NEW.tenant_id,NEW.id,NEW.person_id,NEW.kind,NEW.namespace,NEW.source_key,NEW.value_key,
            NEW.proof_ref,NEW.valid_from,NEW.origin_book_id,NEW.revision_id) OR OLD.replaced_by IS NOT NULL) THEN
        RAISE EXCEPTION '号码更正须另立新行并保留原依据' USING ERRCODE='23514';
    END IF;
    -- 不得以无效修订或未审批的更正解除旧归属排他。
    IF NEW.replaced_by IS NOT NULL AND (TG_OP='INSERT' OR NOT EXISTS (
        SELECT 1 FROM hcm_revision r
        JOIN hcm_per_resolution change ON (change.tenant_id,change.book_id,change.revision_id)=(r.tenant_id,r.book_id,r.id)
        WHERE r.tenant_id=NEW.tenant_id AND r.id=NEW.replaced_by AND r.approval_state='APPROVED'
            AND change.target_type='IDENTIFIER' AND change.target_key=NEW.id::text
            AND change.old_person_id=NEW.person_id
    )) THEN
        RAISE EXCEPTION '未核准号码更正' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_identifier'::regclass AND tgname='tr_per_identifier') THEN
        CREATE TRIGGER tr_per_identifier BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_identifier
            FOR EACH ROW EXECUTE FUNCTION check_per_identifier();
    END IF;
END
$bind$;

-- 办理依据与原始归属不得改写。
CREATE OR REPLACE FUNCTION check_per_resolution() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    RAISE EXCEPTION '身份更正只允许追加明细' USING ERRCODE='23514';
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_resolution'::regclass AND tgname='tr_per_resolution') THEN
        CREATE TRIGGER tr_per_resolution BEFORE UPDATE OR DELETE ON hcm_per_resolution
            FOR EACH ROW EXECUTE FUNCTION check_per_resolution();
    END IF;
END
$bind$;

-- 企业序列只允许推进。切换规则不能重置已发号码。
CREATE OR REPLACE FUNCTION check_per_series() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF TG_OP='DELETE' OR (TG_OP='UPDATE' AND
        ((NEW.tenant_id,NEW.id,NEW.series_key) IS DISTINCT FROM (OLD.tenant_id,OLD.id,OLD.series_key)
         OR NEW.next_value<OLD.next_value)) THEN
        RAISE EXCEPTION '永久编号序列不得重开或回退' USING ERRCODE='23514';
    END IF;
    -- 外部企业或不存在的规则由同企业复合外键拒绝。
    IF EXISTS (SELECT FROM hcm_per_policy WHERE tenant_id=NEW.tenant_id AND id=NEW.policy_id AND kind<>'NUMBER') THEN
        RAISE EXCEPTION '计数器仅可使用编号规则' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_counter'::regclass AND tgname='tr_per_series') THEN
        CREATE TRIGGER tr_per_series BEFORE INSERT OR UPDATE OR DELETE ON hcm_per_counter
            FOR EACH ROW EXECUTE FUNCTION check_per_series();
    END IF;
END
$bind$;

-- 版本标识创建后不可更换种类或来源。
CREATE OR REPLACE FUNCTION check_per_policy_version() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF (NEW.tenant_id,NEW.id,NEW.kind,NEW.policy_key,NEW.revision_no)
            IS DISTINCT FROM (OLD.tenant_id,OLD.id,OLD.kind,OLD.policy_key,OLD.revision_no) THEN
        RAISE EXCEPTION '核准规则改版须新增版本' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_policy'::regclass AND tgname='tr_per_policy_version') THEN
        CREATE TRIGGER tr_per_policy_version BEFORE UPDATE OF tenant_id,id,kind,policy_key,revision_no ON hcm_per_policy
            FOR EACH ROW EXECUTE FUNCTION check_per_policy_version();
    END IF;
END
$bind$;
