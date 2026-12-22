-- 同一明确组织的主核算区间由数据库兜底。展开下级后的冲突在企业写锁内另核。
DO $books$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_book_org'::regclass AND conname = 'ck_hcm_book_org') THEN
        ALTER TABLE hcm_book_org ADD CONSTRAINT ck_hcm_book_org CHECK (
            org_id BETWEEN 1 AND 4294967295 AND purpose IN ('PRIMARY','SUMMARY')
            AND length(btrim(business)) > 0 AND length(btrim(evidence)) > 0
            AND (valid_until IS NULL OR valid_until > valid_from)
            AND (request_key IS NULL AND digest IS NULL AND approval_id IS NULL
                OR request_key IS NOT NULL AND approval_id IS NOT NULL AND digest IS NOT NULL AND length(digest) = 64)
        );
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_book_org'::regclass AND conname = 'fk_hcm_book_org_book') THEN
        ALTER TABLE hcm_book_org ADD CONSTRAINT fk_hcm_book_org_book
            FOREIGN KEY (tenant_id, book_id) REFERENCES hcm_book(tenant_id, id);
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'hcm_book_org'::regclass AND conname = 'ex_hcm_book_org_primary') THEN
        ALTER TABLE hcm_book_org ADD CONSTRAINT ex_hcm_book_org_primary
            EXCLUDE USING gist (tenant_id WITH =, org_id WITH =, business WITH =,
                tstzrange(valid_from, valid_until, '[)') WITH &&) WHERE (purpose = 'PRIMARY');
    END IF;
END
$books$;
