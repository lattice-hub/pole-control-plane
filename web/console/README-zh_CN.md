# Lattice.Hub Console

Pole Control Plane 的管理控制台，基于 React、Vite 和 Fluent UI React v9 构建。

## 本地开发

```bash
npm install --legacy-peer-deps
npm run dev
```

## 验证

```bash
npm run lint
npm run build:test
node scripts/verify-no-tdesign.mjs
```

控制台不得依赖或加载 TDesign React；公共控件统一维护在 `src/components/Fluent/`。

## 配置编辑器真实接口回归

在 `web/console` 目录运行。需要 Node.js 22 或更高版本、桌面版 Google Chrome、Helm 和 kubectl。OrbStack 的 `pole-ui-review` 应已部署本地 `pole-control-plane` 镜像，且当前账号能从配置分组列表打开 `default` 环境下的 `default/application.yml`。

```bash
npm ci --legacy-peer-deps
npm run test:config-editor:orbstack
```

登录凭据通过环境变量 `POLE_CONSOLE_USERNAME` 和 `POLE_CONSOLE_PASSWORD` 提供，也可使用仓库根目录本地 `.env` 的 `USERNAME` 和 `PASSWORD`。请勿提交凭据。

- 主入口固定为 [本地 Console](http://lattice-hub.localhost/)。脚本限制配置请求为查询与预览，刷新后核对模板、配置状态和编辑器内容。
- 写入阶段在 `orbstack` 上创建随机命名的 `pole-editor-e2e-*` 命名空间，使用相同镜像和独立 MySQL。脚本验证双环境草稿、条件取值、灰度匹配、发布、历史版本及停止灰度，最后通过独立 API 会话回读。
- 运行账号需要在本地集群创建和删除命名空间、安装仓库内 Helm Chart、转发端口和查询存储卷的权限。正常退出、断言失败或收到中断信号时都会尝试清理。强制终止或集群失联后，请按日志中的临时命名空间核查残留。

这条命令独立于 `npm run test:unified-configuration`。它测试已部署的镜像，不会重建或升级主环境。
