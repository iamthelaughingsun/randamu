import asyncio
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import AsyncMock, patch

import httpx
from nanobot.nanobot import RunResult

import app


class ChatTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.uid = "00000000-0000-0000-0000-000000000001"
        self.other = "00000000-0000-0000-0000-000000000002"
        self.cid = "1530ee0b-13de-4e8c-a345-7c5aa389ed2c"
        self.data = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.enterContext(patch.object(app, "DATA_DIR", self.data))
        self.bot = AsyncMock()
        self.bot_patch = patch.object(app, "_get_bot", AsyncMock(return_value=self.bot))
        self.bot_patch.start()
        self.addCleanup(self.bot_patch.stop)
        self.enterContext(patch.object(app, "_locks", {self.uid: asyncio.Lock(), self.other: asyncio.Lock()}))
        self.client = httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app.app), base_url="http://test",
            headers={"X-User-ID": self.uid},
        )
        self.addAsyncCleanup(self.client.aclose)

    async def test_internal_settings_require_gateway_and_preserve_user_attribution(self):
        self.enterContext(patch.object(app, "LLM_KEY", "local-test-key"))
        self.enterContext(patch.object(app, "_settings", app.AgentSettings()))
        self.assertEqual((await self.client.get("/internal/settings")).status_code, 401)
        headers = {"Authorization": "Bearer local-test-key"}
        rejected = await self.client.put("/internal/settings", headers=headers, json={"provider": "https://example.com"})
        self.assertEqual(rejected.status_code, 422)
        response = await self.client.put("/internal/settings", headers=headers, json={
            "provider": "groq", "model": "test/model", "temperature": 0.4, "sandbox": False,
        })
        self.assertEqual(response.status_code, 200)
        self.assertNotIn("local-test-key", (self.data / "settings.json").read_text())
        config = app._runtime_config(self.uid, self.data, app._settings)
        self.assertEqual(config.providers.randamu.extra_headers, {"X-User-ID": self.uid})
        self.assertTrue(config.providers.randamu.api_base.endswith("/openai/groq"))
        self.assertEqual(config.model_presets["Randamu"].model, "test/model")
        self.assertEqual((await self.client.get("/agent/v1/conversations")).json()["model"], "test/model")

    async def test_agent_stats_do_not_include_chat_or_file_contents(self):
        self.enterContext(patch.object(app, "LLM_KEY", "internal"))
        self.bot.run.return_value = RunResult(content="private", tools_used=[])
        await self.client.post("/agent/v1/chat", json={"message": "personal"})
        (app._workspace(self.uid) / "secret.txt").write_text("private")
        url = f"/internal/users/{self.uid}"
        self.assertEqual((await self.client.get(url)).status_code, 401)
        response = await self.client.get(url, headers={"Authorization": "Bearer internal"})
        self.assertEqual(response.json(), {"files": 1, "bytes": 7, "conversations": 1, "turns": 1})

    async def test_sdk_error_returns_bad_gateway_without_exposing_provider_details(self):
        self.bot.run.return_value = RunResult(content="", error="provider secret detail", stop_reason="error")
        with self.assertLogs(app.log, level="ERROR") as logs:
            response = await self.client.post("/agent/v1/chat", json={"message": "hello"})
        self.assertEqual(response.status_code, 502)
        self.assertNotIn("provider secret detail", response.text + str(logs.output))
        self.assertTrue(response.json()["detail"])
        self.assertEqual((await self.client.get("/agent/v1/conversations")).json()["conversations"], [])

    async def test_success_returns_reply(self):
        self.bot.run.return_value = RunResult(content="hello", tools_used=["read_file"])
        response = await self.client.post("/agent/v1/chat", json={"message": "hello"})
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["reply"], "hello")
        self.assertEqual(response.json()["tools_used"], ["read_file"])

    async def test_history_orders_complete_turns_without_exposing_sdk_context(self):
        message = "Первый\n  вопрос " + "а" * 70
        self.bot.run.side_effect = [
            RunResult(content="один", messages=[{"role": "tool", "content": "private output"}]),
            RunResult(content="два"),
            RunResult(content="три"),
        ]
        for cid, text in [("main", message), (self.cid, "второй"), ("main", "ещё")]:
            response = await self.client.post("/agent/v1/chat", json={"message": text, "conversation_id": cid})
            self.assertEqual(response.status_code, 200)
            self.assertNotIn("private output", response.text)
            self.bot.run.assert_awaited_with(text, session_key=f"user:{self.uid}:{cid}")

        # History survives dropping the in-process runtime.
        self.bot_patch.stop()
        result = (await self.client.get("/agent/v1/conversations")).json()
        self.assertEqual(result["model"], app.LLM_MODEL)
        items = result["conversations"]
        self.assertEqual([item["id"] for item in items], ["main", self.cid])
        self.assertEqual(items[0]["title"], ("Первый вопрос " + "а" * 70)[:64] + "…")
        self.assertGreaterEqual(items[0]["updated_at"], items[1]["updated_at"])
        self.assertEqual((await self.client.get("/agent/v1/conversations/main")).json(), {"messages": [
            {"role": "user", "text": message}, {"role": "assistant", "text": "один"},
            {"role": "user", "text": "ещё"}, {"role": "assistant", "text": "три"},
        ]})

    async def test_reset_is_scoped_to_user_and_conversation(self):
        self.bot.run.return_value = RunResult(content="ok")
        url = "/agent/v1/conversations"
        other_headers = {"X-User-ID": self.other}
        await self.client.post("/agent/v1/chat", json={"message": "keep"})
        await self.client.post("/agent/v1/chat", json={"conversation_id": self.cid, "message": "delete"})
        self.assertEqual((await self.client.get(url, headers=other_headers)).json()["conversations"], [])
        self.assertEqual((await self.client.get(f"{url}/{self.cid}", headers=other_headers)).json(), {"messages": []})
        await self.client.post(
            "/agent/v1/chat", headers=other_headers, json={"conversation_id": self.cid, "message": "other"}
        )
        response = await self.client.post("/agent/v1/reset", json={"conversation_id": self.cid})
        self.assertEqual(response.json(), {"ok": True})
        self.bot.sessions.clear.assert_awaited_once_with(f"user:{self.uid}:{self.cid}")
        self.assertEqual((await self.client.get(f"{url}/{self.cid}")).json(), {"messages": []})
        self.assertEqual([item["id"] for item in (await self.client.get(url)).json()["conversations"]], ["main"])
        other_history = await self.client.get(f"{url}/{self.cid}", headers=other_headers)
        self.assertEqual(other_history.json()["messages"][0]["text"], "other")

    async def test_failed_reset_keeps_history_and_hides_provider_errors(self):
        self.bot.run.return_value = RunResult(content="reply")
        await self.client.post("/agent/v1/chat", json={"message": "keep"})
        self.bot.sessions.clear.side_effect = RuntimeError("private detail")
        with self.assertLogs(app.log, level="ERROR") as logs:
            response = await self.client.post("/agent/v1/reset", json={})
        self.assertEqual(response.status_code, 502)
        self.assertNotIn("private detail", response.text + str(logs.output))
        history = await self.client.get("/agent/v1/conversations/main")
        self.assertEqual(history.json()["messages"][0]["text"], "keep")

    async def test_session_files_cannot_be_downloaded_by_guessing_the_path(self):
        sessions = app._workspace(self.uid) / "sessions"
        sessions.mkdir()
        (sessions / "private.jsonl").write_text("private tool output")
        response = await self.client.get("/agent/v1/files/sessions/private.jsonl")
        self.assertEqual(response.status_code, 404)
        self.assertNotIn("private tool output", response.text)

    async def test_invalid_identity_and_conversation_rejected(self):
        for url in ("/agent/v1/conversations", "/agent/v1/conversations/main"):
            response = await self.client.get(url, headers={"X-User-ID": "not-a-user"})
            self.assertEqual(response.status_code, 401)
        for action in ("chat", "reset"):
            response = await self.client.post(
                f"/agent/v1/{action}", json={"message": "hello", "conversation_id": "other:session"}
            )
            self.assertEqual(response.status_code, 422)
        self.bot.run.assert_not_awaited()
        self.bot.sessions.clear.assert_not_awaited()

    async def test_disconnect_cancels_run_and_releases_user_lock(self):
        started = asyncio.Event()
        cancelled = asyncio.Event()

        async def run(*args, **kwargs):
            started.set()
            try:
                await asyncio.Future()
            finally:
                cancelled.set()

        self.bot.run.side_effect = run
        body = json.dumps({"message": "hello"}).encode()
        events = asyncio.Queue()
        events.put_nowait({"type": "http.request", "body": body})
        scope = {
            "type": "http", "method": "POST", "path": "/agent/v1/chat", "query_string": b"",
            "headers": [(b"x-user-id", self.uid.encode()), (b"content-type", b"application/json")],
        }
        async with asyncio.timeout(2):
            request = asyncio.create_task(app.app(scope, events.get, AsyncMock()))
            await started.wait()
            events.put_nowait({"type": "http.disconnect"})
            await request
        self.assertTrue(cancelled.is_set())
        self.assertFalse(app._locks[self.uid].locked())
        self.assertEqual((await self.client.get("/agent/v1/conversations/main")).json(), {"messages": []})
