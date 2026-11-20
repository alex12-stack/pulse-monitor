# Pulse Monitor

Go backend для мониторинга сайтов, в разработке.

## Что работает

- CRUD мониторов: создание, список, изменение интервала и удаление.
- Ручная HTTP-проверка с сохранением статуса, продолжительности и сетевой ошибки в PostgreSQL.
- История проверок от новых к старым; каскадное удаление истории вместе с монитором.
- HTTP checker с контекстом, таймаутами и тестами на локальном сервере.
- Handler → Service → Repository, request ID, логирование, recovery и graceful shutdown.
- Unit- и интеграционные тесты PostgreSQL, примеры COMMIT/ROLLBACK.

| Метод | Маршрут | Действие |
|---|---|---|
| POST | `/monitors` | Создать монитор |
| GET | `/monitors` | Получить список |
| PATCH | `/monitors/{id}` | Изменить интервал |
| DELETE | `/monitors/{id}` | Удалить монитор |
| POST | `/monitors/{id}/check` | Выполнить и сохранить проверку |
| GET | `/monitors/{id}/checks` | Получить историю |
| GET | `/health` | Проверить соединение с PostgreSQL |

Планировщик, Redis и авторизация ещё не реализованы. Защита checker от SSRF пока отсутствует; приложение предназначено для локальной разработки.

## Запуск

Нужны Go 1.27.2 и PostgreSQL. Создайте базу и роль с доступом к ней. Из корня проекта задайте собственную строку подключения (ниже только шаблон):

```sh
export DATABASE_URL='postgres://USER:PASSWORD@localhost:5432/pulse?sslmode=disable'
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/000001_create_monitors.up.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/000002_create_check_results.up.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/000003_check_results_cascade.up.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/000004_check_result_details.up.sql
go run .
```

Миграции применяются вручную один раз и в указанном порядке. Автоматического учёта миграций нет. Откаты `.down.sql` применяются в обратном порядке и удаляют таблицы с данными. `sslmode=disable` предназначен для локальной разработки; для удалённой БД настройте TLS.

По умолчанию сервер слушает `localhost:8083`. Порт задаётся через `PORT`. Переменные читаются из окружения; `.env` автоматически не загружается.

```sh
curl http://localhost:8083/health
curl -i http://localhost:8083/monitors \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com","interval_seconds":60}'
```

Успешное создание: `201 Created`, например:

```json
{"id":1,"url":"https://example.com","interval_seconds":60}
```

URL очищается от пробелов по краям, требует схему `http`/`https` и hostname. Интервал: 10–3600 секунд. Некорректный запрос возвращает `400`, ошибка сохранения — `500`.

## Тесты

```sh
go test ./...
go test -race ./...
go vet ./...
```

Без `DATABASE_URL` тесты PostgreSQL пропускаются. Для полного прогона укажите отдельную тестовую базу с всеми четырьмя миграциями:

```sh
DATABASE_URL='postgres://USER:PASSWORD@localhost:5432/pulse_test?sslmode=disable' go test -race -v ./...
```

Тесты создают и удаляют собственные записи. Используйте отдельную тестовую базу.

## Файлы

- `main.go`, `config.go`, `middleware.go`: запуск, конфигурация и HTTP middleware.
- `monitor_handler.go`, `monitor_service.go`, `monitor_dto.go`, `monitor.go`: обработчик, бизнес-правила и модели.
- `database.go`, `postgres_monitor_repository.go`: подключение и SQL.
- `migrations/`: схема PostgreSQL.
- `*_test.go`: тесты. Пример транзакции находится только в `transaction_example_test.go` и не используется рабочим API.

Проект выделен из `go-learning` без изменения исходных папок. Исходная копия не имела Git-истории; репозиторий начинает историю с текущего состояния приложения.

## Ограничения текущей версии

Checker измеряет время до получения заголовков и закрывает тело без чтения; повторное использование соединения не гарантируется. Миграция №4 допускает отсутствие HTTP-статуса при сетевой ошибке; её откат остановится, если такие записи существуют. Полный ручной сценарий проверки и истории API пока не подтверждён; автоматические тесты покрывают отдельные компоненты и существующие интеграционные сценарии.
