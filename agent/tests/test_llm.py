"""Pacing under a tokens-a-minute cap, the provider's retry hints, and falling back along the chain."""

import asyncio
from types import SimpleNamespace

import httpx
import litellm
import pytest

from opsagent.llm import ATTEMPTS, Chain, Pacer, retry_after


def test_waits_until_the_window_has_room():
    now = [0.0]
    slept = []

    async def sleep(s):
        slept.append(s)
        now[0] += s

    p = Pacer(8_000, clock=lambda: now[0], sleep=sleep)
    asyncio.run(p.wait(5_000))
    p.record(5_000)
    now[0] = 10
    asyncio.run(p.wait(2_000))  # 7,000 fits: no wait
    p.record(2_000)
    assert slept == []
    asyncio.run(p.wait(4_000))  # 11,000 doesn't: wait for the first request to leave the window
    assert slept == [50.5] and now[0] >= 60


def test_no_limit_never_waits():
    asyncio.run(Pacer(None, sleep=lambda s: (_ for _ in ()).throw(AssertionError)).wait(10**6))


def test_retry_after_reads_the_providers_hint():
    assert retry_after(Exception("Rate limit reached ... Please try again in 7.5s. Need more")) == 8.0
    assert retry_after(Exception("Please try again in 1m2.25s")) == 62.75
    assert retry_after(Exception('Quota exceeded... "retryDelay": "7s"')) == 7.5
    assert retry_after(Exception("Please retry in 3.2s.")) == 3.7
    assert retry_after(Exception('Please retry in 15h17m43.5s. ... "retryDelay": "55063s"')) == 55064.0
    assert retry_after(Exception("rate limited")) == 15.0


def reply(text):
    msg = SimpleNamespace(content=text, tool_calls=None)
    usage = SimpleNamespace(prompt_tokens=10, completion_tokens=2, total_tokens=12)
    return SimpleNamespace(choices=[SimpleNamespace(message=msg)], usage=usage)


def overloaded(model):
    return litellm.ServiceUnavailableError("high demand", llm_provider="gemini", model=model)


def quota(model):
    return litellm.RateLimitError("Quota exceeded. Please retry in 15h17m43.5s.", llm_provider="gemini", model=model,
                                  response=httpx.Response(429, request=httpx.Request("POST", "https://x")))


def run_chain(models, answers):
    """A chain over fake models; answers[model] is a list of exceptions or reply texts, in order."""
    calls, slept = [], []

    async def call(model, **_):
        calls.append(model)
        a = answers[model].pop(0)
        if isinstance(a, Exception):
            raise a
        return reply(a)

    async def sleep(s):
        slept.append(s)

    c = Chain(models, call=call, sleep=sleep)
    return c, calls, slept, lambda: asyncio.run(c.complete([{"role": "user", "content": "hi"}], [], "auto"))


def test_a_short_wait_retries_the_same_model():
    c, calls, slept, ask = run_chain(["a/x", "b/y"], {"a/x": [overloaded("x"), "ok"]})
    msg, *_ = ask()
    assert msg["content"] == "ok" and calls == ["a/x", "a/x"] and slept == [15.0] and list(c.used) == ["a/x"]


def test_a_used_up_quota_moves_on_at_once_and_stays_moved():
    c, calls, slept, ask = run_chain(["a/x", "b/y"], {"a/x": [quota("x")], "b/y": ["one", "two"]})
    assert ask()[0]["content"] == "one"
    assert ask()[0]["content"] == "two"
    assert calls == ["a/x", "b/y", "b/y"] and slept == [] and list(c.used) == ["b/y"]


def test_a_model_that_keeps_failing_moves_on_and_the_last_one_raises():
    c, calls, _, ask = run_chain(["a/x", "b/y"], {"a/x": [overloaded("x")] * ATTEMPTS, "b/y": [quota("y")]})
    with pytest.raises(litellm.RateLimitError):
        ask()
    assert calls == ["a/x"] * ATTEMPTS + ["b/y"] and not c.used


def test_an_empty_agent_model_means_the_default_chain(monkeypatch):
    # make exports AGENT_MODEL empty when .env doesn't set it; that must not mean "no model".
    from opsagent.llm import DEFAULT_MODEL, model_names

    monkeypatch.setenv("AGENT_MODEL", "")
    assert model_names() == DEFAULT_MODEL.split(",")
    monkeypatch.setenv("AGENT_MODEL", "groq/a, gemini/b")
    assert model_names() == ["groq/a", "gemini/b"]
