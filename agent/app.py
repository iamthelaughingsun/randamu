"""Multi-tenant AI agent service for randamu.

Each user gets an isolated nanobot runtime with its own workspace directory
under /data/agent/users/<user_id>/workspace. The agent can create documents
(markdown, docx, xlsx, pptx, pdf), run code and build programs inside the
shared sandbox container, and package artifacts into zip archives.

The Go gateway authenticates the user and forwards X-User-ID / X-User-Rank /
X-User-Name; this service is only reachable on the internal Docker network.
"""
from __future__ import annotations

import asyncio
import base64
import hmac
import logging
import os
import re
import sqlite3
import time
from collections.abc import Iterator
from contextlib import closing, contextmanager
from pathlib import Path
from typing import Any, Literal
from urllib.parse import urlsplit
from uuid import UUID

import httpx
from fastapi import FastAPI, Header, HTTPException, Request, Response
from fastapi.exceptions import RequestValidationError
from fastapi.responses import FileResponse, JSONResponse
from loguru import logger as sdk_logger
from nanobot import Nanobot
from nanobot.config.schema import Config
from nanobot.agent.tools.base import Tool, ToolResult
from pydantic import BaseModel, Field

logging.basicConfig(level=logging.INFO)
# Nanobot's own diagnostics can contain prompts, tool inputs and provider errors.
sdk_logger.disable("nanobot")
log = logging.getLogger("randamu-agent")

DATA_DIR = Path(os.environ.get("AGENT_DATA_DIR", "/data/agent"))
SANDBOX_URL = os.environ.get("SANDBOX_URL", "http://sandbox:8000").rstrip("/")
LLM_BASE = os.environ.get("RANDAMU_LLM_BASE", "http://randamu:8080/v1beta/openai").rstrip("/")
LLM_KEY = os.environ.get("RANDAMU_LLM_KEY", "")
LLM_MODEL = os.environ.get("RANDAMU_LLM_MODEL", "gemini-3.5-flash-lite")

USER_ID_RE = re.compile(r"^[0-9a-fA-F-]{36}$")
MAX_MESSAGE_CHARS = 8000
MAX_UPLOAD_FILES = 20
MAX_UPLOAD_BYTES = 20 * 1024 * 1024

AGENTS_MD = """# randamu agent workspace

You are the personal AI agent inside the randamu Telegram Mini App.

## Tools

- `sandbox_exec` runs shell commands in an isolated Linux sandbox **without
  internet access**. It has: python3 (libraries: python-docx, openpyxl,
  python-pptx, reportlab, markdown), node, go, rustc/cargo, gcc/g++, java,
  pandoc, zip/unzip, git. Files created in the working directory are returned
  and saved into your workspace automatically. Pass `files` to upload existing
  workspace files into the sandbox before running the command.
- Filesystem tools read/write files inside your workspace only.

## How to work

- Answer in the user's language (usually Russian).
- To create a document (docx, xlsx, pptx, pdf, md): write a python script with
  `sandbox_exec` that generates the file in the current directory, e.g.
  `python3 - <<'PY' ... PY`. The generated file is saved into the workspace and
  becomes downloadable in the app.
- To build a program: write sources in the sandbox, compile/run them, then
  `zip -r project.zip ...` so the user gets one archive.
- Keep file names short, ASCII, without spaces (e.g. `report.docx`,
  `budget.xlsx`, `slides.pptx`, `project.zip`).
- Never mention internal paths or tool names in the final answer; just say
  which files are ready.
"""

app = FastAPI(title="randamu agent")

_bots: dict[str, Nanobot] = {}
_locks: dict[str, asyncio.Lock] = {}
_bots_lock = asyncio.Lock()


class AgentSettings(BaseModel, extra="forbid"):
    model: str = Field(default=LLM_MODEL, min_length=1, max_length=160, pattern=r"^[a-zA-Z0-9._:/-]+$")
    provider: str = Field(default="", max_length=80, pattern=r"^([a-zA-Z0-9_-]+)?$")
    max_tokens: int = Field(default=4096, ge=128, le=131072)
    context_window: int = Field(default=128000, ge=1024, le=2000000)
    temperature: float = Field(default=0.2, ge=0, le=2)
    iterations: int = Field(default=30, ge=1, le=60)
    sandbox: bool = True


_settings = AgentSettings()
_bot_settings: dict[str, AgentSettings] = {}


def _runtime_config(user_id: str, ws: Path, settings: AgentSettings) -> Config:
    # Only switch routes on the configured gateway, not the credential destination.
    base = LLM_BASE
    if settings.provider:
        url = urlsplit(LLM_BASE)
        path = "/v1beta/openai" if settings.provider == "gemini" else f"/openai/{settings.provider}"
        base = url._replace(path=path, query="", fragment="").geturl()
    config = {
        "providers": {
            "randamu": {
                "apiKey": LLM_KEY,
                "apiBase": base,
                "extraHeaders": {"X-User-ID": user_id},
            }
        },
        "modelPresets": {
            "Randamu": {
                "provider": "randamu",
                "model": settings.model,
                "maxTokens": settings.max_tokens,
                "contextWindowTokens": settings.context_window,
                "temperature": settings.temperature,
            }
        },
        "agents": {
            "defaults": {
                "modelPreset": "Randamu",
                "workspace": str(ws),
                "maxToolIterations": settings.iterations,
                "langfuseEnabled": False,
                "dream": {"enabled": False},
            }
        },
        "tools": {
            "restrictToWorkspace": True,
            "exec": {"enable": False},
            "web": {"enable": False},
            "file": {"enable": True},
        },
    }
    return Config.model_validate(config)


def _require_gateway(authorization: str | None) -> None:
    if not LLM_KEY or not hmac.compare_digest((authorization or "").encode(), f"Bearer {LLM_KEY}".encode()):
        raise HTTPException(status_code=401, detail="unauthorized")


@app.get("/internal/settings")
async def read_settings(authorization: str | None = Header(default=None)) -> dict[str, Any]:
    _require_gateway(authorization)
    return {"settings": _settings, "runtimes": len(_bots), "busy": sum(lock.locked() for lock in _locks.values())}


@app.put("/internal/settings")
async def save_settings(settings: AgentSettings, authorization: str | None = Header(default=None)) -> AgentSettings:
    global _settings
    _require_gateway(authorization)
    if settings.max_tokens >= settings.context_window:
        raise HTTPException(status_code=422, detail="max_tokens must fit context")
    # Persist only non-secret options. Existing turns keep their runtime until completion.
    tmp = DATA_DIR / "settings.tmp"
    tmp.write_text(settings.model_dump_json())
    tmp.replace(DATA_DIR / "settings.json")
    _settings = settings
    return settings


@app.get("/internal/users/{uid}")
def account_stats(uid: UUID, authorization: str | None = Header(default=None)) -> dict[str, int]:
    _require_gateway(authorization)
    directory = DATA_DIR / "users" / str(uid)
    conversations = turns = files = size = 0
    if (directory / "history.sqlite3").exists():
        with _history(str(uid)) as db:
            conversations, turns = db.execute("SELECT COUNT(DISTINCT conversation_id),COUNT(*) FROM turns").fetchone()
    ws = directory / "workspace"
    for path in ws.rglob("*"):
        if not path.is_symlink() and path.is_file() and not _internal_file(path.relative_to(ws)):
            files += 1
            size += path.stat().st_size
    return {"conversations": conversations, "turns": turns, "files": files, "bytes": size}


def _safe_rel(name: str) -> str:
    name = name.replace("\\", "/").lstrip("/")
    parts = [p for p in name.split("/") if p not in ("", ".", "..")]
    if not parts:
        raise ValueError("empty file name")
    return "/".join(parts)


def _workspace(user_id: str) -> Path:
    ws = DATA_DIR / "users" / user_id / "workspace"
    ws.mkdir(parents=True, exist_ok=True)
    agents_md = ws / "AGENTS.md"
    if not agents_md.exists():
        agents_md.write_text(AGENTS_MD)
    return ws


class SandboxExecTool(Tool):
    """Run a command in the shared sandbox container."""

    def __init__(self, workspace: Path) -> None:
        self.workspace = workspace

    @property
    def name(self) -> str:
        return "sandbox_exec"

    @property
    def description(self) -> str:
        return (
            "Run a shell command in an isolated Linux sandbox (no network). "
            "Available: python3 (python-docx, openpyxl, python-pptx, reportlab, markdown), "
            "node, go, rustc/cargo, gcc/g++, java, pandoc, zip/unzip, git. "
            "Files created in the working directory are returned and saved into the workspace. "
            "Pass files (workspace-relative paths) to upload existing files into the sandbox first. "
            "Use it to generate documents (docx, xlsx, pptx, pdf, md), run code, compile programs "
            "and zip artifacts."
        )

    @property
    def parameters(self) -> dict[str, Any]:
        return {
            "type": "object",
            "properties": {
                "command": {"type": "string", "description": "Shell command to run with bash -lc"},
                "files": {
                    "type": "array",
                    "items": {"type": "string"},
                    "description": "Workspace-relative files to upload into the sandbox",
                },
                "timeout_s": {"type": "integer", "minimum": 1, "maximum": 120},
            },
            "required": ["command"],
            "additionalProperties": False,
        }

    async def execute(self, **kwargs: Any) -> Any:
        command = str(kwargs.get("command") or "").strip()
        if not command:
            return ToolResult.error("command is required")
        timeout_s = int(kwargs.get("timeout_s") or 60)
        timeout_s = max(1, min(120, timeout_s))

        upload: list[dict[str, str]] = []
        total = 0
        for rel in kwargs.get("files") or []:
            try:
                safe = _safe_rel(str(rel))
            except ValueError:
                return ToolResult.error(f"invalid file path: {rel}")
            path = (self.workspace / safe).resolve()
            if not str(path).startswith(str(self.workspace.resolve()) + os.sep) or not path.is_file():
                return ToolResult.error(f"file not found in workspace: {rel}")
            data = path.read_bytes()
            total += len(data)
            if total > MAX_UPLOAD_BYTES or len(upload) >= MAX_UPLOAD_FILES:
                return ToolResult.error("too many or too large input files")
            upload.append({"name": safe, "content_b64": base64.b64encode(data).decode()})

        try:
            async with httpx.AsyncClient(timeout=timeout_s + 20) as client:
                resp = await client.post(
                    f"{SANDBOX_URL}/exec",
                    json={"command": command, "files": upload, "timeout_s": timeout_s},
                )
                resp.raise_for_status()
                data = resp.json()
        except (httpx.HTTPError, ValueError):
            log.error("sandbox call failed")
            return ToolResult.error("sandbox is unavailable")

        saved: list[str] = []
        for f in data.get("files") or []:
            try:
                safe = _safe_rel(str(f.get("name") or ""))
                raw = base64.b64decode(f.get("content_b64") or "", validate=True)
            except Exception:  # noqa: BLE001
                continue
            target = (self.workspace / safe).resolve()
            if not str(target).startswith(str(self.workspace.resolve()) + os.sep):
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(raw)
            saved.append(safe)

        summary = {
            "exit_code": data.get("exit_code"),
            "timed_out": data.get("timed_out"),
            "stdout": data.get("stdout", ""),
            "stderr": data.get("stderr", ""),
            "saved_files": saved,
        }
        text = json.dumps(summary, ensure_ascii=False)
        if data.get("exit_code") not in (0, None):
            return ToolResult(text, is_error=True)
        return text


async def _get_bot(user_id: str) -> Nanobot:
    async with _bots_lock:
        bot = _bots.get(user_id)
        settings = _settings
        if bot is None or _bot_settings.get(user_id) != settings:
            ws = _workspace(user_id)
            try:
                if bot is not None:
                    del _bots[user_id]
                    await bot.aclose()
                bot = Nanobot.from_runtime_config(_runtime_config(user_id, ws, settings))
                if settings.sandbox:
                    bot.tool_registry.register(SandboxExecTool(ws))
            except Exception:
                log.error("agent initialization failed for %s", user_id)
                raise HTTPException(status_code=502, detail="agent backend is unavailable") from None
            _bots[user_id] = bot
            _bot_settings[user_id] = settings
            log.info("agent runtime created for user %s", user_id)
        return bot


def _user_id(x_user_id: str | None) -> str:
    if not x_user_id or not USER_ID_RE.match(x_user_id):
        raise HTTPException(status_code=401, detail="missing user identity")
    return x_user_id.lower()


ConversationID = Literal["main"] | UUID


class ChatRequest(BaseModel):
    message: str = Field(min_length=1, max_length=MAX_MESSAGE_CHARS, pattern=r"\S")
    conversation_id: ConversationID = "main"


class ResetRequest(BaseModel):
    conversation_id: ConversationID = "main"


@app.exception_handler(RequestValidationError)
async def invalid_request(request: Request, exc: RequestValidationError) -> JSONResponse:
    # FastAPI's default validation response includes the rejected input.
    return JSONResponse(status_code=422, content={"detail": "invalid request"})


@contextmanager
def _history(uid: str) -> Iterator[sqlite3.Connection]:
    # Keep displayable turns outside the bot workspace, separate from its private
    # context (tools, reasoning, compaction). One row commits both sides together.
    directory = DATA_DIR / "users" / uid
    directory.mkdir(parents=True, exist_ok=True)
    with closing(sqlite3.connect(directory / "history.sqlite3")) as db, db:
        db.execute("""
            CREATE TABLE IF NOT EXISTS turns (
                id INTEGER PRIMARY KEY,
                conversation_id TEXT NOT NULL,
                message TEXT NOT NULL,
                reply TEXT NOT NULL,
                updated_at REAL NOT NULL
            )
        """)
        db.execute("CREATE INDEX IF NOT EXISTS by_conversation ON turns(conversation_id, id)")
        yield db


@app.on_event("startup")
async def startup() -> None:
    global _settings
    (DATA_DIR / "users").mkdir(parents=True, exist_ok=True)
    path = DATA_DIR / "settings.json"
    if path.exists():
        _settings = AgentSettings.model_validate_json(path.read_text())


@app.on_event("shutdown")
async def shutdown() -> None:
    for bot in list(_bots.values()):
        try:
            await bot.aclose()
        except Exception:  # noqa: BLE001
            pass


@app.get("/healthz")
async def healthz() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/agent/v1/conversations")
def conversations(response: Response, x_user_id: str | None = Header(default=None)) -> dict[str, Any]:
    uid = _user_id(x_user_id)
    response.headers["Cache-Control"] = "private, no-store"
    with _history(uid) as db:
        rows = db.execute("""
            SELECT first.conversation_id, first.message, last.updated_at
            FROM (SELECT min(id) AS first_id, max(id) AS last_id
                  FROM turns GROUP BY conversation_id) AS bounds
            JOIN turns AS first ON first.id = bounds.first_id
            JOIN turns AS last ON last.id = bounds.last_id
            ORDER BY last.updated_at DESC, last.id DESC
        """)
        items = []
        for cid, message, updated_at in rows:
            title = " ".join(message.split())
            if len(title) > 65:
                title = title[:64].rstrip() + "…"
            items.append({"id": cid, "title": title, "updated_at": updated_at})
    return {"model": _settings.model, "conversations": items}


@app.get("/agent/v1/conversations/{conversation_id}")
def conversation(
    conversation_id: ConversationID, response: Response, x_user_id: str | None = Header(default=None)
) -> dict[str, Any]:
    uid = _user_id(x_user_id)
    response.headers["Cache-Control"] = "private, no-store"
    with _history(uid) as db:
        rows = db.execute(
            "SELECT message, reply FROM turns WHERE conversation_id = ? ORDER BY id",
            (str(conversation_id),),
        )
        messages = []
        for message, reply in rows:
            messages.append({"role": "user", "text": message})
            messages.append({"role": "assistant", "text": reply})
    return {"messages": messages}


async def _run_turn(uid: str, req: ChatRequest) -> dict[str, Any]:
    session_key = f"user:{uid}:{req.conversation_id}"
    started = time.monotonic()
    async with _locks.setdefault(uid, asyncio.Lock()):
        bot = await _get_bot(uid)
        try:
            result = await bot.run(req.message, session_key=session_key)
        except Exception:
            log.error("agent run failed for %s", uid)
            raise HTTPException(status_code=502, detail="agent backend is unavailable") from None
        if result.error or result.stop_reason == "error":
            log.error("agent LLM request failed for %s", uid)
            raise HTTPException(status_code=502, detail="agent could not complete the request")
        if not (result.content or "").strip():
            log.error("agent returned empty response for %s", uid)
            raise HTTPException(status_code=502, detail="agent returned an empty response")
        with _history(uid) as db:
            db.execute(
                "INSERT INTO turns (conversation_id, message, reply, updated_at) VALUES (?, ?, ?, ?)",
                (str(req.conversation_id), req.message, result.content, time.time()),
            )
    return {
        "reply": result.content,
        "tools_used": result.tools_used,
        "conversation_id": req.conversation_id,
        "duration_ms": int((time.monotonic() - started) * 1000),
    }


@app.post("/agent/v1/chat")
async def chat(
    req: ChatRequest, request: Request, x_user_id: str | None = Header(default=None)
) -> dict[str, Any]:
    uid = _user_id(x_user_id)
    # FastAPI has consumed the entire body. The next ASGI event is disconnect,
    # including when the client stops a turn still queued behind the user lock.
    disconnected = asyncio.create_task(request.receive())
    turn = asyncio.create_task(_run_turn(uid, req))
    try:
        await asyncio.wait((turn, disconnected), return_when=asyncio.FIRST_COMPLETED)
        if turn.done():
            return turn.result()
        raise HTTPException(status_code=499, detail="client disconnected")
    finally:
        disconnected.cancel()
        turn.cancel()
        await asyncio.gather(turn, disconnected, return_exceptions=True)


@app.post("/agent/v1/reset")
async def reset(req: ResetRequest, x_user_id: str | None = Header(default=None)) -> dict[str, bool]:
    uid = _user_id(x_user_id)
    async with _locks.setdefault(uid, asyncio.Lock()):
        bot = await _get_bot(uid)
        try:
            await bot.sessions.clear(f"user:{uid}:{req.conversation_id}")
        except Exception:
            log.error("agent session reset failed for %s", uid)
            raise HTTPException(status_code=502, detail="agent backend is unavailable") from None
        with _history(uid) as db:
            db.execute("DELETE FROM turns WHERE conversation_id = ?", (str(req.conversation_id),))
    return {"ok": True}


INTERNAL_DIRS = {"memory", "skills", ".git", ".nanobot", "sessions", "__pycache__", "node_modules"}


def _internal_file(rel: Path) -> bool:
    return rel.as_posix() == "AGENTS.md" or any(
        part in INTERNAL_DIRS or part.startswith(".") for part in rel.parts
    )


@app.get("/agent/v1/files")
async def list_files(x_user_id: str | None = Header(default=None)) -> list[dict[str, Any]]:
    uid = _user_id(x_user_id)
    ws = _workspace(uid)
    items: list[dict[str, Any]] = []
    for path in sorted(ws.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(ws)
        if _internal_file(rel):
            continue
        stat = path.stat()
        items.append({"path": rel.as_posix(), "size": stat.st_size, "mtime": int(stat.st_mtime)})
        if len(items) >= 500:
            break
    return items


@app.get("/agent/v1/files/{path:path}")
async def download_file(path: str, x_user_id: str | None = Header(default=None)) -> FileResponse:
    uid = _user_id(x_user_id)
    ws = _workspace(uid).resolve()
    try:
        safe = _safe_rel(path)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail="invalid path") from exc
    target = (ws / safe).resolve()
    if not target.is_relative_to(ws) or _internal_file(target.relative_to(ws)) or not target.is_file():
        raise HTTPException(status_code=404, detail="file not found")
    return FileResponse(target, filename=target.name)
