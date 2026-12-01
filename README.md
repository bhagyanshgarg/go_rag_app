# Go RAG Project

A Retrieval-Augmented Generation (RAG) app in Go. Register/login (JWT), submit URLs (PDF, web page, text), and chat with an LLM that answers only from your own documents. Each user sees only their own data.

**Stack:** Go + Gin · MySQL (GORM) · Milvus (vector DB) · Ollama (embeddings + LLM) · plain HTML frontend

## How it works
```
Ingest: URL → download → extract text → chunk → embed (Ollama) → store in Milvus
Query : question → embed → similar chunks (Milvus) → chunks + question → LLM → answer
```

## Requirements
| Requirement | Version / notes |
|---|---|
| Go | 1.26+ (see `go.mod`) |
| MySQL | 8.x, running on `localhost:3306` |
| Docker + Compose v2 | to run Milvus standalone |
| Ollama | https://ollama.com, running on `localhost:11434` |
| Ollama models | `nomic-embed-text` (embeddings), `tinyllama` (LLM) |

## Setup & run

```bash
# 1. Clone
git clone <repo-url> && cd go_rag_project

# 2. Configure
cp .env.example .env        # then edit DB_PASSWORD, JWT_SECRET

# 3. MySQL: create the database
mysql -u root -p -e "CREATE DATABASE go_rag_db CHARACTER SET utf8mb4;"

# 4. Start Milvus (ports 19530, 9091)
docker compose up -d        # single Milvus container

# 5. Ollama models
ollama serve &              # skip if already running as a service
ollama pull nomic-embed-text
ollama pull tinyllama

# 6. Run the app
go mod download
go run .
```
Open http://localhost:8080. New tables are created automatically on startup; schema changes to existing tables prompt for confirmation (set `AUTO_MIGRATE_CONFIRM=yes` to skip). Passwords need 8+ chars with upper, lower, digit and a special character. Embedding runs on CPU by default, so large documents take a few minutes.

## Configuration (`.env`)
| Variable | Default / example | Purpose |
|---|---|---|
| `DB_HOST`, `DB_PORT` | `localhost`, `3306` | MySQL address |
| `DB_USER`, `DB_PASSWORD`, `DB_NAME` | `root`, –, `go_rag_db` | MySQL credentials |
| `JWT_SECRET` | – | JWT signing key (use a long random value) |
| `SERVER_PORT` | `8080` | HTTP port |
| `OLLAMA_URL` | `http://localhost:11434` | Ollama endpoint |
| `EMBEDDING_MODEL` | `nomic-embed-text` | Embedding model |
| `LLM_MODEL` | `tinyllama` | Chat model |
| `MILVUS_ADDR` | `localhost:19530` | Milvus endpoint |

## API (`/api/v1`)
| Method | Path | Description |
|---|---|---|
| POST | `/auth/register`, `/auth/login` | Auth, returns JWT |
| POST | `/documents/process` | Submit URL(s) for ingestion |
| GET | `/documents` | List documents |
| DELETE | `/documents/:id` | Delete document |
| POST | `/documents/:id/retry` | Retry failed processing |
| POST | `/chat` | Ask a question |
| GET/POST | `/chat/sessions` | List / create sessions |
| DELETE | `/chat/sessions/:id` | Delete session |
| GET | `/chat/sessions/:id/messages` | Session messages |

(Check `routes/routes.go` for the exact route prefixes.) Protected routes need `Authorization: Bearer <token>`.

## Docker (app image)
`Dockerfile` builds the app and copies `.env` into the image, so create `.env` first. Inside a container, point `DB_HOST`, `OLLAMA_URL` and `MILVUS_ADDR` at hosts reachable from the container (not `localhost`).

## Docs
See [DOCUMENTATION.md](DOCUMENTATION.md) for a module-by-module walkthrough.
