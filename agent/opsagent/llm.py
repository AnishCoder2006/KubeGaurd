"""The model, reached only through LiteLLM (any provider by model name; Gemini Flash by default).

Some free tiers cap tokens a minute (Groq: 8,000 for every chat model), so for those requests are
paced: a request waits until the tokens sent in the last minute plus its own estimate fit under
AGENT_TPM. A rate-limit or overload answer that slips through waits as long as the provider says
(or 15 s), then retries.
"""

from __future__ import annotations

import asyncio
import json
import os
import re
import time
from collections import deque

import litellm

DEFAULT_MODEL = "gemini/gemini-3.5-flash"
RETRYABLE = (litellm.RateLimitError, litellm.ServiceUnavailableError, litellm.InternalServerError)
# Settings a model doesn't take (Gemini 3 refuses temperature) are dropped rather than failing.
litellm.drop_params = True
MAX_COMPLETION = 4_096  # tokens one reply may use, thinking included (Gemini); counted when pacing


def model_name() -> str:
    return os.environ.get("AGENT_MODEL", DEFAULT_MODEL)


def tpm_limit() -> int | None:
    """Tokens a minute to stay under: AGENT_TPM, else 8,000 for Groq models, else no pacing."""
    if v := os.environ.get("AGENT_TPM"):
        return int(v)
    return 8_000 if model_name().startswith("groq/") else None


class Pacer:
    """A sliding one-minute window of tokens sent."""

    def __init__(self, limit: int | None, clock=time.monotonic, sleep=asyncio.sleep):
        self.limit, self.clock, self.sleep = limit, clock, sleep
        self.sent: deque[tuple[float, int]] = deque()

    def _used(self, now: float) -> int:
        while self.sent and now - self.sent[0][0] >= 60:
            self.sent.popleft()
        return sum(n for _, n in self.sent)

    async def wait(self, tokens: int) -> None:
        if self.limit is None:
            return
        tokens = min(tokens, self.limit)
        while self._used(now := self.clock()) + tokens > self.limit:
            await self.sleep(60 - (now - self.sent[0][0]) + 0.5)

    def record(self, tokens: int) -> None:
        self.sent.append((self.clock(), tokens))


pacer = Pacer(tpm_limit())


def retry_after(err: Exception) -> float:
    """Seconds the provider asked us to wait: Groq's "try again in 7.5s" / "in 1m2.3s", Gemini's
    "retry in 7.2s" or "retryDelay": "7s"; 15 s when it doesn't say."""
    m = re.search(r'(?:try again|retry) in (?:(\d+)m)?([\d.]+)s|"retryDelay": "(\d+)s"', str(err))
    if not m:
        return 15.0
    if m.group(3):
        return float(m.group(3)) + 0.5
    return int(m.group(1) or 0) * 60 + float(m.group(2)) + 0.5


async def complete(messages: list[dict], tools: list[dict], tool_choice: str) -> tuple[dict, int, int, float]:
    """One chat completion. Returns the assistant message (only the fields the next request needs),
    prompt and completion tokens, and the list-price cost in USD (0 when LiteLLM has no price)."""
    estimate = (len(json.dumps(messages)) + len(json.dumps(tools))) // 4 + MAX_COMPLETION
    for attempt in range(6):
        await pacer.wait(estimate)
        try:
            resp = await litellm.acompletion(
                model=model_name(), messages=messages, tools=tools or None,
                tool_choice=tool_choice if tools else None, temperature=0, max_tokens=MAX_COMPLETION,
            )
            break
        except RETRYABLE as e:
            pacer.record(estimate)
            if attempt == 5:
                raise
            await asyncio.sleep(retry_after(e))
    usage = resp.usage
    pacer.record(usage.total_tokens)
    m = resp.choices[0].message
    msg: dict = {"role": "assistant", "content": m.content or ""}
    if m.tool_calls:
        msg["tool_calls"] = [{"id": c.id, "type": "function",
                              "function": {"name": c.function.name, "arguments": c.function.arguments or "{}"}}
                             for c in m.tool_calls]
    try:
        cost = float(litellm.completion_cost(completion_response=resp))
    except Exception:  # noqa: BLE001 - an unpriced model costs "unknown", reported as 0
        cost = 0.0
    return msg, usage.prompt_tokens, usage.completion_tokens, cost
