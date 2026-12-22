-- 0010 文件批次、独立组、安全行定位、受控文件及不可变名册切片。
-- 受理条件和清单只保存版本化摘要、受控引用及公开枚举，禁止明文数据。
CREATE OR REPLACE FUNCTION per_batch_document(doc jsonb, manifest boolean) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $check$
    SELECT CASE WHEN jsonb_typeof(doc)<>'object' THEN false ELSE octet_length(doc::text)<=16384
        AND doc @> '{"version":1}'::jsonb
        AND NOT EXISTS (
            SELECT FROM jsonb_each(doc) e WHERE NOT CASE
              WHEN e.key='version' THEN e.value='1'::jsonb
              WHEN manifest AND e.key IN ('count','errors') THEN jsonb_typeof(e.value)='number'
                  AND e.value::text ~ '^(0|[1-9][0-9]{0,8})$'
              WHEN NOT manifest AND e.key IN ('first','last') THEN e.value::text ~ '^"[0-9]{4}-[0-9]{2}-[0-9]{2}"$'
              WHEN NOT manifest AND e.key IN ('template','mapping','criteriaRef','sourceVersion','sourceRef')
                  THEN e.value::text ~ '^"[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}"$'
              WHEN e.key IN ('scope','ceiling','columns','dependencies','criteriaDigest','authorization','generated')
                  THEN e.value::text ~ '^"[0-9a-f]{64}"$'
              ELSE false END) END
$check$;

-- 错误行中不允许复制单元格、证件或任意消息，仅出现列号和业务错误码。
CREATE OR REPLACE FUNCTION per_safe_issues(doc jsonb) RETURNS boolean
LANGUAGE plpgsql IMMUTABLE STRICT AS $check$
BEGIN
    IF jsonb_typeof(doc)<>'array' OR octet_length(doc::text)>65536 THEN RETURN false; END IF;
    RETURN NOT EXISTS (
        SELECT FROM jsonb_array_elements(doc) e(value)
        WHERE jsonb_typeof(value)<>'object' OR NOT value ?& ARRAY['column','code','fix']
           OR value - ARRAY['column','code','fix'] <> '{}'::jsonb
           OR jsonb_typeof(value->'column')<>'number'
           OR (value->>'column') !~ '^[1-9][0-9]{0,4}$'
           OR (value->'code')::text !~ '^"[A-Z][A-Z0-9_]{0,63}"$'
           OR (value->'fix')::text !~ '^"[A-Z][A-Z0-9_]{0,63}"$');
END
$check$;

DO $batch$
BEGIN
    -- hcm_per_batch 复合引用和状态约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_batch'::regclass AND conname='fk_per_batch_scope') THEN
        ALTER TABLE hcm_per_batch ADD CONSTRAINT fk_per_batch_scope
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_batch'::regclass AND conname='fk_per_batch_command') THEN
        ALTER TABLE hcm_per_batch ADD CONSTRAINT fk_per_batch_command
            FOREIGN KEY (tenant_id,book_id,command_id) REFERENCES hcm_command(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_batch'::regclass AND conname='fk_per_batch_binding') THEN
        ALTER TABLE hcm_per_batch ADD CONSTRAINT fk_per_batch_binding
            FOREIGN KEY (binding_id,owner_id) REFERENCES hcm_person_binding(id,user_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_batch'::regclass AND conname='ck_per_batch') THEN
        ALTER TABLE hcm_per_batch ADD CONSTRAINT ck_per_batch
            CHECK (id>0 AND version>0 AND owner_id BETWEEN 1 AND 4294967295
                AND kind IN ('IMPORT','EXPORT','PAYROLL') AND snapshot_version>=0
                AND scope_digest ~ '^[0-9a-f]{64}$' AND digest ~ '^[0-9a-f]{64}$'
                AND per_batch_document(criteria,false) AND expires_at>created_at
                AND state IN ('RECEIVED','CHECKING','WAITING','PROCESSING','COMPLETED','FAILED','EXPIRED')
                AND ((lease_until IS NOT NULL)=(state IN ('CHECKING','PROCESSING')))
                AND ((finished_at IS NOT NULL)=(state IN ('COMPLETED','FAILED','EXPIRED')))
                AND (lease_until IS NULL OR lease_until>created_at)
                AND (finished_at IS NULL OR finished_at>=created_at));
    END IF;
    -- hcm_per_group 复合引用和状态约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_group'::regclass AND conname='fk_per_group_scope') THEN
        ALTER TABLE hcm_per_group ADD CONSTRAINT fk_per_group_scope
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_group'::regclass AND conname='fk_per_group_batch') THEN
        ALTER TABLE hcm_per_group ADD CONSTRAINT fk_per_group_batch
            FOREIGN KEY (tenant_id,book_id,batch_id) REFERENCES hcm_per_batch(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_group'::regclass AND conname='fk_per_group_case') THEN
        ALTER TABLE hcm_per_group ADD CONSTRAINT fk_per_group_case
            FOREIGN KEY (tenant_id,book_id,case_id) REFERENCES hcm_case(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_group'::regclass AND conname='fk_per_group_revision') THEN
        ALTER TABLE hcm_per_group ADD CONSTRAINT fk_per_group_revision
            FOREIGN KEY (tenant_id,book_id,case_id,revision_id) REFERENCES hcm_revision(tenant_id,book_id,case_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_group'::regclass AND conname='ck_per_group') THEN
        ALTER TABLE hcm_per_group ADD CONSTRAINT ck_per_group
            CHECK (id>0 AND version>0 AND group_key ~ '[^[:space:]]' AND digest ~ '^[0-9a-f]{64}$'
                AND state IN ('PENDING','ELIGIBLE','SELECTED','ACCEPTED','FAILED','APPLIED')
                AND (case_id IS NULL)=(revision_id IS NULL)
                AND (state NOT IN ('ACCEPTED','APPLIED') OR revision_id IS NOT NULL)
                AND (state NOT IN ('SELECTED','ACCEPTED','APPLIED') OR selected_at IS NOT NULL)
                AND (state NOT IN ('PENDING','ELIGIBLE') OR (selected_at IS NULL AND case_id IS NULL))
                AND (issue_code IS NULL OR issue_code ~ '^[A-Z][A-Z0-9_]{0,63}$'));
    END IF;
    -- hcm_per_item 复合引用和状态约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_item'::regclass AND conname='fk_per_item_scope') THEN
        ALTER TABLE hcm_per_item ADD CONSTRAINT fk_per_item_scope
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_item'::regclass AND conname='fk_per_item_group') THEN
        ALTER TABLE hcm_per_item ADD CONSTRAINT fk_per_item_group
            FOREIGN KEY (tenant_id,book_id,group_id) REFERENCES hcm_per_group(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_item'::regclass AND conname='ck_per_item') THEN
        ALTER TABLE hcm_per_item ADD CONSTRAINT ck_per_item
            CHECK (id>0 AND row_no>0 AND digest ~ '^[0-9a-f]{64}$'
                AND source_system ~ '[^[:space:]]' AND source_kind ~ '[^[:space:]]'
                AND source_key ~ '[^[:space:]]' AND source_version ~ '[^[:space:]]'
                AND sheet_key ~ '[^[:space:]]' AND data_ref ~ '^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$'
                AND per_safe_issues(issues));
    END IF;
    -- hcm_per_artifact 复合引用和状态约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_artifact'::regclass AND conname='fk_per_artifact_scope') THEN
        ALTER TABLE hcm_per_artifact ADD CONSTRAINT fk_per_artifact_scope
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_artifact'::regclass AND conname='fk_per_artifact_batch') THEN
        ALTER TABLE hcm_per_artifact ADD CONSTRAINT fk_per_artifact_batch
            FOREIGN KEY (tenant_id,book_id,batch_id) REFERENCES hcm_per_batch(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_artifact'::regclass AND conname='ck_per_artifact') THEN
        ALTER TABLE hcm_per_artifact ADD CONSTRAINT ck_per_artifact
            CHECK (id>0 AND version>0 AND file_id BETWEEN 1 AND 4294967295
                AND kind IN ('SOURCE','REPORT','ROSTER','MANIFEST') AND file_version ~ '^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$'
                AND digest ~ '^[0-9a-f]{64}$' AND per_batch_document(manifest,true)
                AND state IN ('READY','ISSUED','INVALID','CLEANED')
                AND (state<>'ISSUED' OR archive_ref IS NOT NULL)
                AND (state<>'READY' OR expires_at IS NOT NULL)
                AND (archive_ref IS NULL OR archive_ref ~ '^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$'));
    END IF;
    -- hcm_per_slice 复合引用和状态约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_slice'::regclass AND conname='fk_per_slice_scope') THEN
        ALTER TABLE hcm_per_slice ADD CONSTRAINT fk_per_slice_scope
            FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_slice'::regclass AND conname='fk_per_slice_batch') THEN
        ALTER TABLE hcm_per_slice ADD CONSTRAINT fk_per_slice_batch
            FOREIGN KEY (tenant_id,book_id,batch_id) REFERENCES hcm_per_batch(tenant_id,book_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_slice'::regclass AND conname='fk_per_slice_segment') THEN
        ALTER TABLE hcm_per_slice ADD CONSTRAINT fk_per_slice_segment
            FOREIGN KEY (tenant_id,segment_id) REFERENCES hcm_per_segment(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_slice'::regclass AND conname='fk_per_slice_book') THEN
        ALTER TABLE hcm_per_slice ADD CONSTRAINT fk_per_slice_book
            FOREIGN KEY (tenant_id,primary_book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_per_slice'::regclass AND conname='ck_per_slice') THEN
        ALTER TABLE hcm_per_slice ADD CONSTRAINT ck_per_slice
            CHECK (id>0 AND ordinal>0 AND segment_version>0 AND from_day<until_day
                AND jsonb_typeof(basis_ids)='array' AND jsonb_array_length(basis_ids) BETWEEN 1 AND 512
                AND source_ref ~ '^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$'
                AND snapshot_ref ~ '^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$' AND row_digest ~ '^[0-9a-f]{64}$');
    END IF;
END
$batch$;

-- 新切片只针对批准时的真实任职版本和有效交集，历史回读不重算。
CREATE OR REPLACE FUNCTION check_per_slice_basis() RETURNS trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF NOT EXISTS (SELECT FROM hcm_per_segment s WHERE s.tenant_id=NEW.tenant_id
        AND s.id=NEW.segment_id AND s.version=NEW.segment_version AND s.replaced_by IS NULL
        AND s.valid_from<=NEW.from_day AND (s.valid_until IS NULL OR s.valid_until>=NEW.until_day)) THEN
        RAISE EXCEPTION '切片不属于指定版本和期间' USING ERRCODE='23514';
    END IF;
    -- 以同一任职的核准依据回查，不接受其他企业、空集合、字符串或重复编号。
    IF jsonb_typeof(NEW.basis_ids)<>'array' OR jsonb_array_length(NEW.basis_ids) NOT BETWEEN 1 AND 512 THEN
        RAISE EXCEPTION '必须给出有效核准依据' USING ERRCODE='23514';
    END IF;
    IF (SELECT count(DISTINCT b.id) FROM jsonb_array_elements(NEW.basis_ids) j(value)
        JOIN hcm_per_basis b ON b.tenant_id=NEW.tenant_id AND b.segment_id=NEW.segment_id
          AND b.id::text=j.value::text AND b.valid_from<=NEW.from_day
          AND (b.valid_until IS NULL OR b.valid_until>=NEW.until_day)
        WHERE jsonb_typeof(j.value)='number')<>jsonb_array_length(NEW.basis_ids) THEN
        RAISE EXCEPTION '切片核准依据不完整' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

-- 不能以重新受理来重跑已完成或失败的文件任务。
CREATE OR REPLACE FUNCTION check_per_batch_transition(o hcm_per_batch,n hcm_per_batch) RETURNS void LANGUAGE plpgsql AS $guard$
BEGIN
    IF NOT (CASE o.state
        WHEN 'RECEIVED' THEN n.state IN ('CHECKING','PROCESSING','FAILED','EXPIRED')
        WHEN 'CHECKING' THEN n.state IN ('CHECKING','WAITING','COMPLETED','FAILED','EXPIRED')
        WHEN 'WAITING' THEN n.state IN ('PROCESSING','FAILED','EXPIRED')
        WHEN 'PROCESSING' THEN n.state IN ('PROCESSING','WAITING','COMPLETED','FAILED','EXPIRED')
        ELSE false END) THEN
        RAISE EXCEPTION '无效批次进度' USING ERRCODE='23514';
    END IF;
END
$guard$;

-- 组一旦关联受理就不可更换原单，已生效组也不可再次选择。
CREATE OR REPLACE FUNCTION check_per_group_transition(o hcm_per_group,n hcm_per_group) RETURNS void LANGUAGE plpgsql AS $guard$
BEGIN
    IF o.state='APPLIED' OR (o.revision_id IS NOT NULL AND
        (o.case_id,o.revision_id) IS DISTINCT FROM (n.case_id,n.revision_id))
        OR (o.selected_at IS NOT NULL AND n.selected_at IS DISTINCT FROM o.selected_at) THEN
        RAISE EXCEPTION '已受理组不能重新指派' USING ERRCODE='23514';
    END IF;
END
$guard$;

-- 归档凭据只能首次签发时登记，后续关闭下载也须保留。
CREATE OR REPLACE FUNCTION check_per_artifact_transition(o hcm_per_artifact,n hcm_per_artifact) RETURNS void LANGUAGE plpgsql AS $guard$
BEGIN
    IF (o.archive_ref IS NOT NULL AND o.archive_ref IS DISTINCT FROM n.archive_ref)
        OR (o.archive_ref IS NULL AND n.archive_ref IS NOT NULL AND n.state<>'ISSUED')
        OR NOT (CASE o.state
          WHEN 'READY' THEN n.state IN ('ISSUED','INVALID','CLEANED')
          WHEN 'ISSUED' THEN n.state='INVALID'
          WHEN 'INVALID' THEN n.state='CLEANED'
          ELSE false END) THEN
        RAISE EXCEPTION '文件归档或领取状态无效' USING ERRCODE='23514';
    END IF;
END
$guard$;

-- 以不可变列集合核对每种业务行。只允许条件更新和显式状态转换。
CREATE OR REPLACE FUNCTION keep_per_batch_history() RETURNS trigger LANGUAGE plpgsql AS $guard$
DECLARE
    changeable text[] := ARRAY['version','updated_at','state'];
BEGIN
    IF TG_OP='DELETE' OR TG_TABLE_NAME IN ('hcm_per_slice','hcm_per_item') THEN
        RAISE EXCEPTION '受理历史只允许追加' USING ERRCODE='23514';
    END IF;
    IF NEW.version<>OLD.version+1 THEN
        RAISE EXCEPTION '受理版本必须逐次推进' USING ERRCODE='23514';
    END IF;
    IF TG_TABLE_NAME='hcm_per_batch' THEN
        PERFORM check_per_batch_transition(OLD,NEW);
        changeable := changeable || ARRAY['lease_until','finished_at'];
    ELSIF TG_TABLE_NAME='hcm_per_group' THEN
        PERFORM check_per_group_transition(OLD,NEW);
        changeable := changeable || ARRAY['selected_at','case_id','revision_id','issue_code'];
    ELSE
        PERFORM check_per_artifact_transition(OLD,NEW);
        changeable := changeable || ARRAY['archive_ref'];
    END IF;
    IF to_jsonb(NEW)-changeable IS DISTINCT FROM to_jsonb(OLD)-changeable THEN
        RAISE EXCEPTION '冻结内容不可覆盖' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$guard$;

DO $bind$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_batch'::regclass AND tgname='tr_per_batch_history') THEN
        CREATE TRIGGER tr_per_batch_history BEFORE UPDATE OR DELETE ON hcm_per_batch
            FOR EACH ROW EXECUTE FUNCTION keep_per_batch_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_group'::regclass AND tgname='tr_per_group_history') THEN
        CREATE TRIGGER tr_per_group_history BEFORE UPDATE OR DELETE ON hcm_per_group
            FOR EACH ROW EXECUTE FUNCTION keep_per_batch_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_item'::regclass AND tgname='tr_per_item_history') THEN
        CREATE TRIGGER tr_per_item_history BEFORE UPDATE OR DELETE ON hcm_per_item
            FOR EACH ROW EXECUTE FUNCTION keep_per_batch_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_artifact'::regclass AND tgname='tr_per_artifact_history') THEN
        CREATE TRIGGER tr_per_artifact_history BEFORE UPDATE OR DELETE ON hcm_per_artifact
            FOR EACH ROW EXECUTE FUNCTION keep_per_batch_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_slice'::regclass AND tgname='tr_per_slice_history') THEN
        CREATE TRIGGER tr_per_slice_history BEFORE UPDATE OR DELETE ON hcm_per_slice
            FOR EACH ROW EXECUTE FUNCTION keep_per_batch_history();
    END IF;
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_slice'::regclass AND tgname='tr_per_slice_basis') THEN
        CREATE TRIGGER tr_per_slice_basis BEFORE INSERT ON hcm_per_slice
            FOR EACH ROW EXECUTE FUNCTION check_per_slice_basis();
    END IF;
END
$bind$;
