"""Pacing under a tokens-a-minute cap, with a fake clock."""

import asyncio

from opsagent.llm import Pacer, retry_after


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
    assert retry_after(Exception("rate limited")) == 15.0
