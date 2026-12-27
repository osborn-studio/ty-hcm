-- 安装前已有的隐藏行也须有原件、核准和不可变更的命令前后像。
-- 重启时新片可能已正常释放或另行更正，核对冻结版与编号，不要求后续版本回退。
DO $installed$
BEGIN
 IF EXISTS (
  SELECT FROM hcm_per_seat src
  LEFT JOIN hcm_per_evidence e ON (e.tenant_id,e.book_id,e.revision_id)=
   (src.tenant_id,src.origin_book_id,src.superseded_by) AND e.event_key='SEAT_REPLACE' AND e.edition=1
  LEFT JOIN hcm_per_change ch ON (ch.tenant_id,ch.book_id,ch.revision_id,ch.command_id)=
   (e.tenant_id,e.book_id,e.revision_id,e.command_id)
   AND (ch.object_kind,ch.object_id,ch.object_version)=('SEAT',src.id,src.version)
  -- 旧脚本未保护替代号时，缺少任一依据就让整次安装回滚。
  WHERE src.superseded_by IS NOT NULL AND (src.segment_id IS NULL OR e.id IS NULL
    OR (per_seat_authority(src)).id IS DISTINCT FROM e.id OR NOT per_seat_members(e)
    OR per_seat_archive(src,e) IS NOT TRUE
    OR e.basis->(src.id::text)->'before' IS DISTINCT FROM per_seat_image(src,src.version-1)
    OR ch.before_ref IS DISTINCT FROM format('SEAT:%s:%s',src.id,src.version-1)
    OR ch.after_ref IS DISTINCT FROM format('SEAT:%s:%s',src.id,src.version))
 ) THEN
  RAISE EXCEPTION '存量席位缺少核准替代依据' USING ERRCODE='23514',CONSTRAINT='ck_per_seat_evidence';
 END IF;
END
$installed$;
