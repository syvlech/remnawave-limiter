<p align="center">
  <img src="assets/logo.svg" width="128" height="128" alt="Remnawave Limiter">
</p>

<h1 align="center">Remnawave Limiter</h1>

<p align="center"><b>Централизованный контроль устройств для Remnawave</b></p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/releases/latest"><img src="https://img.shields.io/github/v/release/syvlech/remnawave-limiter" alt="Release"></a>
  <a href="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml"><img src="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://www.gnu.org/licenses/gpl-3.0"><img src="https://img.shields.io/badge/License-GPLv3-blue.svg" alt="License: GPL v3"></a>
</p>

<p align="center">
  <b>Русский</b> · <a href="README_en.md">English</a> · <a href="README_zh.md">简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/wiki"><b>📖 Документация в Wiki</b></a>
</p>

Remnawave Limiter следит, чтобы пользователи панели Remnawave не подключались с большего числа устройств, чем им разрешено. Через API панели он собирает активные IP каждого пользователя со всех нод, сравнивает их с лимитом устройств (`hwidDeviceLimit`) и при превышении присылает в Telegram алерт с кнопками или сам отключает подписку на время.

Ставить что-либо на ноды не нужно: limiter — один Go-бинарник рядом с панелью, состояние хранится в Redis.

## Возможности

- **Лимит устройств по всем нодам** с допуском, порогом нарушений и группировкой IP по подсетям или провайдерам (ASN) против ложных срабатываний
- **Ручной и автоматический режимы**: алерт с кнопками или автоотключение с восстановлением по таймеру
- **Мониторинг трафика**: всплески и постоянно высокий трафик относительно нормы самого пользователя
- **Общий HWID**: повторные пробные периоды с одного устройства
- **Связанные подписки**: бан и восстановление всех подписок одного клиента сразу
- **Управление из Telegram**: `/settings` меняет параметры без перезапуска, `/stats` и ежедневный отчёт
- **Webhook** с HMAC-подписью, `/healthz`, JSON-логи, интерфейс на русском, английском и китайском

## Быстрый старт

Нужны Docker с Docker Compose, панель **Remnawave 3.0.0+** с API-токеном и Telegram-бот от [@BotFather](https://t.me/BotFather).

```bash
mkdir -p /opt/remnawave-limiter && cd /opt/remnawave-limiter
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/docker-compose.yml
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/.env.example
cp .env.example .env && nano .env
docker compose up -d && docker compose logs -f limiter
```

В `.env` обязательно заполнить `REMNAWAVE_API_URL`, `REMNAWAVE_API_TOKEN`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` и `TELEGRAM_ADMIN_IDS`. Какие права дать токену и какую версию брать для панели 2.x, написано на странице [Установка](https://github.com/syvlech/remnawave-limiter/wiki/Установка).

## Документация

Подробности — в [Wiki](https://github.com/syvlech/remnawave-limiter/wiki):

| Раздел | О чём |
|---|---|
| [Установка](https://github.com/syvlech/remnawave-limiter/wiki/Установка) | требования, права API-токена, выбор версии, запуск и обновление |
| [Конфигурация](https://github.com/syvlech/remnawave-limiter/wiki/Конфигурация) | все параметры `.env` по группам |
| [Лимиты и нарушения](https://github.com/syvlech/remnawave-limiter/wiki/Лимиты-и-нарушения) | откуда берётся лимит, допуск, порог нарушений и кулдаун |
| [Ручной и автоматический режимы](https://github.com/syvlech/remnawave-limiter/wiki/Ручной-и-автоматический-режимы) | алерт с кнопками, автоотключение и предупреждения в пределах допуска |
| [Связанные подписки](https://github.com/syvlech/remnawave-limiter/wiki/Связанные-подписки) | бан и восстановление нескольких подписок одного клиента |
| [Бот в Telegram](https://github.com/syvlech/remnawave-limiter/wiki/Бот-в-Telegram) | команды, `/settings`, ежедневный отчёт, проверка обновлений |
| [Уведомления по webhook](https://github.com/syvlech/remnawave-limiter/wiki/Уведомления-по-webhook) | формат запроса, подписи HMAC, повторные попытки |
| [Мониторинг трафика](https://github.com/syvlech/remnawave-limiter/wiki/Мониторинг-трафика) | всплески и постоянно высокий трафик |
| [Общий HWID](https://github.com/syvlech/remnawave-limiter/wiki/Общий-HWID) | повторные пробные периоды с одного устройства и действия над ними |
| [Частые вопросы](https://github.com/syvlech/remnawave-limiter/wiki/Частые-вопросы) | Chat ID, недоступная панель, Redis, лимит пользователя |

## Поддержка и лицензия

[GitHub Issues](https://github.com/syvlech/remnawave-limiter/issues) · GNU GPL v3.0 — см. [LICENSE](LICENSE)
