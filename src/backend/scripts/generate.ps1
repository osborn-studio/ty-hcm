# 仅使用当前项目的 Protobuf、Ent 和 Wire 定义重生成产物。
param([ValidateSet('api','openapi','ts','ent','wire','all')][string]$Target='all')
$ErrorActionPreference='Stop'
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    # 固定模块边界，不引入其他工程的工作区。
    $env:GOWORK='off'
    if ($Target -in 'all','ent') {
        Push-Location app/admin/service/internal/data/ent
        try {
            ent generate --feature sql/lock,sql/modifier ./schema
            if ($LASTEXITCODE) { throw 'Ent 生成失败' }
        } finally { Pop-Location }
    }
    if ($Target -in 'all','api','openapi','ts') {
        Push-Location api
        try {
            foreach ($step in @('api','openapi','ts')) {
                if ($Target -notin 'all',$step) { continue }
                # 限定输入路径，更新 HCM 及通用目录契约。
                buf generate --template "buf.$step.gen.yaml" --path protos/hcm --path protos/identity --path protos/admin
                if ($LASTEXITCODE) { throw "$step 生成失败" }
            }
        } finally { Pop-Location }
    }
    if ($Target -in 'all','wire') {
        wire ./app/admin/service/cmd/server
        if ($LASTEXITCODE) { throw 'Wire 生成失败' }
    }
} finally { Pop-Location }
