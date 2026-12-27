-- 调用方已锁表并负责四列唯一键。整个替换沿用安装事务，不在此处提交。
ALTER TABLE hcm_per_seat DROP CONSTRAINT IF EXISTS ex_per_seat_unit;
ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_unit
 EXCLUDE USING gist (tenant_id WITH =,quota_key WITH =,unit_key WITH =,
    daterange(valid_from,valid_until,'[)') WITH &&)
 WHERE (superseded_by IS NULL AND (state IN ('HELD','USED') OR segment_id IS NOT NULL));

-- 同一企业的稳定段号在任一业务日仅占一次，换单位、换修订或换片号不能重复占用。
ALTER TABLE hcm_per_seat DROP CONSTRAINT IF EXISTS ex_per_seat_segment;
ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_segment
 EXCLUDE USING gist (tenant_id WITH =,segment_no WITH =,daterange(valid_from,valid_until,'[)') WITH &&)
 WHERE (superseded_by IS NULL AND (state IN ('HELD','USED') OR segment_id IS NOT NULL));
