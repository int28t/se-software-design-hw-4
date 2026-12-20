#!/usr/bin/env python3
"""Exercise the API and failure recovery on a dedicated Compose test project."""
import concurrent.futures
import json
import os
import subprocess
import time
import urllib.error
import urllib.request
import uuid
from urllib.parse import urlparse

PROJECT = os.environ.get("COMPOSE_PROJECT_NAME", "vyshmarket-check")
BASE = os.environ.get("BASE_URL", "http://127.0.0.1:18084")
PREFIX = "check-" + uuid.uuid4().hex
os.environ.setdefault("VYSHMARKET_PORT", str(urlparse(BASE).port or 80))


def compose(*args):
    return subprocess.check_output(
        ["docker", "compose", "-p", PROJECT, *args], text=True
    ).strip()


def sql(service, statement):
    return compose("exec", "-T", service + "-db", "psql", "-XAt",
                   "-v", "ON_ERROR_STOP=1", "-U", service, "-d", service,
                   "-c", statement)


def api(method, path, user, status=200, body=None):
    request = urllib.request.Request(
        BASE + path, method=method,
        headers={"X-User-Id": user, "Content-Type": "application/json"},
        data=json.dumps(body).encode() if body is not None else None,
    )
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            code, data = response.status, response.read()
    except urllib.error.HTTPError as error:
        code, data = error.code, error.read()
    assert code == status, (method, path, code, status, data)
    return json.loads(data)


def until(check, timeout=40):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if check():
            return
        time.sleep(0.2)
    raise AssertionError("timed out waiting for expected state")


def account(user, amount):
    assert api("POST", "/payments/account", user, 201)["balance"] == 0
    if amount:
        assert api("POST", "/payments/account/top-ups", user, body={"amount": amount})["balance"] == amount


def order(user, amount):
    result = api("POST", "/orders", user, 201, {"amount": amount, "description": "Book"})
    assert result["status"] == "NEW"
    return result["id"]


def status(user, oid):
    return api("GET", "/orders/" + oid, user)["status"]


def balance(user):
    return api("GET", "/payments/account", user)["balance"]


def finish(user, oid, expected):
    until(lambda: status(user, oid) == expected)


def replay(oid, new_id=False):
    if new_id:
        event = str(uuid.uuid4())
        sql("orders", f"""UPDATE outbox SET event_id = '{event}', payload =
            convert_to(jsonb_set(convert_from(payload,'UTF8')::jsonb,
            '{{event_id}}', to_jsonb('{event}'::text))::text,'UTF8'),
            sent_at = NULL WHERE order_id = '{oid}'""")
    else:
        sql("orders", f"UPDATE outbox SET sent_at = NULL WHERE order_id = '{oid}'")
    until(lambda: sql("orders", f"SELECT sent_at IS NOT NULL FROM outbox WHERE order_id = '{oid}'") == "t")
    wait_queue("payment.requests")


def wait_queue(queue):
    def drained():
        lines = compose("exec", "-T", "rabbitmq", "rabbitmqctl", "-q",
                        "list_queues", "name", "messages_ready", "messages_unacknowledged").splitlines()
        return any(line.split() == [queue, "0", "0"] for line in lines)
    until(drained)


def parallel(call, count):
    with concurrent.futures.ThreadPoolExecutor(max_workers=20) as executor:
        return list(executor.map(call, range(count)))


def main():
    user = PREFIX + "-main"
    account(user, 10000)
    api("POST", "/payments/account", user, 409)
    api("POST", "/payments/account/top-ups", user, 400, {"amount": -1})
    api("POST", "/payments/account/top-ups", user, 400, {"amount": 1.5})
    api("GET", "/payments/account", PREFIX + "-missing", 404)
    api("GET", "/orders", "", 400)
    assert api("GET", "/orders", PREFIX + "-other") == []
    oid = order(user, 3000)
    finish(user, oid, "FINISHED")
    assert balance(user) == 7000
    api("GET", "/orders/" + oid, PREFIX + "-other", 404)
    assert api("GET", "/orders", user)[0]["id"] == oid
    replay(oid)
    replay(oid, True)
    assert balance(user) == 7000
    assert sql("payments", f"SELECT count(*) FROM outbox WHERE order_id='{oid}'") == "1"
    assert sql("payments", f"SELECT count(*) FROM inbox_deliveries WHERE order_id='{oid}'") == "2"
    sql("payments", f"UPDATE outbox SET sent_at=NULL WHERE order_id='{oid}'")
    until(lambda: sql("payments", f"SELECT sent_at IS NOT NULL FROM outbox WHERE order_id='{oid}'") == "t")
    wait_queue("payment.results")
    assert status(user, oid) == "FINISHED" and balance(user) == 7000
    bad = order(user, 8000)
    finish(user, bad, "CANCELLED")
    api("POST", "/payments/account/top-ups", user, body={"amount": 10000})
    replay(bad)
    assert status(user, bad) == "CANCELLED" and balance(user) == 17000
    missing = order(PREFIX + "-missing", 1)
    finish(PREFIX + "-missing", missing, "CANCELLED")
    assert sql("orders", f"SELECT count(*) FROM orders WHERE user_id='{user}'") == "2"
    constraint = "test_" + uuid.uuid4().hex
    sql("orders", f"ALTER TABLE outbox ADD CONSTRAINT {constraint} CHECK (false) NOT VALID")
    try:
        api("POST", "/orders", user, 500, {"amount": 1, "description": "Rollback"})
        assert sql("orders", f"SELECT count(*) FROM orders WHERE user_id='{user}'") == "2"
    finally:
        sql("orders", f"ALTER TABLE outbox DROP CONSTRAINT {constraint}")
    print("OK: six API operations, isolation, validation, success, failure, duplicate delivery and order rollback", flush=True)

    user2 = PREFIX + "-parallel"
    account(user2, 10000)
    ids = parallel(lambda _: order(user2, 1000), 20)
    until(lambda: all(status(user2, i) != "NEW" for i in ids))
    assert sum(status(user2, i) == "FINISHED" for i in ids) == 10
    assert balance(user2) == 0
    user3 = PREFIX + "-mixed"
    account(user3, 10000)
    results = parallel(lambda i: order(user3, 1000) if i % 2 == 0 else
                       api("POST", "/payments/account/top-ups", user3, body={"amount": 1000}), 40)
    ids = results[::2]
    until(lambda: all(status(user3, i) != "NEW" for i in ids))
    assert balance(user3) == 30000 - 1000 * sum(status(user3, i) == "FINISHED" for i in ids)
    user4 = PREFIX + "-limit"
    account(user4, 9223372036854775807)
    api("POST", "/payments/account/top-ups", user4, 409, {"amount": 1})
    assert balance(user4) == 9223372036854775807
    same = PREFIX + "-same"
    def create_account(_):
        request = urllib.request.Request(BASE + "/payments/account", method="POST",
                                         headers={"X-User-Id": same})
        try:
            with urllib.request.urlopen(request, timeout=15) as response:
                return response.status
        except urllib.error.HTTPError as error:
            return error.code
    assert sorted(parallel(create_account, 10)) == [201] + [409] * 9
    print("OK: concurrent orders, account creation and top-ups, overflow", flush=True)

    compose("stop", "rabbitmq")
    try:
        waiting = order(user, 1000)
        assert status(user, waiting) == "NEW"
        assert balance(user) == 17000
        assert sql("orders", f"SELECT sent_at IS NULL FROM outbox WHERE order_id='{waiting}'") == "t"
    finally:
        compose("start", "rabbitmq")
    finish(user, waiting, "FINISHED")
    assert balance(user) == 16000
    compose("stop", "payments")
    try:
        waiting = order(user, 1000)
        assert status(user, waiting) == "NEW"
        api("GET", "/payments/account", user, 502)
    finally:
        compose("start", "payments")
    finish(user, waiting, "FINISHED")
    assert balance(user) == 15000
    print("OK: broker and Payments outages", flush=True)

    confirm_user = PREFIX + "-confirm"
    account(confirm_user, 1000)
    compose("stop", "rabbitmq")
    constraint = "test_" + uuid.uuid4().hex
    try:
        retry_id = order(confirm_user, 300)
        sql("orders", f"ALTER TABLE outbox ADD CONSTRAINT {constraint} "
            f"CHECK (order_id <> '{retry_id}' OR sent_at IS NULL)")
    finally:
        compose("start", "rabbitmq")
    try:
        finish(confirm_user, retry_id, "FINISHED")
        assert balance(confirm_user) == 700
        assert sql("orders", f"SELECT sent_at IS NULL FROM outbox WHERE order_id='{retry_id}'") == "t"
        time.sleep(2)
        assert balance(confirm_user) == 700
    finally:
        sql("orders", f"ALTER TABLE outbox DROP CONSTRAINT {constraint}")
    until(lambda: sql("orders", f"SELECT sent_at IS NOT NULL FROM outbox WHERE order_id='{retry_id}'") == "t")
    wait_queue("payment.requests")
    assert balance(confirm_user) == 700
    print("OK: retry after confirmed publication but failed sent_at commit", flush=True)

    # Scoped failure injection: payment transaction cannot insert its result.
    # This verifies the debit and inbox processing roll back together.
    compose("stop", "payments")
    waiting = order(user, 1000)
    constraint = "test_" + uuid.uuid4().hex
    sql("payments", f"ALTER TABLE outbox ADD CONSTRAINT {constraint} CHECK (order_id <> '{waiting}')")
    try:
        compose("start", "payments")
        until(lambda: sql("payments", f"SELECT processed_at IS NULL FROM inbox WHERE order_id='{waiting}'") == "t")
        # Give the worker repeated opportunities to hit the constraint.
        time.sleep(2)
        assert balance(user) == 15000
        assert status(user, waiting) == "NEW"
        compose("restart", "payments")
        until(lambda: sql("payments", f"SELECT processed_at IS NULL FROM inbox WHERE order_id='{waiting}'") == "t")
    finally:
        sql("payments", f"ALTER TABLE outbox DROP CONSTRAINT {constraint}")
    finish(user, waiting, "FINISHED")
    assert balance(user) == 14000
    print("OK: inbox persistence, rollback of debit, restart and retry", flush=True)

    compose("stop", "payments")
    try:
        waiting = order(user, 1000)
        until(lambda: sql("orders", f"SELECT sent_at IS NOT NULL FROM outbox WHERE order_id='{waiting}'") == "t")
        compose("stop", "orders")
    finally:
        compose("start", "payments")
    try:
        until(lambda: balance(user) == 13000)
        api("GET", "/orders", user, 502)
    finally:
        compose("start", "orders")
    finish(user, waiting, "FINISHED")
    print("OK: Orders unavailable while payment succeeds", flush=True)

    compose("down")
    compose("up", "-d", "--wait")
    finish(user, waiting, "FINISHED")
    assert balance(user) == 13000
    print("OK: full restart preserves balance and order status", flush=True)


if __name__ == "__main__":
    main()
