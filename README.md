# Gozon - Интернет-магазин

Домашнее задание №4 по курсу "Проектирование программных систем".

Проект представляет собой упрощённую модель интернет-магазина, построенную на микросервисной архитектуре. Основная идея — показать, как разные сервисы могут общаться между собой асинхронно через очередь сообщений, при этом не теряя данные и не обрабатывая одно и то же сообщение дважды.

> **Почему Gozon?**  
> Название — игра слов: **Go** (язык программирования) + O**zon** (российский интернет-магазин) = **Gozon**

## Что делает проект

Система состоит из двух основных сервисов:
- **Orders Service** — принимает заказы от пользователей
- **Payments Service** — управляет балансом и проводит оплату

Когда пользователь создаёт заказ, Orders Service отправляет запрос на оплату в Payments Service через RabbitMQ. Payments Service проверяет баланс, списывает деньги (если хватает) и отправляет результат обратно. Orders Service получает ответ и обновляет статус заказа.

Всё это происходит асинхронно — пользователь сразу получает ответ о создании заказа, а оплата происходит в фоне.

## Использованные паттерны

- **Transactional Outbox** — сообщения сохраняются в БД в той же транзакции, что и основные данные. Это гарантирует, что сообщение не потеряется, даже если сервис упадёт сразу после сохранения заказа.

- **Transactional Inbox** — входящие сообщения сначала записываются в специальную таблицу. Это позволяет отсеивать дубликаты и гарантировать exactly-once обработку.

- **Idempotent Consumer** — каждое сообщение имеет уникальный event_id. Если сообщение приходит повторно, оно просто игнорируется.

## Технологии

- Go 1.21
- PostgreSQL (отдельная БД для каждого сервиса)
- RabbitMQ
- Docker & Docker Compose
- Nginx (для фронтенда)

## Как запустить

```bash
# Клонировать репозиторий и перейти в папку
cd sd-hw-4

# Запустить всё через Docker Compose
docker compose up --build

# Или в фоновом режиме
docker compose up -d --build
```

После запуска доступны:
- http://localhost:3000 — веб-интерфейс
- http://localhost:8080 — API
- http://localhost:15672 — RabbitMQ Management (guest/guest)

## Примеры запросов

```bash
# Создать аккаунт
curl -X POST http://localhost:8080/api/v1/accounts \
  -H "Content-Type: application/json" \
  -d '{"user_id": "ivan"}'

# Пополнить баланс
curl -X POST http://localhost:8080/api/v1/accounts/deposit \
  -H "Content-Type: application/json" \
  -d '{"user_id": "ivan", "amount": 5000}'

# Создать заказ
curl -X POST http://localhost:8080/api/v1/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id": "ivan", "amount": 1500}'

# Проверить статус заказа
curl http://localhost:8080/api/v1/orders/\{order_id\}

# Проверить баланс
curl http://localhost:8080/api/v1/accounts/ivan/balance
```

## Структура проекта

```
├── frontend/           # Веб-интерфейс (HTML/CSS/JS)
├── services/
│   ├── gateway/        # API Gateway — роутинг запросов
│   ├── orders/         # Сервис заказов
│   └── payments/       # Сервис платежей
├── pkg/
│   ├── models/         # Общие модели данных
│   └── rabbitmq/       # Обёртка над RabbitMQ
├── api/
│   ├── openapi.yaml    # OpenAPI спецификация
│   └── postman_collection.json
└── docker-compose.yml
```

## API

### Payments Service
| Метод | Endpoint | Описание |
|-------|----------|----------|
| POST | /api/v1/accounts | Создать аккаунт |
| POST | /api/v1/accounts/deposit | Пополнить баланс |
| GET | /api/v1/accounts/:user_id/balance | Получить баланс |

### Orders Service
| Метод | Endpoint | Описание |
|-------|----------|----------|
| POST | /api/v1/orders | Создать заказ |
| GET | /api/v1/orders/:order_id | Получить заказ по ID |
| GET | /api/v1/orders/user/:user_id | Список заказов пользователя |

## Как это работает

1. Пользователь создаёт заказ через API
2. Orders Service сохраняет заказ в БД со статусом `pending`
3. В той же транзакции в таблицу outbox записывается событие `PaymentRequest`
4. Фоновый процесс читает outbox и отправляет сообщения в RabbitMQ
5. Payments Service получает сообщение, проверяет что оно не дубликат (inbox)
6. Если баланса хватает — списывает деньги, иначе отклоняет
7. Результат записывается в outbox Payments Service
8. Orders Service получает результат и обновляет статус заказа на `paid` или `failed`

## Автор

Качаев Дмитрий