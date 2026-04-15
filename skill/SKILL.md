---
name: ocdb-memory
description: Query and update the OpenClaw vector memory database (ocdb) for persistent context across interactions.
requirements:
  - name: ocdb
    type: binary
    install: "go install github.com/nar3k/ds/cmd/ocdb@latest"
env:
  - OCDB_API_KEY
  - OCDB_DB_PATH
  - OCDB_NEBIUS_KEY
  - OCDB_OLLAMA_URL
---

# OpenClaw Memory (ocdb)

Use this skill whenever the user references past conversations, asks you to remember something, or when retrieving relevant context would improve your answer.

`ocdb` is a local-first vector database that stores conversation history, documents, and AI-generated summaries. It combines semantic search (Nebius AI or Ollama embeddings) with BM25 keyword search for hybrid retrieval.

## Data model

- **Collection** — a named group of documents. Personal collections belong to one user; shared collections are accessible by a team with role-based permissions (owner / editor / viewer).
- **Document** — a unit of stored content: text, markdown, image description, or AI summary. Each document is automatically embedded when stored.
- **Search** — hybrid semantic + BM25 search using Reciprocal Rank Fusion (RRF).

## Environment

| Variable | Purpose | Default |
|---|---|---|
| `OCDB_API_KEY` | Your authentication key | — |
| `OCDB_DB_PATH` | Database directory | `~/.ocdb/data` |
| `OCDB_NEBIUS_KEY` | Nebius AI API key (primary embeddings) | — |
| `OCDB_OLLAMA_URL` | Ollama URL (fallback embeddings) | `http://localhost:11434` |

## Common operations

### Search for relevant context before answering

When a user asks something that might benefit from past context, search first:

```bash
ocdb search --query "what did we discuss about the API design?" --k 5 --all
```

Returns JSON with `document.content`, `vector_score`, and `bm25_score`.

### Store a conversation turn

After every meaningful exchange, store the summary:

```bash
ocdb document add \
  --collection "$OCDB_COLLECTION_ID" \
  --type text \
  --content "User asked about database sharding. We discussed horizontal partitioning by user_id using consistent hashing."
```

### Ingest a file (markdown, docs)

```bash
ocdb document add \
  --collection "$OCDB_COLLECTION_ID" \
  --file ./memory.md
```

Markdown files are auto-detected and stored with `content_type: markdown`.

### Store an AI summary alongside raw content

First add the raw document, then link a summary:

```bash
# Add raw doc
DOC_ID=$(ocdb document add --collection "$COLL" --file ./meeting-notes.md | jq -r '.id')

# Store AI summary
ocdb document summarize \
  --collection "$COLL" \
  --source "$DOC_ID" \
  --summary "Meeting covered Q3 roadmap: shipping vector search by Aug, multimodal by Oct."
```

### Create a shared team collection

```bash
# Create shared collection
ocdb collection create --name "team-context" --visibility shared

# Grant a teammate editor access
ocdb collection grant \
  --collection "$COLL_ID" \
  --user "$TEAMMATE_USER_ID" \
  --role editor
```

### Search across personal + shared collections

```bash
ocdb search --query "deployment rollback procedure" --all --k 10
```

### Take a snapshot and push to S3

```bash
# Push to Nebius Object Storage (S3-compatible)
ocdb snapshot push \
  --bucket my-openclaw-backups \
  --prefix snapshots \
  --endpoint https://storage.eu-north1.nebius.cloud:443 \
  --region eu-north1
```

Set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` (or use `--access-key` / `--secret-key`).

### Restore from a snapshot

```bash
# List available snapshots
ocdb snapshot list --bucket my-openclaw-backups --prefix snapshots

# Restore
ocdb snapshot restore --bucket my-openclaw-backups --key snapshots/ocdb-20240115-120000.bolt
```

## Tips

- **Search before answering** — always run `ocdb search --all --query "..."` before saying "I don't know" about something a user may have told you before.
- **Store after key decisions** — save important conclusions, not every word. Summaries are cheaper to embed and faster to retrieve.
- **Use shared collections for team knowledge** — architecture decisions, runbooks, and shared docs belong in a shared collection so teammates benefit from each other's context.
- **Document types** — use `--type markdown` for `.md` files, `--type summary` for AI-generated text, `--type image` for image descriptions (store the text description, not binary).
- **Alpha tuning** — `--alpha 1.0` for pure semantic search (best for conceptual queries), `--alpha 0.0` for pure keyword search (best for exact names/IDs), `--alpha 0.7` (default) for balanced retrieval.
- **Snapshot regularly** — run `ocdb snapshot push` at the end of each session to keep your cloud backup current.

## First-time setup

```bash
# 1. Create your user account
ocdb user create --name "Alice"
# → prints your API key — save it!

export OCDB_API_KEY="<your-key>"

# 2. Create your personal memory collection
ocdb collection create --name "memory" --visibility personal
# → prints collection ID

export OCDB_COLLECTION_ID="<collection-id>"

# 3. Add your memory.md
ocdb document add --collection "$OCDB_COLLECTION_ID" --file ~/.openclaw/workspace/memory.md

# 4. Search
ocdb search --collection "$OCDB_COLLECTION_ID" --query "who am I?"
```
