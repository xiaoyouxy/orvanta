# 更新日志

本文件按版本记录仓库面向用户与运维的变更，使用 `scripts/update-changelog.sh` 基于 Conventional Commits 自动生成，发版打 tag 前提交随代码归档。

## [Unreleased]

- 暂无未发布变更

## [v1.6.6] - 2026-12-08

### 新增功能

- 支持静态 IP 产品线返利配置及续费升配推广归因 (`c976da6`)

### 问题修复

- 修复商品编辑弹窗缺失分类误报非末级分类错误 (`b9a9def`)

## [v1.6.5] - 2026-12-04

### 问题修复

- 收敛渠道访客键命名空间唯一真源并补齐公开端隔离守卫 (`af806c1`)
- 加固外键父表行锁、联表软删与 SQLite 外键测试守卫 (`8b0b0c2`)

### 重构优化

- 抽离前端最新请求守卫并新增手写 Seq 棘轮守卫 (`cde050a`)

### 文档变更

- 同步更新 AGENTS.md 自动化守卫对照表 (`8083b61`)

## [v1.6.4] - 2026-12-04

### 新增功能

- 支持静态 IP 每30天最低盈利与可配置周期折扣定价 (`d392fc2`)
- 新增静态 IP 最低盈利与周期折扣前后台配置及展示 (`5bc5946`)
- 后台静态 IP 路由列表展示毛利与毛利率 (`a8df0bd`)

### 问题修复

- 修复 PostgreSQL 下新建静态 IP 产品线触发商品分类外键失败 (`6215b6e`)

## [v1.6.3] - 2026-12-04

### 新增功能

- 新增返利佣金不可变快照、历史基准迁移并修复拆单基数拆分 (`6d61576`)
- 实现订单事务发佣、统一幂等佣金重算及提现退款预警核销 (`a7b5645`)
- 补齐返利四项看板闭环、多端脱敏对账与游客同邮箱自推拦截 (`07334b6`)
- 新增合伙人专属返利比例、两段封顶引擎、配置脱敏与财务 RBAC (`5da717a`)
- 新增合伙人专属比例与封顶前后台 UI 及权限按钮控制 (`0ac523f`)
- 新增推广客户关系表、全路径注册绑码与后台邀请人改绑审计 (`af049d4`)
- 新增前端注册归因透传、推广客户列表与后台邀请人管理 UI (`cf53e6f`)

### 问题修复

- 修复返利提现退款 PG 死锁、并发拆单与打款兄弟行待扣转移 (`618fefd`)
- 修复 Gate-2 提现打款并发锁、Bot 访客键隔离、软删过滤与前端列表竞态 (`17edf93`)
- 补齐 Bot 下单访客键对称性、真实 EXPLAIN 校验与软删推广人可见性 (`94837de`)

### 文档变更

- 新增变更日志脚本并更新 v1.6.3 变更日志 (`2074efb`)

## [v1.6.2] - 2026-12-03

### 新增功能

- 加固 IPDeep 静态 IP 汇率防呆、余额预警、部分开通与退款回收链路 (`a296b15`)
- 后台补齐 IPDeep 汇率防呆、余额阈值告警与静态 IP 释放操作 (`620f8c1`)
- 静态 IP 到期提醒改北京时间并提示提前 12 小时停续 (`d42c088`)
- 静态 IP 补齐非标准城市中文兜底与选购页买前须知 (`826f94e`)
- 我的静态 IP 支持买家备注编辑、持久化与关键词检索 (`7e96898`)
- 我的静态 IP 支持批量复制导出、单字段复制与客户端配置指引 (`feb84c9`)
- 后台静态 IP 支持按用户邮箱、上游单号与国家代码检索并展示邮箱 (`a1acd93`)
- 后台支持静态 IP 订单采购单三页互跳并隐藏 IPDeep 无效取消按钮 (`733692a`)
- 静态 IP 选购页未登录选型在登录注册与 OAuth 链路中完整保留 (`24911cd`)
- 静态 IP 续费与升配支付成功后自动回跳资产页并刷新状态 (`f5a4185`)
- 静态 IP 后台展示运营可读规格并支持国家筛选 (`3197e0d`)

### 问题修复

- 前台修正静态 IP 自动交付标签、SKU 展示与支付后自动轮询 (`deca7ac`)
- 补齐后台静态 IP 与订单采购单跨页 RBAC 权限及前端守卫 (`6313608`)
- 修复中期评审发现的路由兜底、emoji 备注截断、Clash YAML 与后台跨页权限守卫 (`8512df5`)
- 前台三套模板静态 IP 页面移动端避让底部导航栏与安全区 (`0000e16`)
- 修复终审发现的支付后待处理状态序列化、拆单与续费升配互跳及筛选清理问题 (`df15607`)

### 重构优化

- 优化静态 IP 供应页新增续费方案弹窗布局与表单语义 (`d0d1b53`)

## [v1.6.1] - 2026-12-01

### 新增功能

- 支持上游采购失败订单在订单列表手动发货并优化操作列布局 (`0c7fa98`)

## [v1.6.0] - 2026-12-01

### 新增功能

- 新增 IPDeep 静态代理协议适配与站点连接退场开关 (`e76cc8c`)
- 补齐采购提交幂等租约、部分开通挂起告警与字符串单号对账 (`59eb71c`)
- 落地 staticip 首购闭环、方案 2A 选品定价与前后台实例查询 (`0b080f4`)
- 落地 staticip 续费下单链路、原连接强路由与到期定时提醒 (`a1c13bb`)
- 落地静态 IP 后台管理、前台三套模板与三语国际化 (`e864f75`)
- 优化我的静态 IP 页面层级并支持按协议适配复制格式 (`10246f0`)
- 简化静态 IP 商品导入并接入真实目录报价 (`714e370`)
- 新增隐藏商品可见性字段并隔离六个对外与分销出口 (`8af730b`)
- 补齐上游能力矩阵、IPDEEP 缺货码归一化与异构 Mock 测试底座 (`c7113e5`)
- 支持事务内按 Reference 幂等钱包自动退款及采购退款桥接 (`ac378e6`)
- 新增 staticipsupply 核心模块、路由熔断表及前后台目录路由接口 (`03929a9`)
- 打通静态 IP 新购三态路由、无健康路由自动退款与首购续费键对齐 (`622e005`)
- 实现采购确定性失败自动退款、同步缺货切流与停续窗口双端拦截 (`b076a6e`)
- 支持采购单 failed_definitive 对账一致性与后台状态筛选 (`292de1a`)
- 实现静态 IP 单主锚点批量重算引擎、负毛利停路由与后台供给管理页 (`79c1b6f`)
- 新增前台静态 IP 独立选购台、导航入口与售后能力展示 (`bfb821b`)
- 支持后台静态 IP 路由编辑弹窗直接修改本地零售价与人工锁价 (`7d1b393`)
- terminate static IP operations across cancel and procurement paths with reopen CAS (`a7d4859`)
- auto-initialize static IP supply renew plans and add admin management panel (`be4f4c3`)
- surface site connection balance and static IP pricing config with admin order links (`79bfe21`)
- add static IP summary endpoint, cart route marker, and multi-template guidance (`d6ef895`)
- add self-service static IP random password reset with sync overwrite guard (`74a0af2`)
- add bandwidth change pricing projection, spec_key migration, and row CAS lock (`bad613b`)
- complete static IP bandwidth change ordering, procurement fulfillment, and UI flow (`1cc29dc`)
- 重命名项目品牌为 ORVANTA 并移除系统无关展示 (`09ed76e`)

### 问题修复

- 收敛 GORM bool 默认值落盘并新增领域 SKUID/布尔标签静态守卫 (`3321cc2`)
- 修复 jsonmap/jsonslice 扫描 SQLite 文本静默丢失与 orderadapter 类型化 nil 崩溃 (`46b73fd`)
- 默认 CORS 允许 X-Lang 并支持前端动态代理目标端口 (`1e0ea49`)
- 补齐静态 IP 重复交付字段更新与用户侧停续截止及能力透出 (`5c74da3`)
- align static IP renew cutoff updates and preserve manual renew plan pricing (`4b4ea1b`)
- 修复静态 IP 闭环审查发现的终态复活、并发覆盖、币种与前端识别缺陷 (`e38547b`)
