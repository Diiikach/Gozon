# Gozon - Интернет-магазин

Микросервисная архитектура для интернет-магазина с асинхронным межсервисным взаимодействием.

## Выполненные критерии

### ✅ Требования до 8 баллов

| Критерий | Статус | Описание |
|----------|--------|----------|
| **1. Основная функциональность (2 балла)** | ✅ | Реализован полный функционал Payments и Orders сервисов |
| **2. Архитектурное проектирование (5 баллов)** | ✅ | |
| 2a. Разделение на сервисы | ✅ | Order Service, Payments Service, API Gateway |
| 2b. Очереди сообщений | ✅ | RabbitMQ с at-least-once доставкой |
| 2c. Паттерны | ✅ | Transactional Outbox (Orders), Transactional Inbox+Outbox (Payments), Exactly-once семантика |
| 2d. Транспорт | ✅ | RabbitMQ с manual ack и идемпотентной обработкой |
| **3. Postman/Swagger (0.5 балла)** | ✅ | OpenAPI спецификация + Postman коллекция |
| **4. Docker (0.5 балла)** | ✅ | Dockerfile для каждого сервиса + docker-compose.yml |

### 🔲 Требования до 10 баллов (опционально)

| Критерий | Статус | Описание |
|----------|--------|----------|
| I. Фронтенд (2 балла) | 🔲 | Не реализован |
| II. WebSocket + Push (2 балла) | 🔲 | Не реализован |

## Архитектура

```
┌─────────────────┐
│   API Gateway   │ :8080
│    (routing)    │
└────────┬────────┘
         │
    ┌────┴────┐
    │         │
    ▼         ▼
┌───────┐ ┌──────────┐
│Orders │ │ Payments │
│Service│ │ Service  │
│ :8081 │ │  :8082   │
└───┬───┘ └────┬─────┘
    │          │
    │ RabbitMQ │
    └────┬─────┘
         │
    ┌────┴────┐
    │         │
    ▼         ▼
┌───────┐ ┌──────────┐
│Orders │ │ Payments │
│  DB   │ │    DB    │
└───────┘ └──────────┘
```

## Паттерны

### Transactional Outbox
- Orders Service использует outbox для гарантированной отправки `PaymentRequest`
- Payments Service использует outbox для гарантированной отправки `PaymentResult`

### Transactional Inbox
- Payments Service сохраняет входящие сообщения в inbox для дедупликации
- Orders Service сохраняет результаты оплаты в inbox

### Exactly-Once семантика
- Идемпотентность по `event_id` сообщения
- Проверка уже обработанных заказов по `order_id` в таблице транзакций
- CAS (Compare-and-Swap) для атомарного обновления баланса

## Запуск

### Полный запуск через Docker Compose

```bash
# Запуск всей системы
docker compose up --build

# Или в фоновом режиме
docker compose up -d --build

# Остановка
docker compose down

# Остановка с удалением данных
docker compose down -v
```

### Проверка работоспособности

```bash
# Health check
curl http://localhost:8080/health

# Создать счет
curl -X POST http://localhost:8080/api/v1/accounts \
  -H "Content-Type: application/json" \
  -d '{"user_id": "user-123"}'

# Пополнить счет
curl -X POST http://localhost:8080/api/v1/accounts/deposit \
  -H "Content-Type: application/json" \
  -d '{"user_id": "user-123", "amount": 10000}'

# Проверить баланс
curl http://localhost:8080/api/v1/accounts/user-123/balance

# Создать заказ
curl -X POST http://localhost:8080/api/v1/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id": "user-123", "amount": 5000}'

# Проверить статус заказа (подождите 1-2 секунды)
curl http://localhost:8080/api/v1/orders/{order_id}

# Список заказов пользователя
curl http://localhost:8080/api/v1/orders/user/user-123
```

## Локальная разработка

### Требования
- Go 1.21+
- Docker & Docker Compose
- PostgreSQL (или через Docker)
- RabbitMQ (или через Docker)

### Запуск инфраструктуры

```bash
# Запуск только баз данных и RabbitMQ
docker compose up postgres-orders postgres-payments rabbitmq
```

### Запуск сервисов локально

```bash
# Orders Service
DATABASE_URL="postgres://postgres:postgres@localhost:5432/orders?sslmode=disable" \
RABBITMQ_URL="amqp://guest:guest@localhost:5672/" \
PORT=8081 \
go run ./services/orders

# Payments Service
DATABASE_URL="postgres://postgres:postgres@localhost:5432/payments?sslmode=disable" \
RABBITMQ_URL="amqp://guest:guest@localhost:5672/" \
PORT=8082 \
go run ./services/payments

# API Gateway
PORT=8080 \
ORDERS_SERVICE_URL="http://localhost:8081" \
PAYMENTS_SERVICE_URL="http://localhost:8082" \
go run ./services/gateway
```

## API Документация

### OpenAPI/Swagger
Спецификация: [api/openapi.yaml](api/openapi.yaml)

### Postman
Коллекция: [api/postman_collection.json](api/postman_collection.json)

Импортируйте в Postman и используйте переменные:
- `gateway_url`: http://localhost:8080
- `orders_url`: http://localhost:8081
- `payments_url`: http://localhost:8082

### RabbitMQ Management UI
После запуска доступен по адресу: http://localhost:15672
- Username: guest
- Password: guest

## Структура проекта

```
.
├── api/
│   ├── openapi.yaml          # OpenAPI спецификация
│   └── postman_collection.json
├── pkg/
│   ├── config/               # Конфигурация
│   ├── database/             # Подключение к БД
│   ├── models/               # Общие модели
│   └── rabbitmq/             # RabbitMQ клиент
├── services/
│   ├── gateway/              # API Gateway
│   │   ├── main.go
│   │   └── Dockerfile
│   ├── orders/               # Orders Service
│   │   ├── handler/
│   │   ├── repository/
│   │   ├── service/
│   │   ├── main.go
│   │   └── Dockerfile
│   └── payments/             # Payments Service
│       ├── handler/
│       ├── repository/
│       ├── service/
│       ├── main.go
│       └── Dockerfile
├── docker-compose.yml
├── go.mod
└── README.md
```

## API Endpoints

### Payments Service

| Метод | Путь | Описание |
|-------|------|----------|
| POST | /api/v1/accounts | Создать счет |
| POST | /api/v1/accounts/deposit | Пополнить счет |
| GET | /api/v1/accounts/:user_id/balance | Получить баланс |

### Orders Service

| Метод | Путь | Описание |
|-------|------|----------|
| POST | /api/v1/orders | Создать заказ |
| GET | /api/v1/orders/:order_id | Получить заказ |
| GET | /api/v1/orders/user/:user_id | Список заказов |

## Сценарий оплаты заказа

1. Пользователь создает заказ (`POST /api/v1/orders`)
2. Orders Service сохраняет заказ со статусом `pending`
3. В той же транзакции сообщение `PaymentRequest` сохраняется в outbox
4. Outbox processor отправляет сообщение в RabbitMQ
5. Payments Service получает сообщение
6. Сообщение сохраняется в inbox (проверка дубликатов)
7. Выполняется списание средств (с CAS для атомарности)
8. Результат сохраняется в outbox
9. Outbox processor отправляет `PaymentResult` в RabbitMQ
10. Orders Service получает результат и обновляет статус заказа

## Гарантии

- **At-least-once доставка**: RabbitMQ с manual acknowledgment
- **Exactly-once обработка**: Inbox pattern + идемпотентность по order_id
- **Атомарность**: Transactional Outbox, CAS для баланса
- **Consistency**: Каждый сервис имеет свою БД

## Тестирование

### Сценарий успешной оплаты

```bash
# 1. Создаем счет
curl -X POST http://localhost:8080/api/v1/accounts \
  -H "Content-Type: application/json" \
  -d '{"user_id": "test-user"}'

# 2. Пополняем на 100 рублей (10000 копеек)
curl -X POST http://localhost:8080/api/v1/accounts/deposit \
  -H "Content-Type: application/json" \
  -d '{"user_id": "test-user", "amount": 10000}'

# 3. Создаем заказ на 50 рублей
ORDER_RESPONSE=$(curl -s -X POST http://localhost:8080/api/v1/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id": "test-user", "amount": 5000}')

ORDER_ID=$(echo $ORDER_RESPONSE | jq -r '.order.id')

# 4. Ждем обработки и проверяем статус
sleep 2
curl http://localhost:8080/api/v1/orders/$ORDER_ID

# 5. Проверяем баланс (должно быть 5000)
curl http://localhost:8080/api/v1/accounts/test-user/balance
```

### Сценарий недостаточного баланса

```bash
# 1. Создаем счет без пополнения
curl -X POST http://localhost:8080/api/v1/accounts \
  -H "Content-Type: application/json" \
  -d '{"user_id": "poor-user"}'

# 2. Пытаемся создать заказ
ORDER_RESPONSE=$(curl -s -X POST http://localhost:8080/api/v1/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id": "poor-user", "amount": 5000}')

ORDER_ID=$(echo $ORDER_RESPONSE | jq -r '.order.id')

# 3. Проверяем статус (должен быть failed)
sleep 2
curl http://localhost:8080/api/v1/orders/$ORDER_ID
```
