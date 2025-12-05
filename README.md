# FileVault

**Dropbox TeamVault** — система обмена файлами с контролем версий, командной работой, разрешением конфликтов и аудит-логированием.

## Авторы

- **dyelubay**
- **bsandykb**

## Обзор

FileVault — это backend на микросервисной архитектуре, написанный на Go. Сервисы общаются через gRPC, данные хранятся в PostgreSQL (байты файлов — в `BYTEA` с дедупликацией по SHA-256), а фронтенд на Tailwind + vanilla JS отдаётся через HTTP API gateway.

### Архитектура

```
Frontend (REST) → API Gateway → Микросервисы → PostgreSQL
```

| Сервис | Порт | Назначение |
|--------|------|------------|
| auth-service | 50051 | Регистрация, вход, проверка JWT |
| file-service | 50052 | Загрузка, скачивание, список, удаление |
| version-service | 50053 | История, сравнение, откат версий |
| team-service | 50054 | Команды, права доступа, шаринг |
| conflict-service | 50055 | Обнаружение конфликтов, предложения по merge |
| audit-service | 50056 | Неизменяемый аудит действий |
| gateway | 8080 | REST API + статический frontend |

## Быстрый старт

### Требования

- Go 1.24+
- Docker и Docker Compose
- [buf](https://buf.build) (генерация protobuf)

### Запуск через Docker Compose

```bash
cp .env.example .env
make up
```

Откройте [http://localhost:8080](http://localhost:8080)

### Локальная разработка

```bash
make proto
make tidy
make build
make test
```

Генерация TLS-сертификатов (опционально):

```bash
make certs
```

## API

| Метод | Путь | Описание |
|-------|------|----------|
| POST | `/api/auth/register` | Регистрация пользователя |
| POST | `/api/auth/login` | Вход, получение JWT |
| GET | `/api/files` | Список доступных файлов |
| POST | `/api/files` | Загрузка нового файла или новой версии |
| GET | `/api/files/{id}/history` | История версий |
| POST | `/api/files/{id}/revert` | Откат к версии |
| GET | `/api/files/{id}/download` | Скачивание версии файла |
| POST | `/api/files/{id}/permissions` | Предоставление доступа к файлу |
| GET | `/api/teams` | Список команд |
| GET | `/api/audit` | Записи аудит-лога |

Все защищённые маршруты требуют заголовок `Authorization: Bearer <token>`.

## Git Flow

Стратегия ветвления описана в [docs/GITFLOW.md](docs/GITFLOW.md), правила участия — в [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

## Лицензия

MIT — Copyright (c) 2026 dyelubay and bsandykb. Подробности в [LICENSE](LICENSE).
