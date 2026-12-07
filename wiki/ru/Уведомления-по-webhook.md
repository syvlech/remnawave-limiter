При нарушении limiter может отправить HTTP POST на `WEBHOOK_URL` (работает в обоих режимах). К каждому запросу добавляется `X-Timestamp` (unix-время отправки). Если задан `WEBHOOK_SECRET`, добавляются заголовки:

| Заголовок | Содержимое |
|-----------|------------|
| `X-Signature-V2` | `sha256=<hex>` — HMAC-SHA256 от строки `<X-Timestamp>.<тело>`. **Рекомендуемая проверка:** подпись покрывает и время, поэтому переигранный запрос с новым `X-Timestamp` её не пройдёт. Отбрасывайте запросы, у которых `X-Timestamp` старше нескольких минут |
| `X-Signature` | `sha256=<hex>` — HMAC-SHA256 только от тела. Для совместимости: защищает от подмены, но не от повтора |
| `X-Webhook-Secret` | Сам секрет, для простой сверки. Кто увидел один запрос, узнаёт секрет и может подписать что угодно — отключите `WEBHOOK_SECRET_HEADER=false`, если получатель проверяет подпись |

Проверка на получателе (псевдокод): `hmac_sha256(secret, ts + "." + body) == header["X-Signature-V2"]` и `now − ts < 300`.

Отправка не блокирует цикл мониторинга. При сетевой ошибке, 5xx или 429 доставка повторяется (до 3 попыток); 4xx считается осознанным отказом получателя и не повторяется. Событие переживает остановку сервиса: при SIGTERM limiter дожидается отправки, а не теряет её.

**Пример payload:**

```json
{
  "event": "violation_detected",
  "action_mode": "auto",
  "user": {
    "user_id": 123,
    "username": "john",
    "email": "john@example.com",
    "telegram_id": 123456789,
    "subscription_url": "https://panel.example.com/sub/abc"
  },
  "violation": {
    "ips": [
      { "ip": "1.2.3.4", "node_name": "DE-1", "node_uuid": "node-uuid-1", "last_seen": "2025-11-29T12:00:00Z", "asn": 24940, "asn_org": "Hetzner Online GmbH" },
      { "ip": "5.6.7.8", "node_name": "US-1", "node_uuid": "node-uuid-2", "last_seen": "2025-11-29T12:01:00Z" }
    ],
    "ip_count": 5,
    "device_limit": 3,
    "tolerance": 1,
    "effective_limit": 4,
    "violation_count_24h": 3,
    "device_group_count": 5,
    "grouping_mode": "ip"
  },
  "action": { "auto_disable_duration_min": 10 },
  "timestamp": "2025-11-29T12:05:00Z"
}
```

| Поле | Описание |
|------|----------|
| `event` | `violation_detected` при бане; `soft_violation_detected` для «мягкого» предупреждения (`AUTO_NOTIFY_SOFT`) |
| `action_mode` | `manual` или `auto` |
| `user` | Данные пользователя (user_id, username, email, telegram_id, subscription_url) |
| `violation.ips` | Активные IP с нодой и временем последней активности |
| `violation.ip_count` | Количество уникальных IP |
| `violation.device_limit` / `tolerance` / `effective_limit` | Лимит, допуск и эффективный лимит (`device_limit + tolerance`) |
| `violation.violation_count_24h` | Нарушений за 24 часа |
| `violation.grouping_mode` | По чему считались устройства: `ip`, `subnet` или `asn` |
| `violation.device_group_count` | Итоговое число «устройств» в выбранном режиме — именно оно сравнивается с лимитом |
| `violation.subnet_count` / `asn_group_count` | Число подсетей / ASN-групп. Присутствуют, только если режим включён |
| `violation.ips[].asn` / `asn_org` | Номер и название провайдера. Присутствуют, только если база MaxMind загружена и ASN определился |
| `action.auto_disable_duration_min` | Длительность блокировки в минутах (0 = перманентная) |
| `timestamp` | Время обнаружения (ISO 8601) |
