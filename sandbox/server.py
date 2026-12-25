"""Isolated code execution sandbox for the randamu AI agent.

One container serves every user: each request gets a fresh temporary working
directory, runs with resource limits and no network, and returns the files it
produced. Nothing persists between requests, so users never see each other's
files.
"""
from __future__ import annotations

import base64
import os
import resource
import shutil
import subprocess
import tempfile
import time
from pathlib import Path
from typing import Any

from fastapi import FastAPI
from pydantic import BaseModel, Field

MAX_FILES = 50
MAX_FILE_BYTES = 20 * 1024 * 1024
MAX_TOTAL_BYTES = 40 * 1024 * 1024
MAX_OUTPUT_CHARS = 64 * 1024
MAX_TIMEOUT_S = 120

app = FastAPI(title="randamu sandbox")


class InputFile(BaseModel):
    name: str
    content_b64: str


class ExecRequest(BaseModel):
    command: str = Field(min_length=1, max_length=20000)
    files: list[InputFile] = Field(default_factory=list, max_length=MAX_FILES)
    timeout_s: int = Field(default=60, ge=1, le=MAX_TIMEOUT_S)


class OutputFile(BaseModel):
    name: str
    content_b64: str


class ExecResponse(BaseModel):
    exit_code: int
    stdout: str
    stderr: str
    timed_out: bool
    files: list[OutputFile]
    duration_ms: int


def _safe_rel(name: str) -> str:
    """Reject absolute paths and traversal; keep a simple relative path."""
    name = name.replace("\\", "/").lstrip("/")
    parts = [p for p in name.split("/") if p not in ("", ".", "..")]
    if not parts:
        raise ValueError("empty file name")
    return "/".join(parts)


def _limits(timeout_s: int):
    def apply() -> None:
        resource.setrlimit(resource.RLIMIT_AS, (4 * 1024 * 1024 * 1024, 4 * 1024 * 1024 * 1024))
        resource.setrlimit(resource.RLIMIT_CPU, (timeout_s + 5, timeout_s + 5))
        resource.setrlimit(resource.RLIMIT_FSIZE, (64 * 1024 * 1024, 64 * 1024 * 1024))
        resource.setrlimit(resource.RLIMIT_NPROC, (256, 256))
        os.setsid()
    return apply


def _truncate(data: bytes) -> str:
    return data[:MAX_OUTPUT_CHARS].decode("utf-8", errors="replace")


@app.get("/healthz")
def healthz() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/exec", response_model=ExecResponse)
def exec_command(req: ExecRequest) -> ExecResponse:
    started = time.monotonic()
    workdir = Path(tempfile.mkdtemp(prefix="job-", dir="/tmp"))
    try:
        total_in = 0
        for f in req.files:
            rel = _safe_rel(f.name)
            raw = base64.b64decode(f.content_b64, validate=True)
            total_in += len(raw)
            if total_in > MAX_TOTAL_BYTES:
                raise ValueError("input files are too large")
            target = workdir / rel
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(raw)

        env = {
            "PATH": os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"),
            "HOME": str(workdir),
            "TMPDIR": str(workdir),
            "LANG": "C.UTF-8",
            "LC_ALL": "C.UTF-8",
            "PYTHONUNBUFFERED": "1",
        }
        timed_out = False
        try:
            proc = subprocess.run(
                ["bash", "-lc", req.command],
                cwd=workdir,
                env=env,
                capture_output=True,
                timeout=req.timeout_s,
                preexec_fn=_limits(req.timeout_s),
            )
            exit_code, stdout, stderr = proc.returncode, proc.stdout, proc.stderr
        except subprocess.TimeoutExpired as exc:
            timed_out = True
            exit_code = 124
            stdout = exc.stdout or b""
            stderr = (exc.stderr or b"") + b"\n[timeout]"

        out_files: list[OutputFile] = []
        total_out = 0
        for path in sorted(workdir.rglob("*")):
            if not path.is_file():
                continue
            rel = path.relative_to(workdir).as_posix()
            size = path.stat().st_size
            if len(out_files) >= MAX_FILES or total_out + size > MAX_TOTAL_BYTES:
                continue
            if size > MAX_FILE_BYTES:
                continue
            total_out += size
            out_files.append(OutputFile(name=rel, content_b64=base64.b64encode(path.read_bytes()).decode()))

        return ExecResponse(
            exit_code=exit_code,
            stdout=_truncate(stdout),
            stderr=_truncate(stderr),
            timed_out=timed_out,
            files=out_files,
            duration_ms=int((time.monotonic() - started) * 1000),
        )
    finally:
        shutil.rmtree(workdir, ignore_errors=True)
