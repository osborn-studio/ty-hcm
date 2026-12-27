-- 0009 保护增量在已持有安装互斥和表锁的事务中重建。兼容期 ck_per_term 只有三轴，
-- 原始用工类型在 employment.relation_kind 保留，不从旧雇佣动态扩展新轴枚举。
ALTER TABLE hcm_per_term DROP CONSTRAINT ck_per_term;
ALTER TABLE hcm_per_term ADD CONSTRAINT ck_per_term
    CHECK (id>0 AND axis IN ('STATUS','GRADE','PAY_BASIS','RELATION')
        AND value_key ~ '[^[:space:]]' AND proof_ref ~ '[^[:space:]]'
        AND (axis<>'STATUS' OR value_key IN ('PROBATION','REGULAR'))
        AND (axis<>'RELATION' OR value_key IN ('FULL_TIME','PART_TIME','INTERN','LABOR'))
        AND (valid_until IS NULL OR valid_from<valid_until) AND (replaced_by IS NULL OR replaced_by>0));
