-- 保留原平台稳定编号，复合唯一键只为企业与账号归属校验提供精确目标。
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_direct_user_tenant ON sys_users (tenant_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_direct_member_tenant ON sys_memberships (tenant_id, id, user_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_direct_binding_user ON hcm_person_binding (id, user_id);

DO $direct$
BEGIN
    -- 时刻含起不含止，业务日包含末日。允许在预约开始前撤回该笔授权。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='ck_hcm_direct_grant') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT ck_hcm_direct_grant CHECK (
            id > 0 AND version > 0 AND book_id > 0 AND binding_id > 0
            AND tenant_id BETWEEN 1 AND 4294967295 AND user_id BETWEEN 1 AND 4294967295
            AND membership_id BETWEEN 1 AND 4294967295 AND assigned_by BETWEEN 1 AND 4294967295
            AND (revoked_by IS NULL OR revoked_by BETWEEN 1 AND 4294967295)
            AND permission_id BETWEEN 1 AND 4294967295 AND menu_id BETWEEN 1 AND 4294967295
            AND valid_from < valid_until AND date_from <= date_to AND effect IN ('ALLOW', 'DENY')
            AND item_id ~ '[^[:space:]]' AND object_id ~ '[^[:space:]]' AND source_version ~ '[^[:space:]]'
            AND scope_kind ~ '[^[:space:]]' AND scope_key ~ '[^[:space:]]'
            AND (scope_kind <> 'SELF' OR scope_key = 'SELF')
            AND (group_key IS NULL OR group_key ~ '[^[:space:]]')
            AND resource_code ~ '[^[:space:]]' AND action_code ~ '[^[:space:]]'
            AND (flow_action IS NULL OR flow_action ~ '[^[:space:]]')
            AND (node_code IS NULL OR node_code ~ '[^[:space:]]' AND flow_action IS NOT NULL)
            AND reason ~ '[^[:space:]]' AND (revoke_reason IS NULL OR revoke_reason ~ '[^[:space:]]')
            AND jsonb_typeof(field_policy) <> 'null' AND jsonb_typeof(state_set) <> 'null'
            AND jsonb_typeof(ceiling) <> 'null'
        );
    END IF;

    -- 直授不经由任何角色；账套、账号和成员必须属于同一家企业。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_book') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_book
            FOREIGN KEY (tenant_id, book_id) REFERENCES hcm_book(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_user') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_user
            FOREIGN KEY (tenant_id, user_id) REFERENCES sys_users(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_member') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_member
            FOREIGN KEY (tenant_id, membership_id, user_id) REFERENCES sys_memberships(tenant_id, id, user_id);
    END IF;
    -- 必须绑定本账号的真实历史身份，不因重绑或撤销删除历史。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_binding') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_binding
            FOREIGN KEY (binding_id, user_id) REFERENCES hcm_person_binding(id, user_id);
    END IF;
    -- 撤销人可为空，以支持组织改隶等系统自动收回。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_assigner') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_assigner
            FOREIGN KEY (tenant_id, assigned_by) REFERENCES sys_users(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='hcm_direct_grant'::regclass AND conname='fk_hcm_direct_revoker') THEN
        ALTER TABLE hcm_direct_grant ADD CONSTRAINT fk_hcm_direct_revoker
            FOREIGN KEY (tenant_id, revoked_by) REFERENCES sys_users(tenant_id, id);
    END IF;
END
$direct$;
