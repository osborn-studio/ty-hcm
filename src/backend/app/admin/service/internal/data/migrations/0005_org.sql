-- 组织核准版本独立于账套。平台原树提供稳定组织编号，不能用账套分割同一修订。
-- 原 id 已全局唯一，补充企业和编号的复合唯一索引作为历史关联的目标，不改原表内容。
CREATE UNIQUE INDEX IF NOT EXISTS ux_hcm_org_unit_tenant_id ON sys_org_units (tenant_id, id);

DO $org$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_org_version'::regclass AND conname = 'ck_hcm_org_version') THEN
        ALTER TABLE hcm_org_version ADD CONSTRAINT ck_hcm_org_version CHECK (
            id > 0 AND tenant_id BETWEEN 1 AND 4294967295 AND org_id BETWEEN 1 AND 4294967295
            AND actor_id BETWEEN 1 AND 4294967295
            AND (parent_id IS NULL OR parent_id BETWEEN 1 AND 4294967295 AND parent_id <> org_id)
            AND (leader_id IS NULL OR leader_id BETWEEN 1 AND 4294967295)
            AND (merge_id IS NULL OR merge_id BETWEEN 1 AND 4294967295 AND merge_id <> org_id)
            AND status IN ('ON','OFF') AND btrim(kind) <> '' AND btrim(name) <> '' AND btrim(code) <> ''
            AND btrim(approval_id) <> '' AND btrim(evidence) <> ''
            AND (valid_until IS NULL OR valid_until > valid_from)
        );
    END IF;

    -- 新增、改隶和合并均须先取得本企业原树中的稳定编号，归档不得删除历史关联。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_org_version'::regclass AND conname = 'fk_hcm_org_version_unit') THEN
        ALTER TABLE hcm_org_version ADD CONSTRAINT fk_hcm_org_version_unit
            FOREIGN KEY (tenant_id, org_id) REFERENCES sys_org_units(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_org_version'::regclass AND conname = 'fk_hcm_org_version_parent') THEN
        ALTER TABLE hcm_org_version ADD CONSTRAINT fk_hcm_org_version_parent
            FOREIGN KEY (tenant_id, parent_id) REFERENCES sys_org_units(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_org_version'::regclass AND conname = 'fk_hcm_org_version_merge') THEN
        ALTER TABLE hcm_org_version ADD CONSTRAINT fk_hcm_org_version_merge
            FOREIGN KEY (tenant_id, merge_id) REFERENCES sys_org_units(tenant_id, id);
    END IF;

    -- 业务日使用含起不含止的日历区间，空截止表示持续有效。预约与已生效记录共享同一约束。
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_org_version'::regclass AND conname = 'ex_hcm_org_version_period') THEN
        ALTER TABLE hcm_org_version ADD CONSTRAINT ex_hcm_org_version_period
            EXCLUDE USING gist (tenant_id WITH =, org_id WITH =, daterange(valid_from, valid_until, '[)') WITH &&);
    END IF;
END
$org$;
