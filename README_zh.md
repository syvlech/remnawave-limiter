<p align="center">
  <img src="assets/logo.svg" width="128" height="128" alt="Remnawave Limiter">
</p>

<h1 align="center">Remnawave Limiter</h1>

<p align="center"><b>Remnawave 的集中式设备控制</b></p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/releases/latest"><img src="https://img.shields.io/github/v/release/syvlech/remnawave-limiter" alt="Release"></a>
  <a href="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml"><img src="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://www.gnu.org/licenses/gpl-3.0"><img src="https://img.shields.io/badge/License-GPLv3-blue.svg" alt="License: GPL v3"></a>
</p>

<p align="center">
  <a href="README.md">Русский</a> · <a href="README_en.md">English</a> · <b>简体中文</b>
</p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/wiki/概述"><b>📖 Wiki 文档</b></a>
</p>

Remnawave Limiter 确保 Remnawave 面板的用户不会使用超过允许数量的设备连接。它通过面板 API 收集每个用户在所有节点上的活跃 IP，与设备限额（`hwidDeviceLimit`）比较；超限时在 Telegram 中发送带操作按钮的告警，或自动临时停用订阅。

无需在节点上安装任何组件：limiter 是部署在面板旁的单个 Go 程序，状态保存在 Redis 中。

## 功能

- **跨所有节点的设备限额**，支持容差、违规次数阈值，以及按子网或网络服务商（ASN）对 IP 分组，减少误判
- **手动与自动模式**：发送带按钮的告警，或自动停用并按定时恢复
- **流量监控**：相对用户自身常态的流量突增与持续高流量
- **共用 HWID**：发现同一设备重复领取试用
- **关联订阅**：同时停用和恢复同一客户的所有订阅
- **通过 Telegram 管理**：`/settings` 无需重启即可修改参数，另有 `/stats` 和每日报告
- 带 HMAC 签名的 **Webhook**、`/healthz`、JSON 日志，界面支持俄语、英语和简体中文

## 快速开始

需要 Docker 和 Docker Compose、带 API 令牌的 **Remnawave 3.0.0+** 面板，以及通过 [@BotFather](https://t.me/BotFather) 创建的 Telegram 机器人。

```bash
mkdir -p /opt/remnawave-limiter && cd /opt/remnawave-limiter
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/docker-compose.yml
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/.env.example
cp .env.example .env && nano .env
docker compose up -d && docker compose logs -f limiter
```

`.env` 中必须填写 `REMNAWAVE_API_URL`、`REMNAWAVE_API_TOKEN`、`TELEGRAM_BOT_TOKEN`、`TELEGRAM_CHAT_ID` 和 `TELEGRAM_ADMIN_IDS`。令牌需要哪些权限范围、2.x 面板应使用哪个版本，见[安装](https://github.com/syvlech/remnawave-limiter/wiki/安装)页面。

## 文档

详细内容见 [Wiki](https://github.com/syvlech/remnawave-limiter/wiki/概述)：

| 页面 | 内容 |
|---|---|
| [安装](https://github.com/syvlech/remnawave-limiter/wiki/安装) | 要求、API 令牌权限范围、版本选择、启动与更新 |
| [配置](https://github.com/syvlech/remnawave-limiter/wiki/配置) | 按分组列出的全部 `.env` 参数 |
| [限额与违规](https://github.com/syvlech/remnawave-limiter/wiki/限额与违规) | 限额来源、容差、违规次数阈值与冷却时间 |
| [手动与自动模式](https://github.com/syvlech/remnawave-limiter/wiki/手动与自动模式) | 带按钮的告警、自动停用以及容差范围内的告警 |
| [关联订阅](https://github.com/syvlech/remnawave-limiter/wiki/关联订阅) | 同时停用和恢复同一客户的多个订阅 |
| [Telegram 机器人](https://github.com/syvlech/remnawave-limiter/wiki/Telegram-机器人) | 命令、`/settings`、每日报告、检查更新 |
| [Webhook 通知](https://github.com/syvlech/remnawave-limiter/wiki/Webhook-通知) | 请求格式、HMAC 签名、重试 |
| [流量监控](https://github.com/syvlech/remnawave-limiter/wiki/流量监控) | 流量突增与持续高流量 |
| [共用 HWID](https://github.com/syvlech/remnawave-limiter/wiki/共用-HWID) | 同一设备重复领取试用及相应处置 |
| [常见问题](https://github.com/syvlech/remnawave-limiter/wiki/常见问题) | Chat ID、面板不可用、Redis、修改用户限额 |

## 支持与许可证

[GitHub Issues](https://github.com/syvlech/remnawave-limiter/issues) · GNU GPL v3.0——参见 [LICENSE](LICENSE)
