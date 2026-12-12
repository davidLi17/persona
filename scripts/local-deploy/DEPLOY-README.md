## 纯新增迁移

默认拒绝任何迁移。仅当新文件只建表或为同次新增的表建简单索引，且已用隔离库实测新版迁移、旧版回退，才使用以下参数。修改旧文件、改表、删表、写数据和无法识别的语句都会被拒绝。

1. 用线上版初始化隔离库，记录目标表和迁移记录均不存在，再用候选服务端启动同一库，确认两者都已存在。换回线上程序，确认健康检查通过且助手连上。将结果写成 UTF-8 JSON，字段参照 deployment-evidence\additive-1212.json。baseline、candidate 和 rollbacks 分别记录建库、迁移和回退。table_and_ledger 的两个值依次表示目标表是否存在及对应迁移记录数。
2. 构建时给 Build-PersonaLocal.ps1 加 -AllowAdditiveMigrations -MigrationProof <本次验证记录的绝对路径>。服务端代码须与隔离验证时相同，回退记录须含当前线上提交和版本。构建清单会携带迁移文件列表和验证结果。
3. 给 Deploy-Persona.ps1 的预演和经授权的正式部署都加 -AllowAdditiveMigrations。预演仍须带 -PreflightOnly。入口会按提交重新核对清单，将 database_migrations 和 migration_compatibility 写入 result.json。保留在线与停服后的两次备份。回退时恢复旧程序，保留新表及数据。
