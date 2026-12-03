"""The model, reached only through LiteLLM: any provider by model name; by default Gemini 3.5 Flash,
then Flash-Lite.

AGENT_MODEL names one model or a comma-separated chain, e.g.
"gemini/gemini-3.5-flash,groq/openai/gpt-oss-120b". A rate-limit, overload or timed-out answer
waits as long as the provider asks (15 s when it doesn't say) and retries. When the provider asks
for more than a minute (a used-up daily quota) or keeps failing, the chain moves to its next model
for the rest of the process. The conversation carries over, since tool-call IDs are opaque strings
to every provider. Each run reports the models that answered.

Some free tiers cap tokens a minute (Groq: 8,000 for every chat model), so requests to those are
paced: a request waits until the tokens sent in the last minute plus its own estimate fit under
the cap (AGENT_TPM; 8,000 for groq/ models; no pacing otherwise).
"""

from __future__ import annotations

import asyncio
import json
import os
import re
import time
from collections import deque

import litellm
from opentelemetry import trace

from . import tracing

DEFAULT_MODEL = "gemini/gemini-3.5-flash,gemini/gemini-3.5-flash-lite"  # each model has its own free quota
RETRYABLE = (litellm.RateLimitError, litellm.ServiceUnavailableError, litellm.InternalServerError, litellm.Timeout)
# Settings a model doesn't take (Gemini 3 refuses temperature) are dropped rather than failing.
litellm.drop_params = True
MAX_COMPLETION = 4_096  # tokens one reply may use, thinking included (Gemini); counted when pacing
MAX_WAIT_S = 60  # a longer wait asked for by the provider moves on to the next model
ATTEMPTS = 4  # tries per model before moving on
TIMEOUT_S = 120  # one request; LiteLLM's default (600 s) would let a hung provider stall the task


def model_names() -> list[str]:
    return [m.strip() for m in os.environ.get("AGENT_MODEL", DEFAULT_MODEL).split(",") if m.strip()]


def tpm_limit(model: str) -> int | None:
    """Tokens a minute to stay under: AGENT_TPM, else 8,000 for Groq models, else no pacing."""
    if v := os.environ.get("AGENT_TPM"):
        return int(v)
    return 8_000 if model.startswith("groq/") else None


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


def retry_after(err: Exception) -> float:
    """Seconds the provider asked us to wait: Groq's "try again in 7.5s" / "in 1m2.3s", Gemini's
    "retry in 15h17m43.6s" or "retryDelay": "7s"; 15 s when it doesn't say."""
    m = re.search(r'(?:try again|retry) in (?:(\d+)h)?(?:(\d+)m)?([\d.]+)s|"retryDelay": "(\d+)s"', str(err))
    if not m:
        return 15.0
    if m.group(4):
        return float(m.group(4)) + 0.5
    return int(m.group(1) or 0) * 3600 + int(m.group(2) or 0) * 60 + float(m.group(3)) + 0.5


class Chain:
    """The models to try in order; the one that last worked stays in use."""

    def __init__(self, models: list[str], call=None, sleep=asyncio.sleep, clock=time.monotonic):
        if not models:
            raise ValueError("AGENT_MODEL names no model")
        self.models, self.active = models, 0
        self.call = call or litellm.acompletion
        self.sleep = sleep
        self.pacers = {m: Pacer(tpm_limit(m), clock=clock, sleep=sleep) for m in models}
        self.used: dict[str, None] = {}  # models that answered since reset(), in order

    def reset(self) -> None:
        self.used.clear()

    async def complete(self, messages: list[dict], tools: list[dict],
                       tool_choice: str) -> tuple[dict, int, int, float]:
        """One chat completion. Returns the assistant message (only the fields the next request
        needs), prompt and completion tokens, and the list-price cost in USD (0 when unpriced)."""
        estimate = (len(json.dumps(messages)) + len(json.dumps(tools))) // 4 + MAX_COMPLETION
        while True:
            model = self.models[self.active]
            pacer = self.pacers[model]
            for attempt in range(ATTEMPTS):
                await pacer.wait(estimate)
                try:
                    with tracing.chat(model, MAX_COMPLETION):
                        resp = await self.call(
                            model=model, messages=messages, tools=tools or None,
                            tool_choice=tool_choice if tools else None, temperature=0, max_tokens=MAX_COMPLETION,
                            timeout=TIMEOUT_S,
                        )
                        return self._answer(model, resp)
                except RETRYABLE as e:
                    pacer.record(estimate)
                    wait = retry_after(e)
                    if wait > MAX_WAIT_S or attempt == ATTEMPTS - 1:
                        if self.active == len(self.models) - 1:
                            raise
                        break
                    await self.sleep(wait)
            self.active += 1

    def _answer(self, model: str, resp) -> tuple[dict, int, int, float]:
        usage = resp.usage
        self.pacers[model].record(usage.total_tokens)
        self.used[model] = None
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
        attrs = {
            "gen_ai.response.model": getattr(resp, "model", None),
            "gen_ai.response.id": getattr(resp, "id", None),
            "gen_ai.response.finish_reasons": [str(c.finish_reason) for c in resp.choices
                                               if getattr(c, "finish_reason", None)],
            "gen_ai.usage.input_tokens": usage.prompt_tokens,
            "gen_ai.usage.output_tokens": usage.completion_tokens,
            "kubeguard.llm.cost_usd": cost,
        }
        trace.get_current_span().set_attributes({k: v for k, v in attrs.items() if v not in (None, [])})
        return msg, usage.prompt_tokens, usage.completion_tokens, cost


chain = Chain(model_names())
complete = chain.complete
