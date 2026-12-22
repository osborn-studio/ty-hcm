-- 0002。有效期排斥依赖 PostgreSQL 的等值 GiST 运算符。扩展需在受控环境内可用。
-- 扩展在数据库内唯一。并发安装时固定在 public，防止回收临时模式时连带删除其他模式的约束。
SELECT pg_advisory_xact_lock(905352, 2);
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

-- 每表各约束在同一 ALTER 中建立。迁移重复执行时保留已建约束及业务数据。
DO $identity$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_tenant_guard'::regclass AND conname = 'ck_hcm_guard') THEN
        ALTER TABLE hcm_tenant_guard ADD CONSTRAINT ck_hcm_guard CHECK (tenant_id BETWEEN 1 AND 4294967295 AND version > 0);
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_book'::regclass AND conname = 'ck_hcm_book') THEN
        ALTER TABLE hcm_book ADD CONSTRAINT ck_hcm_book CHECK (
            tenant_id BETWEEN 1 AND 4294967295 AND id > 0 AND version > 0
            AND status IN ('ENABLED','DISABLED') AND btrim(code) <> '' AND btrim(name) <> '' AND btrim(time_zone) <> ''
        );
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_account_epoch'::regclass AND conname = 'ck_hcm_epoch') THEN
        ALTER TABLE hcm_account_epoch ADD CONSTRAINT ck_hcm_epoch CHECK (user_id BETWEEN 1 AND 4294967295 AND version > 0);
    END IF;

    -- 结束时刻为空时区间延伸至未来，重绑时旧段和新段允许精确衔接。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_person_binding'::regclass AND conname = 'ck_hcm_binding') THEN
        ALTER TABLE hcm_person_binding ADD CONSTRAINT ck_hcm_binding CHECK (id > 0 AND version > 0 AND btrim(person_key) <> '' AND ended_at > bound_at);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_person_binding'::regclass AND conname = 'fk_hcm_binding_user') THEN
        ALTER TABLE hcm_person_binding ADD CONSTRAINT fk_hcm_binding_user FOREIGN KEY (user_id) REFERENCES hcm_account_epoch(user_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_person_binding'::regclass AND conname = 'ex_hcm_binding') THEN
        ALTER TABLE hcm_person_binding ADD CONSTRAINT ex_hcm_binding EXCLUDE USING gist (user_id WITH =, tstzrange(bound_at,ended_at,'[)') WITH &&);
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_role_profile'::regclass AND conname = 'ck_hcm_profile') THEN
        ALTER TABLE hcm_role_profile ADD CONSTRAINT ck_hcm_profile CHECK (
            role_id BETWEEN 1 AND 4294967295 AND tenant_id BETWEEN 1 AND 4294967295 AND version > 0
            AND char_length(name_key) BETWEEN 1 AND 64 AND name_key !~ '[[:space:]]'
            AND kind IN ('PRESET','CUSTOM') AND state IN ('DRAFT','ENABLED','DISABLED','ARCHIVED')
            AND (state='ARCHIVED') = (archived_at IS NOT NULL)
            AND (kind <> 'PRESET' OR state='ENABLED')
        );
    END IF;

    -- 提前撤销的预约形成空区间，不能继续占用后继授权时段。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_assignment'::regclass AND conname = 'ck_hcm_assignment') THEN
        ALTER TABLE hcm_assignment ADD CONSTRAINT ck_hcm_assignment CHECK (id > 0 AND version > 0 AND valid_until > valid_from
            AND membership_id BETWEEN 1 AND 4294967295 AND assigned_by BETWEEN 1 AND 4294967295);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_assignment'::regclass AND conname = 'fk_hcm_assignment_book') THEN
        ALTER TABLE hcm_assignment ADD CONSTRAINT fk_hcm_assignment_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_assignment'::regclass AND conname = 'fk_hcm_assignment_role') THEN
        ALTER TABLE hcm_assignment ADD CONSTRAINT fk_hcm_assignment_role FOREIGN KEY (tenant_id,role_id) REFERENCES hcm_role_profile(tenant_id,role_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_assignment'::regclass AND conname = 'fk_hcm_assignment_binding') THEN
        ALTER TABLE hcm_assignment ADD CONSTRAINT fk_hcm_assignment_binding FOREIGN KEY (binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_assignment'::regclass AND conname = 'ex_hcm_assignment') THEN
        ALTER TABLE hcm_assignment ADD CONSTRAINT ex_hcm_assignment EXCLUDE USING gist (
            tenant_id WITH =, book_id WITH =, membership_id WITH =, role_id WITH =,
            tstzrange(valid_from,GREATEST(valid_from,LEAST(valid_until,revoked_at)),'[)') WITH &&
          );
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_grant'::regclass AND conname = 'ck_hcm_grant') THEN
        ALTER TABLE hcm_grant ADD CONSTRAINT ck_hcm_grant CHECK (id > 0 AND version > 0 AND revision_no > 0 AND valid_until > valid_from
            AND permission_id BETWEEN 1 AND 4294967295 AND menu_id BETWEEN 1 AND 4294967295
            AND effect IN ('ALLOW','DENY') AND (node_code IS NULL OR flow_action IS NOT NULL));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_grant'::regclass AND conname = 'fk_hcm_grant_book') THEN
        ALTER TABLE hcm_grant ADD CONSTRAINT fk_hcm_grant_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_grant'::regclass AND conname = 'fk_hcm_grant_role') THEN
        ALTER TABLE hcm_grant ADD CONSTRAINT fk_hcm_grant_role FOREIGN KEY (tenant_id,role_id) REFERENCES hcm_role_profile(tenant_id,role_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_grant'::regclass AND conname = 'ex_hcm_grant') THEN
        ALTER TABLE hcm_grant ADD CONSTRAINT ex_hcm_grant EXCLUDE USING gist (
            tenant_id WITH =, book_id WITH =, rule_key WITH =,
            tstzrange(valid_from,GREATEST(valid_from,LEAST(valid_until,revoked_at)),'[)') WITH &&
          );
    END IF;

    -- 两个复合外键必须同时命中同一角色，不能拼接另一角色的动作和数据范围。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_member_scope'::regclass AND conname = 'ck_hcm_scope') THEN
        ALTER TABLE hcm_member_scope ADD CONSTRAINT ck_hcm_scope CHECK (id > 0 AND version > 0 AND valid_until > valid_from AND date_from <= date_to
            AND btrim(scope_key) <> '' AND (scope_kind <> 'SELF' OR NOT include_children)
            AND (group_key IS NULL OR btrim(group_key) <> ''));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_member_scope'::regclass AND conname = 'fk_hcm_scope_book') THEN
        ALTER TABLE hcm_member_scope ADD CONSTRAINT fk_hcm_scope_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_member_scope'::regclass AND conname = 'fk_hcm_scope_assignment') THEN
        ALTER TABLE hcm_member_scope ADD CONSTRAINT fk_hcm_scope_assignment FOREIGN KEY (tenant_id,book_id,assignment_id,role_id)
            REFERENCES hcm_assignment(tenant_id,book_id,id,role_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_member_scope'::regclass AND conname = 'fk_hcm_scope_grant') THEN
        ALTER TABLE hcm_member_scope ADD CONSTRAINT fk_hcm_scope_grant FOREIGN KEY (tenant_id,book_id,grant_id,role_id)
            REFERENCES hcm_grant(tenant_id,book_id,id,role_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_member_scope'::regclass AND conname = 'ex_hcm_scope') THEN
        ALTER TABLE hcm_member_scope ADD CONSTRAINT ex_hcm_scope EXCLUDE USING gist (
            tenant_id WITH =, book_id WITH =, assignment_id WITH =, grant_id WITH =,
            scope_kind WITH =, scope_key WITH =, include_children WITH =, (COALESCE(group_key,'')) WITH =,
            tstzrange(valid_from,GREATEST(valid_from,LEAST(valid_until,revoked_at)),'[)') WITH &&,
            daterange(date_from,date_to,'[]') WITH &&
          );
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_delegation'::regclass AND conname = 'ck_hcm_delegation') THEN
        ALTER TABLE hcm_delegation ADD CONSTRAINT ck_hcm_delegation CHECK (id > 0 AND version > 0 AND valid_until > valid_from
            AND principal_member_id BETWEEN 1 AND 4294967295 AND delegate_member_id BETWEEN 1 AND 4294967295
            AND principal_member_id <> delegate_member_id AND principal_binding_id <> delegate_binding_id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_delegation'::regclass AND conname = 'fk_hcm_delegate_book') THEN
        ALTER TABLE hcm_delegation ADD CONSTRAINT fk_hcm_delegate_book FOREIGN KEY (tenant_id,book_id) REFERENCES hcm_book(tenant_id,id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_delegation'::regclass AND conname = 'fk_hcm_delegate_principal') THEN
        ALTER TABLE hcm_delegation ADD CONSTRAINT fk_hcm_delegate_principal FOREIGN KEY (principal_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_delegation'::regclass AND conname = 'fk_hcm_delegate_assignee') THEN
        ALTER TABLE hcm_delegation ADD CONSTRAINT fk_hcm_delegate_assignee FOREIGN KEY (delegate_binding_id) REFERENCES hcm_person_binding(id);
    END IF;
END
$identity$;
