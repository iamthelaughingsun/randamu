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
import json
import logging
import os
import re
import time
from pathlib import Path
from typing import Any

import httpx
from fastapi import FastAPI, Header, HTTPException, Request
from fastapi.responses import FileResponse
from nanobot import Nanobot
from nanobot.agent.tools.base import Tool, ToolResult
from pydantic import BaseModel, Field

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("randamu-agent")

DATA_DIR = Path(os.environ.get("AGENT_DATA_DIR", "/data/agent"))
SANDBOX_URL = os.environ.get("SANDBOX_URL", "http://sandbox:8000").rstrip("/")
LLM_BASE = os.environ.get("RANDAMU_LLM_BASE", "http://randamu:8080/v1beta/openai").rstrip("/")
LLM_KEY = os.environ.get("RANDAMU_LLM_KEY", "")
LLM_MODEL = os.environ.get("RANDAMU_LLM_MODEL", "gemini-3.5-flash-lite")
CONFIG_PATH = DATA_DIR / "config.json"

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


def _write_config() -> None:
    DATA_DIR.mkdir(parents=True, exist_ok=True)
    config = {
        "providers": {
            "randamu": {
                "apiKey": LLM_KEY,
                "apiBase": LLM_BASE,
            }
        },
        "modelPresets": {
            "Randamu": {
                "provider": "randamu",
                "model": LLM_MODEL,
                "maxTokens": 4096,
                "contextWindowTokens": 128000,
                "temperature": 0.2,
            }
        },
        "agents": {
            "defaults": {
                "modelPreset": "Randamu",
                "workspace": str(DATA_DIR / "users" / "default" / "workspace"),
                "maxToolIterations": 30,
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
    CONFIG_PATH.write_text(json.dumps(config, indent=2))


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
        except Exception as exc:  # noqa: BLE001
            log.exception("sandbox call failed")
            return ToolResult.error(f"sandbox is unavailable: {exc}")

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
        if bot is None:
            ws = _workspace(user_id)
            bot = Nanobot.from_config(config_path=CONFIG_PATH, workspace=ws)
            bot.tool_registry.register(SandboxExecTool(ws))
            _bots[user_id] = bot
            _locks[user_id] = asyncio.Lock()
            log.info("agent runtime created for user %s", user_id)
        return bot


def _user_id(x_user_id: str | None) -> str:
    if not x_user_id or not USER_ID_RE.match(x_user_id):
        raise HTTPException(status_code=401, detail="missing user identity")
    return x_user_id.lower()


class ChatRequest(BaseModel):
    message: str = Field(min_length=1, max_length=MAX_MESSAGE_CHARS)
    conversation_id: str = Field(default="main", max_length=64)


class ResetRequest(BaseModel):
    conversation_id: str = Field(default="main", max_length=64)


@app.on_event("startup")
async def startup() -> None:
    _write_config()
    (DATA_DIR / "users").mkdir(parents=True, exist_ok=True)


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


@app.post("/agent/v1/chat")
async def chat(req: ChatRequest, x_user_id: str | None = Header(default=None)) -> dict[str, Any]:
    uid = _user_id(x_user_id)
    bot = await _get_bot(uid)
    session_key = f"user:{uid}:{req.conversation_id}"
    started = time.monotonic()
    async with _locks[uid]:
        try:
            result = await bot.run(req.message, session_key=session_key)
        except Exception as exc:  # noqa: BLE001
            log.exception("agent run failed for %s", uid)
            raise HTTPException(status_code=502, detail="agent backend is unavailable") from exc
    if result.error or result.stop_reason == "error":
        log.error("agent LLM request failed for %s: %s", uid, result.error)
        raise HTTPException(status_code=502, detail="agent could not complete the request")
    if not (result.content or "").strip():
        log.error("agent returned empty response for %s", uid)
        raise HTTPException(status_code=502, detail="agent returned an empty response")
    return {
        "reply": result.content,
        "tools_used": result.tools_used,
        "conversation_id": req.conversation_id,
        "duration_ms": int((time.monotonic() - started) * 1000),
    }


@app.post("/agent/v1/reset")
async def reset(req: ResetRequest, x_user_id: str | None = Header(default=None)) -> dict[str, bool]:
    uid = _user_id(x_user_id)
    bot = await _get_bot(uid)
    async with _locks[uid]:
        await bot.sessions.clear(f"user:{uid}:{req.conversation_id}")
    return {"ok": True}


INTERNAL_DIRS = {"memory", "skills", ".git", ".nanobot", "sessions", "__pycache__", "node_modules"}


@app.get("/agent/v1/files")
async def list_files(x_user_id: str | None = Header(default=None)) -> list[dict[str, Any]]:
    uid = _user_id(x_user_id)
    ws = _workspace(uid)
    items: list[dict[str, Any]] = []
    for path in sorted(ws.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(ws)
        if any(part in INTERNAL_DIRS or part.startswith(".") for part in rel.parts):
            continue
        if rel.as_posix() == "AGENTS.md":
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
    if not str(target).startswith(str(ws) + os.sep) or not target.is_file():
        raise HTTPException(status_code=404, detail="file not found")
    return FileResponse(target, filename=target.name)
