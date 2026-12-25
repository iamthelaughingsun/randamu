import asyncio
import unittest
from unittest.mock import AsyncMock, patch

import httpx
from nanobot.nanobot import RunResult

import app


class ChatTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.uid = "00000000-0000-0000-0000-000000000001"
        self.bot = AsyncMock()
        self.bot_patch = patch.object(app, "_get_bot", AsyncMock(return_value=self.bot))
        self.bot_patch.start()
        self.addCleanup(self.bot_patch.stop)
        app._locks[self.uid] = asyncio.Lock()
        self.addCleanup(app._locks.pop, self.uid, None)
        self.client = httpx.AsyncClient(transport=httpx.ASGITransport(app=app.app), base_url="http://test")
        self.addAsyncCleanup(self.client.aclose)

    async def test_sdk_error_returns_bad_gateway_without_exposing_provider_details(self):
        self.bot.run.return_value = RunResult(content="", error="provider secret detail", stop_reason="error")
        response = await self.client.post("/agent/v1/chat", headers={"X-User-ID": self.uid}, json={"message": "hello"})
        self.assertEqual(response.status_code, 502)
        self.assertNotIn("provider secret detail", response.text)
        self.assertTrue(response.json()["detail"])

    async def test_success_returns_reply(self):
        self.bot.run.return_value = RunResult(content="hello", tools_used=["read_file"])
        response = await self.client.post("/agent/v1/chat", headers={"X-User-ID": self.uid}, json={"message": "hello"})
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["reply"], "hello")
        self.assertEqual(response.json()["tools_used"], ["read_file"])
